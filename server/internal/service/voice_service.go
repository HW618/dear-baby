package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/google/uuid"
)

// ASRClient converts audio bytes into text transcript.
type ASRClient interface {
	Transcribe(ctx context.Context, audioBytes []byte, filename, contentType string) (transcript string, provider string, err error)
}

// VoiceIntentParser extracts structured care drafts from natural language transcript.
type VoiceIntentParser interface {
	Parse(ctx context.Context, input VoiceParseInput) (drafts []domain.VoiceParsedDraft, provider string, err error)
}

type VoiceParseInput struct {
	Transcript       string
	TZ               string
	Now              time.Time
	BabyAgeMonths    int
	LastFormulaBrand string
	ActiveSleepID    *string
	CustomTags       []string
}

type VoiceService struct {
	cfg       config.Config
	voiceRepo *repo.VoiceRepo
	babyRepo  *repo.BabyRepo
	careRepo  *repo.CareRepo
	careSvc   *CareService
	redis     repo.EphemeralStore
	asr       ASRClient
	parser    VoiceIntentParser
}

func NewVoiceService(
	cfg config.Config,
	voiceRepo *repo.VoiceRepo,
	babyRepo *repo.BabyRepo,
	careRepo *repo.CareRepo,
	careSvc *CareService,
	redis repo.EphemeralStore,
) *VoiceService {
	var asr ASRClient = unavailableASRClient{}
	if strings.TrimSpace(cfg.VoiceASREndpoint) != "" && strings.TrimSpace(cfg.VoiceASRAPIKey) != "" {
		asr = &openAIWhisperASRClient{
			endpoint: cfg.VoiceASREndpoint,
			apiKey:   cfg.VoiceASRAPIKey,
			model:    cfg.VoiceASRModel,
			client:   &http.Client{Timeout: 25 * time.Second},
		}
	}
	var parser VoiceIntentParser = ruleVoiceIntentParser{}
	if strings.TrimSpace(cfg.VoiceLLMEndpoint) != "" && strings.TrimSpace(cfg.VoiceLLMAPIKey) != "" {
		parser = &openAICompatibleIntentParser{
			endpoint: cfg.VoiceLLMEndpoint,
			apiKey:   cfg.VoiceLLMAPIKey,
			model:    cfg.VoiceLLMModel,
			client:   &http.Client{Timeout: 25 * time.Second},
			fallback: ruleVoiceIntentParser{},
		}
	}
	return &VoiceService{
		cfg:       cfg,
		voiceRepo: voiceRepo,
		babyRepo:  babyRepo,
		careRepo:  careRepo,
		careSvc:   careSvc,
		redis:     redis,
		asr:       asr,
		parser:    parser,
	}
}

func (s *VoiceService) SetProviders(asr ASRClient, parser VoiceIntentParser) {
	if asr != nil {
		s.asr = asr
	}
	if parser != nil {
		s.parser = parser
	}
}

type VoiceQuickRecordInput struct {
	AudioBytes       []byte
	AudioFilename    string
	AudioContentType string
	Transcript       string
	ASRProvider      string
	TZ               string
	AutoSave         bool
	Force            bool
	ClientRecordIDs  []string
}

