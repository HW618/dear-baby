package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/service"
)

type careVaccineFeedbackHandler struct {
	careSvc     *service.CareService
	voiceSvc    *service.VoiceService
	vaccineSvc  *service.VaccineService
	feedbackSvc *service.FeedbackService
	healthSvc   *service.HealthDocumentService
}

func registerCareVaccineFeedbackRoutes(
	mux *http.ServeMux,
	jwtSvc *service.JWTService,
	authSvc *service.AuthService,
	careSvc *service.CareService,
	voiceSvc *service.VoiceService,
	vaccineSvc *service.VaccineService,
	feedbackSvc *service.FeedbackService,
	healthSvc *service.HealthDocumentService,
) {
	h := &careVaccineFeedbackHandler{careSvc: careSvc, voiceSvc: voiceSvc, vaccineSvc: vaccineSvc, feedbackSvc: feedbackSvc, healthSvc: healthSvc}
	auth := func(fn func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
		return requireMemberAuth(jwtSvc, authSvc, fn)
	}

	// Care & Sleep & Medical Report & Diaper Photos & Voice (11 ops)
	mux.HandleFunc("GET /api/v1/babies/{babyId}/home-summary", auth(h.getHomeSummary))
	mux.HandleFunc("GET /api/v1/babies/{babyId}/care-records", auth(h.listCareRecords))
	mux.HandleFunc("POST /api/v1/babies/{babyId}/care-records", auth(h.createCareRecord))
	mux.HandleFunc("POST /api/v1/babies/{babyId}/care-records/photo-upload-url", auth(h.postCarePhotoUploadURL))
	mux.HandleFunc("POST /api/v1/babies/{babyId}/voice-records", auth(h.postVoiceRecords))
	mux.HandleFunc("PATCH /api/v1/babies/{babyId}/care-records/{recordId}", auth(h.patchCareRecord))
	mux.HandleFunc("DELETE /api/v1/babies/{babyId}/care-records/{recordId}", auth(h.deleteCareRecord))
	mux.HandleFunc("GET /api/v1/babies/{babyId}/sync", auth(h.syncCareRecords))
	mux.HandleFunc("POST /api/v1/babies/{babyId}/sleep/start", auth(h.startSleep))
	mux.HandleFunc("POST /api/v1/babies/{babyId}/sleep/stop", auth(h.stopSleep))
	mux.HandleFunc("GET /api/v1/babies/{babyId}/health-report", auth(h.getHealthReport))

	// Vaccines (3 ops)
	mux.HandleFunc("GET /api/v1/babies/{babyId}/vaccines", auth(h.listVaccines))
	mux.HandleFunc("POST /api/v1/babies/{babyId}/vaccines", auth(h.createCustomVaccine))
	mux.HandleFunc("PATCH /api/v1/babies/{babyId}/vaccines/{vaccineRecordId}", auth(h.patchVaccine))

	// Feedback (3 ops)
	mux.HandleFunc("GET /api/v1/feedback", auth(h.listFeedback))
	mux.HandleFunc("POST /api/v1/feedback", auth(h.createFeedback))
	mux.HandleFunc("POST /api/v1/feedback/screenshot-upload-url", auth(h.postScreenshotUploadURL))
}

func (h *careVaccineFeedbackHandler) getHomeSummary(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	res, err := h.careSvc.GetHomeSummary(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), q.Get("date"), q.Get("tz"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *careVaccineFeedbackHandler) listCareRecords(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 50
	if l := strings.TrimSpace(q.Get("limit")); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > 200 {
			writeError(w, domain.ErrUnprocessable("limit 须为 1–200 之间的整数"))
			return
		}
		limit = n
	}
	items, nextCursor, summary, err := h.careSvc.ListCareRecords(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), q.Get("date"), q.Get("tz"), q.Get("view"), limit, q.Get("cursor"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":       items,
		"next_cursor": nextCursor,
		"summary":     summary,
	})
}