func (s *VoiceService) ParseAndCreate(ctx context.Context, p domain.MemberPrincipal, babyID string, in VoiceQuickRecordInput) (domain.VoiceQuickRecordResponse, error) {
	tStart := time.Now()
	if p.Role == domain.MemberRoleViewer {
		return domain.VoiceQuickRecordResponse{}, domain.ErrForbidden("只读观察者不能使用语音快记")
	}
	baby, err := s.babyRepo.GetBaby(ctx, p.FamilyID, babyID, time.Now().UTC())
	if err != nil {
		return domain.VoiceQuickRecordResponse{}, err
	}

	enabled, dailyQuota := s.voiceRepo.GetVoiceSettings(ctx)
	if !enabled {
		return domain.VoiceQuickRecordResponse{}, domain.ErrForbidden("管理员暂未开启 AI 语音快记功能")
	}

	inputType := "text"
	transcript := strings.TrimSpace(in.Transcript)
	providerName := "builtin_rules"
	asrMode := strings.TrimSpace(in.ASRProvider)
	if asrMode == "" {
		if len(in.AudioBytes) > 0 {
			asrMode = "server"
		} else {
			asrMode = "system"
		}
	}
	switch asrMode {
	case "system":
		if len(in.AudioBytes) > 0 {
			return domain.VoiceQuickRecordResponse{}, domain.ErrValidation("system 识别模式不接受音频，请仅提交 transcript")
		}
		if transcript == "" {
			return domain.VoiceQuickRecordResponse{}, domain.ErrValidation("请提供语音文本内容")
		}
	case "server":
		if len(in.AudioBytes) == 0 {
			return domain.VoiceQuickRecordResponse{}, domain.ErrValidation("server 识别模式需上传音频")
		}
		inputType = "audio"
		if len(in.AudioBytes) > domain.MaxVoiceAudioBytes {
			return domain.VoiceQuickRecordResponse{}, domain.ErrValidation("语音文件大小不能超过 10MB")
		}
	default:
		return domain.VoiceQuickRecordResponse{}, domain.ErrValidation("asr_provider 仅支持 system 或 server")
	}
	if utf8.RuneCountInString(transcript) > 500 {
		return domain.VoiceQuickRecordResponse{}, domain.ErrValidation("语音文本内容最多 500 字")
	}

	if s.redis != nil {
		loc := domain.LoadLocation(in.TZ)
		dayKey := time.Now().In(loc).Format("20060102")
		qKey := fmt.Sprintf("rl:voice:fam:%s:%s", p.FamilyID, dayKey)
		cnt, err := s.redis.IncrWithTTL(ctx, qKey, 26*time.Hour)
		if err == nil && cnt > int64(dailyQuota) {
			return domain.VoiceQuickRecordResponse{}, domain.NewAppError(http.StatusTooManyRequests, domain.ErrCodeQuotaExceeded, "今日家庭 AI 语音解析配额已用完")
		}
	}

	if len(in.AudioBytes) > 0 {
		asrText, asrProv, err := s.asr.Transcribe(ctx, in.AudioBytes, in.AudioFilename, in.AudioContentType)
		if err != nil {
			errMsg := truncateErrSummary(err)
			s.voiceRepo.InsertParseLog(ctx, p.FamilyID, babyID, p.MemberID, inputType, asrProv, "failed", 0, int(time.Since(tStart).Milliseconds()), errMsg)
			return domain.VoiceQuickRecordResponse{}, err
		}
		transcript = strings.TrimSpace(asrText)
		providerName = asrProv
		if transcript == "" {
			return domain.VoiceQuickRecordResponse{}, domain.ErrValidation("未能从语音中识别出有效文本")
		}
		if utf8.RuneCountInString(transcript) > 500 {
			return domain.VoiceQuickRecordResponse{}, domain.ErrValidation("语音文本内容最多 500 字")
		}
	}

	lastBrand, activeSleepID, customTags := s.voiceRepo.GetVoiceParseContext(ctx, p.FamilyID, babyID)
	now := time.Now().UTC()
	drafts, parserProv, err := s.parser.Parse(ctx, VoiceParseInput{
		Transcript:       transcript,
		TZ:               in.TZ,
		Now:              now,
		BabyAgeMonths:    baby.AgeMonths,
		LastFormulaBrand: lastBrand,
		ActiveSleepID:    activeSleepID,
		CustomTags:       customTags,
	})
	if err != nil {
		errMsg := truncateErrSummary(err)
		s.voiceRepo.InsertParseLog(ctx, p.FamilyID, babyID, p.MemberID, inputType, parserProv, "failed", 0, int(time.Since(tStart).Milliseconds()), errMsg)
		return domain.VoiceQuickRecordResponse{}, err
	}
	if inputType == "text" {
		providerName = parserProv
	} else {
		providerName = providerName + "+" + parserProv
	}

	if len(drafts) > 3 {
		drafts = drafts[:3]
	}

	responseProvider := "system_asr"
	if inputType == "audio" {
		responseProvider = "server_asr"
	}

	res := domain.VoiceQuickRecordResponse{
		Transcript:    transcript,
		Provider:      responseProvider,
		SavedRecords:  []domain.CareRecord{},
		PendingDrafts: []domain.VoiceParsedDraft{},
	}

	for idx, d := range drafts {
		cid := uuid.NewString()
		if idx < len(in.ClientRecordIDs) {
			if _, err := uuid.Parse(in.ClientRecordIDs[idx]); err == nil {
				cid = in.ClientRecordIDs[idx]
			}
		}
		d.ClientRecordID = cid

		if !in.AutoSave || d.NeedsConfirmation {
			res.PendingDrafts = append(res.PendingDrafts, d)
			continue
		}

		switch d.Action {
		case "start_sleep":
			rec, _, err := s.careSvc.startSleepWithSource(ctx, p, babyID, cid, &d.StartTime, d.Note, domain.CareSourceVoice11)
			if err != nil {
				d.NeedsConfirmation = true
				msg := err.Error()
				d.ConfirmReason = &msg
				res.PendingDrafts = append(res.PendingDrafts, d)
				continue
			}
			res.SavedRecords = append(res.SavedRecords, rec)

		case "stop_sleep":
			if activeSleepID == nil {
				d.NeedsConfirmation = true
				msg := "当前没有进行中的睡眠计时，请确认是否改为补录睡眠"
				d.ConfirmReason = &msg
				res.PendingDrafts = append(res.PendingDrafts, d)
				continue
			}
			endAt := now
			if d.EndTime != nil {
				endAt = *d.EndTime
			}
			_, stopped, err := s.careSvc.StopSleep(ctx, p, babyID, *activeSleepID, &endAt, false, d.Note)
			if err != nil {
				d.NeedsConfirmation = true
				msg := err.Error()
				d.ConfirmReason = &msg
				res.PendingDrafts = append(res.PendingDrafts, d)
				continue
			}
			if stopped != nil {
				res.SavedRecords = append(res.SavedRecords, *stopped)
			}
			activeSleepID = nil

		default: // create_care
			isBackfill := isSameLocalDay(d.StartTime, now, in.TZ) == false
			rec, _, err := s.careSvc.createCareRecordWithSource(ctx, p, babyID, domain.CreateCareRecordRequest{
				ID:            cid,
				Category:      d.Category,
				SubType:       d.SubType,
				StartTime:     d.StartTime,
				EndTime:       d.EndTime,
				DetailPayload: d.DetailPayload,
				Note:          d.Note,
				Tags:          d.Tags,
				IsBackfill:    isBackfill,
				Force:         in.Force,
			}, domain.CareSourceVoice11)
			if err != nil {
				d.NeedsConfirmation = true
				msg := err.Error()
				var appErr *domain.AppError
				if errors.As(err, &appErr) {
					msg = appErr.Message
				}
				d.ConfirmReason = &msg
				res.PendingDrafts = append(res.PendingDrafts, d)
				continue
			}
			res.SavedRecords = append(res.SavedRecords, rec)
		}
	}

	switch {
	case len(res.SavedRecords) > 0 && len(res.PendingDrafts) == 0:
		res.Status = "saved"
	case len(res.SavedRecords) > 0 && len(res.PendingDrafts) > 0:
		res.Status = "partial"
	default:
		res.Status = "needs_confirmation"
	}

	logStatus := "saved"
	if res.Status != "saved" {
		logStatus = "needs_confirmation"
	}
	s.voiceRepo.InsertParseLog(ctx, p.FamilyID, babyID, p.MemberID, inputType, providerName, logStatus, len(drafts), int(time.Since(tStart).Milliseconds()), nil)
	return res, nil
}

func isSameLocalDay(t1, t2 time.Time, tz string) bool {
	loc := domain.LoadLocation(tz)
	return t1.In(loc).Format("2006-01-02") == t2.In(loc).Format("2006-01-02")
}

// -----------------------------------------------------------------------------
// Cloud ASR & LLM Adapters + Built-in Chinese Parenting Rule Parser
// -----------------------------------------------------------------------------

type unavailableASRClient struct{}

func (unavailableASRClient) Transcribe(_ context.Context, _ []byte, _, _ string) (string, string, error) {
	return "", "unconfigured", domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeInternal, "语音转写服务暂未配置（请设置 VOICE_ASR_ENDPOINT / VOICE_ASR_API_KEY 或直接传入文本 transcript）")
}

type openAIWhisperASRClient struct {
	endpoint string
	apiKey   string
	model    string
	client   *http.Client
}

func (c *openAIWhisperASRClient) Transcribe(ctx context.Context, audioBytes []byte, filename, _ string) (string, string, error) {
	filename = filepath.Base(strings.TrimSpace(filename))
	if filename == "" || filename == "." || filename == "/" {
		filename = "voice.m4a"
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		return "", "whisper", err
	}
	if _, err := fw.Write(audioBytes); err != nil {
		return "", "whisper", err
	}
	_ = mw.WriteField("model", c.model)
	_ = mw.WriteField("language", "zh")
	_ = mw.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint+"/audio/transcriptions", &body)
	if err != nil {
		return "", "whisper", err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := c.client.Do(req)
	if err != nil {
		return "", "whisper", domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeBackendUnavailable, "语音转写服务连接失败")
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return "", "whisper", domain.NewAppError(http.StatusBadGateway, domain.ErrCodeInternal, "语音转写服务返回错误")
	}
	var parsed struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || strings.TrimSpace(parsed.Text) == "" {
		return "", "whisper", domain.NewAppError(http.StatusBadGateway, domain.ErrCodeInternal, "语音转写结果解析失败")
	}
	return strings.TrimSpace(parsed.Text), "whisper", nil
}