func (h *careVaccineFeedbackHandler) createCareRecord(w http.ResponseWriter, r *http.Request) {
	var req domain.CreateCareRecordRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if strings.TrimSpace(req.ID) == "" {
		if hdr := strings.TrimSpace(r.Header.Get("Idempotency-Key")); hdr != "" {
			req.ID = hdr
		}
	}
	rec, replayed, err := h.careSvc.CreateCareRecord(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), req)
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
	}
	writeJSON(w, status, rec)
}

func (h *careVaccineFeedbackHandler) patchCareRecord(w http.ResponseWriter, r *http.Request) {
	ver, err := parseIfMatch(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var req domain.UpdateCareRecordRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.careSvc.UpdateCareRecord(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), r.PathValue("recordId"), req, ver)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *careVaccineFeedbackHandler) deleteCareRecord(w http.ResponseWriter, r *http.Request) {
	if err := h.careSvc.DeleteCareRecord(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), r.PathValue("recordId")); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "记录已删除"})
}

func (h *careVaccineFeedbackHandler) syncCareRecords(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 200
	if l := strings.TrimSpace(q.Get("limit")); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > 500 {
			writeError(w, domain.ErrUnprocessable("limit 须为 1–500 之间的整数"))
			return
		}
		limit = n
	}
	res, err := h.careSvc.SyncRecords(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), q.Get("since"), q.Get("since_id"), limit)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *careVaccineFeedbackHandler) startSleep(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID        string     `json:"id"`
		StartTime *time.Time `json:"start_time"`
		Note      *string    `json:"note"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	rec, replayed, err := h.careSvc.StartSleep(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), req.ID, req.StartTime, req.Note)
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
	}
	writeJSON(w, status, rec)
}

func (h *careVaccineFeedbackHandler) stopSleep(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RecordID string     `json:"record_id"`
		EndTime  *time.Time `json:"end_time"`
		Discard  bool       `json:"discard"`
		Note     *string    `json:"note"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	discarded, rec, err := h.careSvc.StopSleep(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), req.RecordID, req.EndTime, req.Discard, req.Note)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"discarded": discarded,
		"record":    rec,
	})
}

func (h *careVaccineFeedbackHandler) getHealthReport(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	member := memberFromCtx(r.Context())
	babyID := r.PathValue("babyId")
	res, err := h.careSvc.GetMedicalReport(r.Context(), member, babyID, q.Get("start_date"), q.Get("end_date"), q.Get("tz"))
	if err != nil {
		writeError(w, err)
		return
	}
	if res.HealthDocuments == nil {
		res.HealthDocuments = []domain.HealthReportDocumentItem{}
	}
	if h.healthSvc != nil {
		if index, idxErr := h.healthSvc.ReportIndex(r.Context(), member.FamilyID, babyID, res.StartDate, res.EndDate); idxErr == nil && index != nil {
			res.HealthDocuments = index
		}
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *careVaccineFeedbackHandler) listVaccines(w http.ResponseWriter, r *http.Request) {
	counts, items, err := h.vaccineSvc.ListVaccines(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"counts": counts,
		"items":  items,
	})
}

func (h *careVaccineFeedbackHandler) createCustomVaccine(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ClientRef       *string `json:"client_ref"`
		VaccineName     string  `json:"vaccine_name"`
		IsFree          bool    `json:"is_free"`
		DoseNumber      int     `json:"dose_number"`
		TotalDoses      int     `json:"total_doses"`
		ScheduledDate   string  `json:"scheduled_date"`
		SpecialReminder *string `json:"special_reminder"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	rec, err := h.vaccineSvc.CreateCustomVaccine(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), req.ClientRef, req.VaccineName, req.IsFree, req.DoseNumber, req.TotalDoses, req.ScheduledDate, req.SpecialReminder)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (h *careVaccineFeedbackHandler) patchVaccine(w http.ResponseWriter, r *http.Request) {
	var req service.VaccinePatchInput
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	rec, err := h.vaccineSvc.PatchVaccine(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), r.PathValue("vaccineRecordId"), req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (h *careVaccineFeedbackHandler) listFeedback(w http.ResponseWriter, r *http.Request) {
	page, pageSize := parsePageParams(r)
	total, items, err := h.feedbackSvc.ListFeedback(r.Context(), memberFromCtx(r.Context()), page, pageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total":     total,
		"page":      page,
		"page_size": pageSize,
		"items":     items,
	})
}

func (h *careVaccineFeedbackHandler) createFeedback(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Category            string   `json:"category"`
		Content             string   `json:"content"`
		ContactName         *string  `json:"contact_name"`
		ScreenshotObjectIDs []string `json:"screenshot_object_ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	ticket, err := h.feedbackSvc.CreateFeedback(r.Context(), memberFromCtx(r.Context()), req.Category, req.Content, req.ContactName, req.ScreenshotObjectIDs)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, ticket)
}