type openAICompatibleIntentParser struct {
	endpoint string
	apiKey   string
	model    string
	client   *http.Client
	fallback VoiceIntentParser
}

func (p *openAICompatibleIntentParser) Parse(ctx context.Context, input VoiceParseInput) ([]domain.VoiceParsedDraft, string, error) {
	sysPrompt := fmt.Sprintf(`你是亲亲宝贝(dear-baby)育儿语音结构化解析助手。
当前时间(UTC): %s，家庭时区: %s，宝宝月龄: %d个月，常用奶粉品牌: %q，当前进行中睡眠ID: %v，自定义标签: %v。
请将家长口述解析为严格 JSON: {"records":[{"action":"create_care|start_sleep|stop_sleep","category":"feeding|diaper|sleep|status_note","sub_type":"...","start_time":"RFC3339","end_time":null,"detail_payload":{...},"note":null,"tags":[],"confidence":0.95,"summary":"一句话摘要","needs_confirmation":false,"confirm_reason":null}]}。
要求：液量统一转换为整数 ml，体温统一转换为摄氏度 ℃，时间不超过当前时间。`, input.Now.Format(time.RFC3339), input.TZ, input.BabyAgeMonths, input.LastFormulaBrand, input.ActiveSleepID != nil, input.CustomTags)

	reqBody, _ := json.Marshal(map[string]any{
		"model":           p.model,
		"temperature":     0.1,
		"response_format": map[string]string{"type": "json_object"},
		"messages": []map[string]string{
			{"role": "system", "content": sysPrompt},
			{"role": "user", "content": input.Transcript},
		},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint+"/chat/completions", bytes.NewReader(reqBody))
	if err != nil {
		return p.fallback.Parse(ctx, input)
	}
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil || resp.StatusCode >= 300 {
		if resp != nil {
			resp.Body.Close()
		}
		return p.fallback.Parse(ctx, input)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	var chatResp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &chatResp); err != nil || len(chatResp.Choices) == 0 {
		return p.fallback.Parse(ctx, input)
	}
	content := strings.TrimSpace(chatResp.Choices[0].Message.Content)
	content = strings.TrimPrefix(content, "```json")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(content, "```")
	content = strings.TrimSpace(content)
	var out struct {
		Records []domain.VoiceParsedDraft `json:"records"`
	}
	if err := json.Unmarshal([]byte(content), &out); err != nil || len(out.Records) == 0 {
		return p.fallback.Parse(ctx, input)
	}
	for i := range out.Records {
		if out.Records[i].Action == "" {
			out.Records[i].Action = "create_care"
		}
		if out.Records[i].StartTime.IsZero() {
			out.Records[i].StartTime = input.Now
		}
	}
	return out.Records, "llm:" + p.model, nil
}

// -----------------------------------------------------------------------------
// Built-in Deterministic Chinese Parenting Rule Parser
// -----------------------------------------------------------------------------

type ruleVoiceIntentParser struct{}

var (
	reMinAgo      = regexp.MustCompile(`(\d+)\s*分钟前`)
	reHourAgo     = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*个?小时前`)
	reClockHM     = regexp.MustCompile(`(\d{1,2})\s*[:：点]\s*(\d{1,2}|半)?\s*分?`)
	reMilkAmt     = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*(ml|毫升|mL|ML|oz|盎司)`)
	reTempVal     = regexp.MustCompile(`(\d{2}(?:\.\d+)?)\s*(℃|度|摄氏度|℉|华氏度)`)
	reSleepDurMin = regexp.MustCompile(`睡了\s*(\d+)\s*分钟`)
	reSleepDurHr  = regexp.MustCompile(`睡了\s*(\d+(?:\.\d+)?)\s*个?小时`)
	reLeftMin     = regexp.MustCompile(`左[边侧]?\s*(\d+)\s*分钟`)
	reRightMin    = regexp.MustCompile(`右[边侧]?\s*(\d+)\s*分钟`)
	reTotalBreast = regexp.MustCompile(`亲喂[了]?\s*(\d+)\s*分钟`)
)

func (ruleVoiceIntentParser) Parse(_ context.Context, in VoiceParseInput) ([]domain.VoiceParsedDraft, string, error) {
	loc := domain.LoadLocation(in.TZ)
	clauses := splitVoiceClauses(in.Transcript)
	drafts := make([]domain.VoiceParsedDraft, 0, len(clauses))

	baseTime := extractVoiceTime(in.Transcript, in.Now, loc)
	for _, clause := range clauses {
		if len(drafts) >= 3 {
			break
		}
		cTime := extractVoiceTime(clause, in.Now, loc)
		if cTime.Equal(in.Now) && !baseTime.Equal(in.Now) {
			cTime = baseTime
		}
		d := parseSingleVoiceClause(clause, cTime, in, loc)
		drafts = append(drafts, d)
	}
	if len(drafts) == 0 {
		txt := in.Transcript
		if utf8.RuneCountInString(txt) > 100 {
			runes := []rune(txt)
			txt = string(runes[:100])
		}
		drafts = append(drafts, domain.VoiceParsedDraft{
			Action:        "create_care",
			Category:      domain.CareCategoryStatusNote,
			SubType:       domain.SubTypeOther,
			StartTime:     baseTime,
			DetailPayload: map[string]any{"text": txt},
			Confidence:    0.6,
			Summary:       "随手记：" + txt,
		})
	}
	return drafts, "builtin_rules", nil
}

func splitVoiceClauses(s string) []string {
	repl := strings.NewReplacer("；", "|", ";", "|", "。", "|", "，", "|", ",", "|", "然后", "|", "并且", "|", "还有", "|")
	parts := strings.Split(repl.Replace(s), "|")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		t := strings.TrimSpace(p)
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

func extractVoiceTime(text string, now time.Time, loc *time.Location) time.Time {
	if strings.Contains(text, "半小时前") {
		return now.Add(-30 * time.Minute)
	}
	if m := reMinAgo.FindStringSubmatch(text); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil && n >= 0 && n <= 1440 {
			return now.Add(-time.Duration(n) * time.Minute)
		}
	}
	if m := reHourAgo.FindStringSubmatch(text); len(m) == 2 {
		if f, err := strconv.ParseFloat(m[1], 64); err == nil && f >= 0 && f <= 24 {
			return now.Add(-time.Duration(math.Round(f*60)) * time.Minute)
		}
	}
	if m := reClockHM.FindStringSubmatch(text); len(m) >= 2 {
		hr, err := strconv.Atoi(m[1])
		if err == nil && hr >= 0 && hr <= 23 {
			min := 0
			if len(m) >= 3 && m[2] != "" {
				if m[2] == "半" {
					min = 30
				} else if v, err := strconv.Atoi(m[2]); err == nil && v >= 0 && v <= 59 {
					min = v
				}
			}
			if (strings.Contains(text, "下午") || strings.Contains(text, "晚上") || strings.Contains(text, "昨晚")) && hr < 12 {
				hr += 12
			}
			localNow := now.In(loc)
			cand := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), hr, min, 0, 0, loc)
			if strings.Contains(text, "昨天") || strings.Contains(text, "昨晚") || cand.After(localNow.Add(5*time.Minute)) {
				cand = cand.AddDate(0, 0, -1)
			}
			return cand.UTC()
		}
	}
	return now
}