func (h *careVaccineFeedbackHandler) postScreenshotUploadURL(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ContentType string `json:"content_type"`
		SizeBytes   int64  `json:"size_bytes"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	u, key, objID, exp, err := h.feedbackSvc.RequestScreenshotUploadURL(r.Context(), memberFromCtx(r.Context()), req.ContentType, req.SizeBytes)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"upload_url":         u,
		"object_key":         key,
		"storage_object_id":  objID,
		"expires_in_seconds": exp,
	})
}

func (h *careVaccineFeedbackHandler) postCarePhotoUploadURL(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ContentType string `json:"content_type"`
		SizeBytes   int64  `json:"size_bytes"`
		Category    string `json:"category"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.careSvc.RequestCarePhotoUploadURL(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), req.Category, req.ContentType, req.SizeBytes)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *careVaccineFeedbackHandler) postVoiceRecords(w http.ResponseWriter, r *http.Request) {
	if h.voiceSvc == nil {
		writeError(w, domain.ErrValidation("语音快记服务尚未初始化"))
		return
	}
	in := service.VoiceQuickRecordInput{AutoSave: true, TZ: domain.DefaultTimeZone, ASRProvider: "system"}
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "multipart/form-data") {
		r.Body = http.MaxBytesReader(w, r.Body, domain.MaxVoiceAudioBytes+(2<<20))
		if err := r.ParseMultipartForm(domain.MaxVoiceAudioBytes + (1 << 20)); err != nil {
			writeError(w, domain.ErrBadRequest("语音表单解析失败或文件过大"))
			return
		}
		if f, hdr, err := r.FormFile("audio"); err == nil {
			defer f.Close()
			raw, rErr := io.ReadAll(io.LimitReader(f, domain.MaxVoiceAudioBytes+1))
			if rErr != nil {
				writeError(w, domain.ErrBadRequest("读取语音文件失败"))
				return
			}
			in.AudioBytes = raw
			in.AudioFilename = hdr.Filename
			in.AudioContentType = hdr.Header.Get("Content-Type")
		}
		in.Transcript = r.FormValue("transcript")
		in.ASRProvider = "server"
		if v := strings.TrimSpace(r.FormValue("asr_provider")); v != "" {
			in.ASRProvider = v
		}
		if tz := strings.TrimSpace(r.FormValue("tz")); tz != "" {
			in.TZ = tz
		}
		if v := strings.TrimSpace(r.FormValue("auto_save")); v != "" {
			in.AutoSave = v == "true" || v == "1"
		}
		if v := strings.TrimSpace(r.FormValue("force")); v != "" {
			in.Force = v == "true" || v == "1"
		}
		if v := strings.TrimSpace(r.FormValue("client_record_ids")); v != "" {
			_ = json.Unmarshal([]byte(v), &in.ClientRecordIDs)
		}
	} else {
		var req struct {
			Transcript      string   `json:"transcript"`
			ASRProvider     string   `json:"asr_provider"`
			TZ              string   `json:"tz"`
			AutoSave        *bool    `json:"auto_save"`
			Force           bool     `json:"force"`
			ClientRecordIDs []string `json:"client_record_ids"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, err)
			return
		}
		in.Transcript = req.Transcript
		if v := strings.TrimSpace(req.ASRProvider); v != "" {
			in.ASRProvider = v
		}
		if strings.TrimSpace(req.TZ) != "" {
			in.TZ = req.TZ
		}
		if req.AutoSave != nil {
			in.AutoSave = *req.AutoSave
		}
		in.Force = req.Force
		in.ClientRecordIDs = req.ClientRecordIDs
	}

	res, err := h.voiceSvc.ParseAndCreate(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), in)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