func parseSingleVoiceClause(clause string, startTime time.Time, in VoiceParseInput, loc *time.Location) domain.VoiceParsedDraft {
	// 1. Real-time sleep start / stop or sleep backfill
	if strings.Contains(clause, "睡着了") || strings.Contains(clause, "开始睡觉") || strings.Contains(clause, "去睡了") {
		subType := domain.SubTypeNap
		if h := startTime.In(loc).Hour(); h >= 20 || h < 6 {
			subType = domain.SubTypeNightSleep
		}
		d := domain.VoiceParsedDraft{
			Action:        "start_sleep",
			Category:      domain.CareCategorySleep,
			SubType:       subType,
			StartTime:     startTime,
			DetailPayload: map[string]any{},
			Confidence:    0.94,
			Summary:       "开始睡眠计时",
		}
		if in.ActiveSleepID != nil {
			d.NeedsConfirmation = true
			msg := "宝宝当前已有进行中的睡眠计时"
			d.ConfirmReason = &msg
		}
		return d
	}
	if strings.Contains(clause, "醒了") || strings.Contains(clause, "睡醒") || strings.Contains(clause, "起床") {
		d := domain.VoiceParsedDraft{
			Action:        "stop_sleep",
			Category:      domain.CareCategorySleep,
			SubType:       domain.SubTypeNap,
			StartTime:     startTime,
			EndTime:       &startTime,
			DetailPayload: map[string]any{},
			Confidence:    0.94,
			Summary:       "结束睡眠计时",
		}
		if in.ActiveSleepID == nil {
			d.NeedsConfirmation = true
			msg := "当前没有进行中的睡眠计时，请核对是否需要补录"
			d.ConfirmReason = &msg
		}
		return d
	}
	if m := reSleepDurMin.FindStringSubmatch(clause); len(m) == 2 {
		if mins, err := strconv.Atoi(m[1]); err == nil && mins > 0 && mins <= 1440 {
			end := startTime
			st := end.Add(-time.Duration(mins) * time.Minute)
			sub := domain.SubTypeNap
			if st.In(loc).Hour() >= 20 || st.In(loc).Hour() < 6 {
				sub = domain.SubTypeNightSleep
			}
			d := domain.VoiceParsedDraft{
				Action:        "create_care",
				Category:      domain.CareCategorySleep,
				SubType:       sub,
				StartTime:     st,
				EndTime:       &end,
				DetailPayload: map[string]any{"duration_min": mins},
				Confidence:    0.9,
				Summary:       fmt.Sprintf("补录睡眠 %d 分钟", mins),
			}
			if mins < 5 {
				d.NeedsConfirmation = true
				msg := fmt.Sprintf("本次睡眠仅 %d 分钟，时间过短，是否仍然记录？", mins)
				d.ConfirmReason = &msg
			}
			return d
		}
	}
	if m := reSleepDurHr.FindStringSubmatch(clause); len(m) == 2 {
		if hrs, err := strconv.ParseFloat(m[1], 64); err == nil && hrs > 0 && hrs <= 24 {
			mins := int(math.Round(hrs * 60))
			if mins < 1 {
				mins = 1
			}
			end := startTime
			st := end.Add(-time.Duration(mins) * time.Minute)
			sub := domain.SubTypeNap
			if st.In(loc).Hour() >= 20 || st.In(loc).Hour() < 6 {
				sub = domain.SubTypeNightSleep
			}
			d := domain.VoiceParsedDraft{
				Action:        "create_care",
				Category:      domain.CareCategorySleep,
				SubType:       sub,
				StartTime:     st,
				EndTime:       &end,
				DetailPayload: map[string]any{"duration_min": mins},
				Confidence:    0.9,
				Summary:       fmt.Sprintf("补录睡眠 %d 分钟", mins),
			}
			if mins < 5 {
				d.NeedsConfirmation = true
				msg := fmt.Sprintf("本次睡眠仅 %d 分钟，时间过短，是否仍然记录？", mins)
				d.ConfirmReason = &msg
			}
			return d
		}
	}

	// 2. Temperature
	if strings.Contains(clause, "体温") || strings.Contains(clause, "发烧") || reTempVal.MatchString(clause) {
		if m := reTempVal.FindStringSubmatch(clause); len(m) == 3 {
			if val, err := strconv.ParseFloat(m[1], 64); err == nil {
				if m[2] == "℉" || m[2] == "华氏度" {
					val = math.Round(((val-32.0)*5.0/9.0)*10.0) / 10.0
				}
				return domain.VoiceParsedDraft{
					Action:        "create_care",
					Category:      domain.CareCategoryStatusNote,
					SubType:       domain.SubTypeTemp,
					StartTime:     startTime,
					DetailPayload: map[string]any{"temp_c": val, "site": "axillary"},
					Confidence:    0.95,
					Summary:       fmt.Sprintf("体温 %.1f℃", val),
				}
			}
		}
	}

	// 3. Feeding (formula / bottle / breast_direct / food)
	if strings.Contains(clause, "亲喂") {
		leftSec, rightSec := 0, 0
		if m := reLeftMin.FindStringSubmatch(clause); len(m) == 2 {
			if v, _ := strconv.Atoi(m[1]); v > 0 {
				leftSec = v * 60
			}
		}
		if m := reRightMin.FindStringSubmatch(clause); len(m) == 2 {
			if v, _ := strconv.Atoi(m[1]); v > 0 {
				rightSec = v * 60
			}
		}
		if leftSec+rightSec == 0 {
			if m := reTotalBreast.FindStringSubmatch(clause); len(m) == 2 {
				if v, _ := strconv.Atoi(m[1]); v > 0 {
					leftSec = v * 60
				}
			}
		}
		d := domain.VoiceParsedDraft{
			Action:        "create_care",
			Category:      domain.CareCategoryFeeding,
			SubType:       domain.SubTypeBreastDirect,
			StartTime:     startTime,
			DetailPayload: map[string]any{"left_sec": leftSec, "right_sec": rightSec},
			Confidence:    0.9,
			Summary:       fmt.Sprintf("母乳亲喂 %d 分钟", (leftSec+rightSec)/60),
		}
		if leftSec+rightSec == 0 {
			d.NeedsConfirmation = true
			msg := "未识别到亲喂时长，请补充后保存"
			d.ConfirmReason = &msg
		}
		return d
	}

	if strings.Contains(clause, "辅食") || strings.Contains(clause, "米糊") || strings.Contains(clause, "米粉") || strings.Contains(clause, "喝水") {
		foodType := "solid"
		foodName := "辅食"
		switch {
		case strings.Contains(clause, "喝水") || strings.Contains(clause, "温水"):
			foodType = "water"
			foodName = "温开水"
		case strings.Contains(clause, "米糊"):
			foodName = "米糊"
		case strings.Contains(clause, "米粉"):
			foodName = "米粉"
		case strings.Contains(clause, "果泥"):
			foodName = "果泥"
		case strings.Contains(clause, "蛋黄"):
			foodName = "蛋黄"
		}
		payload := map[string]any{
			"food_type":    foodType,
			"food_name":    foodName,
			"is_first_try": strings.Contains(clause, "首次") || strings.Contains(clause, "第一次"),
		}
		if ml, ok := parseMilkVolumeML(clause); ok {
			payload["amount"] = ml
			payload["unit"] = "ml"
		}
		return domain.VoiceParsedDraft{
			Action:        "create_care",
			Category:      domain.CareCategoryFeeding,
			SubType:       domain.SubTypeFood,
			StartTime:     startTime,
			DetailPayload: payload,
			Confidence:    0.88,
			Summary:       "辅食/饮水：" + foodName,
		}
	}

	if strings.Contains(clause, "奶粉") || strings.Contains(clause, "配方奶") || strings.Contains(clause, "母乳") || strings.Contains(clause, "喝奶") || strings.Contains(clause, "喂奶") || strings.Contains(clause, "喂养") || strings.Contains(clause, "喝了") {
		subType := domain.SubTypeFormula
		if strings.Contains(clause, "母乳") || strings.Contains(clause, "瓶喂") {
			subType = domain.SubTypeBottle
		}
		ml, hasAmt := parseMilkVolumeML(clause)
		payload := map[string]any{"amount_ml": ml}
		if subType == domain.SubTypeFormula && in.LastFormulaBrand != "" {
			payload["brand"] = in.LastFormulaBrand
		}
		label := "配方奶"
		if subType == domain.SubTypeBottle {
			label = "母乳瓶喂"
		}
		d := domain.VoiceParsedDraft{
			Action:        "create_care",
			Category:      domain.CareCategoryFeeding,
			SubType:       subType,
			StartTime:     startTime,
			DetailPayload: payload,
			Confidence:    0.93,
			Summary:       fmt.Sprintf("%s %dml", label, ml),
		}
		if !hasAmt {
			d.NeedsConfirmation = true
			msg := "未识别到具体奶量（ml），请确认后保存"
			d.ConfirmReason = &msg
			d.Summary = label + "（待确认奶量）"
		}
		return d
	}

	// 4. Diaper
	hasPee := strings.Contains(clause, "嘘嘘") || strings.Contains(clause, "尿") || strings.Contains(clause, "小便")
	hasPoop := strings.Contains(clause, "便便") || strings.Contains(clause, "大便") || strings.Contains(clause, "拉臭") || strings.Contains(clause, "拉了")
	if hasPee || hasPoop || strings.Contains(clause, "干爽") || strings.Contains(clause, "尿布") {
		sub := domain.SubTypeDry
		payload := map[string]any{
			"red_butt":     strings.Contains(clause, "红屁屁"),
			"diaper_cream": strings.Contains(clause, "护臀膏"),
		}
		summary := "更换尿布：干爽"
		if hasPee && hasPoop {
			sub = domain.SubTypeBoth
			payload["pee_amount"] = "medium"
			payload["pee_color"] = "light_yellow"
			payload["poop_amount"] = "medium"
			payload["stool_color"] = detectStoolColor(clause)
			payload["consistency"] = detectConsistency(clause)
			summary = "换尿布：嘘嘘+便便"
		} else if hasPee {
			sub = domain.SubTypePee
			amt := "medium"
			if strings.Contains(clause, "很多") || strings.Contains(clause, "大量") {
				amt = "large"
			} else if strings.Contains(clause, "一点") || strings.Contains(clause, "少") {
				amt = "small"
			}
			payload["pee_amount"] = amt
			payload["pee_color"] = "light_yellow"
			summary = "换尿布：嘘嘘"
		} else if hasPoop {
			sub = domain.SubTypePoop
			payload["poop_amount"] = "medium"
			payload["stool_color"] = detectStoolColor(clause)
			payload["consistency"] = detectConsistency(clause)
			summary = "换尿布：便便"
		}
		return domain.VoiceParsedDraft{
			Action:        "create_care",
			Category:      domain.CareCategoryDiaper,
			SubType:       sub,
			StartTime:     startTime,
			DetailPayload: payload,
			Confidence:    0.9,
			Summary:       summary,
		}
	}

	// 5. Spit up / Med / Mood / Skin
	if strings.Contains(clause, "吐奶") || strings.Contains(clause, "溢奶") {
		sev := "small"
		if strings.Contains(clause, "喷射") {
			sev = "projectile"
		} else if strings.Contains(clause, "很多") || strings.Contains(clause, "大口") {
			sev = "large"
		}
		return domain.VoiceParsedDraft{
			Action:        "create_care",
			Category:      domain.CareCategoryStatusNote,
			SubType:       domain.SubTypeSpitUp,
			StartTime:     startTime,
			DetailPayload: map[string]any{"severity": sev},
			Confidence:    0.9,
			Summary:       "日常状况：吐奶",
		}
	}
	if strings.Contains(clause, "吃药") || strings.Contains(clause, "维D") || strings.Contains(clause, "维生素") || strings.Contains(clause, "益生菌") {
		medName := "常用药"
		switch {
		case strings.Contains(clause, "维生素D") || strings.Contains(clause, "维D") || strings.Contains(clause, "D3"):
			medName = "维生素D3"
		case strings.Contains(clause, "益生菌"):
			medName = "益生菌"
		case strings.Contains(clause, "退烧药") || strings.Contains(clause, "美林") || strings.Contains(clause, "泰诺林"):
			medName = "退烧药"
		}
		return domain.VoiceParsedDraft{
			Action:        "create_care",
			Category:      domain.CareCategoryStatusNote,
			SubType:       domain.SubTypeMed,
			StartTime:     startTime,
			DetailPayload: map[string]any{"medicine_name": medName},
			Confidence:    0.88,
			Summary:       "吃药：" + medName,
		}
	}

	// 6. Fallback to status_note/other so nothing is ever lost
	txt := clause
	var notePtr *string
	if utf8.RuneCountInString(txt) > 100 {
		full := clause
		if utf8.RuneCountInString(full) > 500 {
			full = string([]rune(full)[:500])
		}
		notePtr = &full
		txt = string([]rune(txt)[:100])
	}
	return domain.VoiceParsedDraft{
		Action:        "create_care",
		Category:      domain.CareCategoryStatusNote,
		SubType:       domain.SubTypeOther,
		StartTime:     startTime,
		DetailPayload: map[string]any{"text": txt},
		Note:          notePtr,
		Confidence:    0.72,
		Summary:       "随手记：" + txt,
	}
}

func parseMilkVolumeML(clause string) (int, bool) {
	m := reMilkAmt.FindStringSubmatch(clause)
	if len(m) != 3 {
		return 0, false
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil || v < 0 {
		return 0, false
	}
	unit := strings.ToLower(m[2])
	if unit == "oz" || unit == "盎司" {
		v = math.Round(v * 29.5735)
	}
	ml := int(math.Round(v))
	if ml > 500 {
		ml = 500
	}
	return ml, true
}

func detectStoolColor(clause string) string {
	switch {
	case strings.Contains(clause, "灰白") || strings.Contains(clause, "陶土"):
		return "gray_white"
	case strings.Contains(clause, "血") || strings.Contains(clause, "红色"):
		return "red_blood"
	case strings.Contains(clause, "黑"):
		return "black"
	case strings.Contains(clause, "墨绿"):
		return "dark_green"
	case strings.Contains(clause, "绿"):
		return "yellow_green"
	default:
		return "golden_yellow"
	}
}

func detectConsistency(clause string) []string {
	var out []string
	if strings.Contains(clause, "水样") || strings.Contains(clause, "稀") {
		out = append(out, "watery")
	}
	if strings.Contains(clause, "糊") {
		out = append(out, "mushy")
	}
	if strings.Contains(clause, "软") {
		out = append(out, "soft")
	}
	if strings.Contains(clause, "干硬") {
		out = append(out, "hard")
	}
	if strings.Contains(clause, "奶瓣") {
		out = append(out, "curds")
	}
	if strings.Contains(clause, "黏液") {
		out = append(out, "mucus")
	}
	if strings.Contains(clause, "泡沫") {
		out = append(out, "foamy")
	}
	if len(out) == 0 {
		out = []string{"soft"}
	}
	return out
}
