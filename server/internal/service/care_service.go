package service

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/google/uuid"
)

type CareService struct {
	careRepo   *repo.CareRepo
	babyRepo   *repo.BabyRepo
	familyRepo *repo.FamilyRepo
	growthRepo *repo.GrowthRepo
	storage    repo.ObjectStore
}

func NewCareService(careRepo *repo.CareRepo, babyRepo *repo.BabyRepo, familyRepo *repo.FamilyRepo, storage repo.ObjectStore) *CareService {
	return &CareService{careRepo: careRepo, babyRepo: babyRepo, familyRepo: familyRepo, storage: storage}
}

func (s *CareService) SetGrowthRepo(g *repo.GrowthRepo) {
	s.growthRepo = g
}

func (s *CareService) GetHomeSummary(ctx context.Context, p domain.MemberPrincipal, babyID, dateStr, tz string) (domain.HomeSummaryResponse, error) {
	if err := s.careRepo.VerifyBabyInFamily(ctx, p.FamilyID, babyID); err != nil {
		return domain.HomeSummaryResponse{}, err
	}
	now := time.Now().UTC()
	normDate, isToday, dayStartUTC, dayEndUTC, err := domain.ParseDayWindow(dateStr, tz, now)
	if err != nil {
		return domain.HomeSummaryResponse{}, err
	}
	res, err := s.careRepo.GetHomeSummary(ctx, p.FamilyID, babyID, normDate, isToday, dayStartUTC, dayEndUTC, now)
	if err != nil {
		return res, err
	}
	for i := range res.RecentRecords {
		resolveMediaAttachmentURLs(ctx, s.storage, res.RecentRecords[i].Photos)
	}
	return res, nil
}

func (s *CareService) ListCareRecords(ctx context.Context, p domain.MemberPrincipal, babyID, dateStr, tz, view string, limit int, cursor string) ([]domain.CareRecord, *string, domain.DayCareStats, error) {
	if limit < 1 || limit > 200 {
		return nil, nil, domain.DayCareStats{}, domain.ErrUnprocessable("limit 须为 1–200 之间的整数")
	}
	if err := s.careRepo.VerifyBabyInFamily(ctx, p.FamilyID, babyID); err != nil {
		return nil, nil, domain.DayCareStats{}, err
	}
	now := time.Now().UTC()
	normDate, _, dayStartUTC, dayEndUTC, err := domain.ParseDayWindow(dateStr, tz, now)
	if err != nil {
		return nil, nil, domain.DayCareStats{}, err
	}
	if view == "" {
		view = "all"
	}
	switch view {
	case "all", "milk", "pee", "poop", "sleep", "daily":
	default:
		return nil, nil, domain.DayCareStats{}, domain.ErrValidation("不支持的视图分类")
	}

	items, nextCursor, err := s.careRepo.ListCareRecords(ctx, p.FamilyID, babyID, normDate, dayStartUTC, dayEndUTC, view, limit, cursor)
	if err != nil {
		return nil, nil, domain.DayCareStats{}, err
	}
	stats, err := s.careRepo.GetDayCareStats(ctx, p.FamilyID, babyID, normDate, dayStartUTC, dayEndUTC)
	if err != nil {
		return nil, nil, domain.DayCareStats{}, err
	}
	for i := range items {
		resolveMediaAttachmentURLs(ctx, s.storage, items[i].Photos)
	}
	return items, nextCursor, stats, nil
}

func (s *CareService) RequestCarePhotoUploadURL(ctx context.Context, p domain.MemberPrincipal, babyID, category, contentType string, sizeBytes int64) (domain.ObjectUploadURLResponse, error) {
	if p.Role == domain.MemberRoleViewer {
		return domain.ObjectUploadURLResponse{}, domain.ErrForbidden("只读观察者不能上传记录照片")
	}
	if err := ensureStorageAvailable(s.storage); err != nil {
		return domain.ObjectUploadURLResponse{}, err
	}
	if err := s.careRepo.VerifyBabyInFamily(ctx, p.FamilyID, babyID); err != nil {
		return domain.ObjectUploadURLResponse{}, err
	}
	if category == "" {
		category = domain.CareCategoryDiaper
	}
	var purpose, scope string
	switch category {
	case domain.CareCategoryDiaper:
		purpose, scope = domain.StoragePurposeDiaperPhoto, "diaper"
	case domain.CareCategoryStatusNote:
		purpose, scope = domain.StoragePurposeHealthPhoto, "health"
	default:
		return domain.ObjectUploadURLResponse{}, domain.ErrValidation("category 仅支持 diaper 或 status_note")
	}
	if !domain.IsAllowedImageMIME(contentType) {
		return domain.ObjectUploadURLResponse{}, domain.ErrValidation("仅支持 JPG / PNG / WebP 格式图片")
	}
	_, ttlMin := s.careRepo.GetStorageLimits(ctx)
	if sizeBytes < 1 || sizeBytes > domain.MaxCarePhotoBytes {
		if sizeBytes > domain.MaxCarePhotoBytes {
			return domain.ObjectUploadURLResponse{}, domain.ErrPayloadTooLarge("照片大小不能超过 1MB")
		}
		return domain.ObjectUploadURLResponse{}, domain.ErrValidation("照片大小不能为空")
	}
	objectKey := buildMediaObjectKey(p.FamilyID, babyID, scope, contentType)
	ttl := resolvePresignedTTL(s.storage, ttlMin)
	uploadURL, err := presignUploadURL(ctx, s.storage, objectKey, contentType, sizeBytes, ttl)
	if err != nil {
		return domain.ObjectUploadURLResponse{}, err
	}
	objID, err := s.careRepo.CreateStorageObject(ctx, p.FamilyID, p.MemberID, s.storage.Bucket(), s.storage.Backend(), objectKey, purpose, contentType, sizeBytes, "care_record", nil)
	if err != nil {
		return domain.ObjectUploadURLResponse{}, err
	}
	return domain.ObjectUploadURLResponse{
		StorageObjectID:  objID,
		ObjectKey:        objectKey,
		UploadURL:        uploadURL,
		ExpiresInSeconds: int(ttl.Seconds()),
	}, nil
}

func carePhotoPurpose(category string) (string, bool) {
	switch category {
	case domain.CareCategoryDiaper:
		return domain.StoragePurposeDiaperPhoto, true
	case domain.CareCategoryStatusNote:
		return domain.StoragePurposeHealthPhoto, true
	default:
		return "", false
	}
}

func (s *CareService) CreateCareRecord(ctx context.Context, p domain.MemberPrincipal, babyID string, req domain.CreateCareRecordRequest) (domain.CareRecord, bool, error) {
	return s.createCareRecordWithSource(ctx, p, babyID, req, domain.CareSourceManual)
}

func (s *CareService) createCareRecordWithSource(ctx context.Context, p domain.MemberPrincipal, babyID string, req domain.CreateCareRecordRequest, source string) (domain.CareRecord, bool, error) {
	if p.Role == domain.MemberRoleViewer {
		return domain.CareRecord{}, false, domain.ErrForbidden("只读观察者不能创建护理记录")
	}
	if _, err := uuid.Parse(req.ID); err != nil {
		return domain.CareRecord{}, false, domain.ErrValidation("记录 id 须为合法 UUID")
	}
	birthDate, err := s.careRepo.GetBabyBirthday(ctx, p.FamilyID, babyID)
	if err != nil {
		return domain.CareRecord{}, false, err
	}

	// Idempotent replay or cross-family conflict check
	existing, idConflict, err := s.careRepo.CheckRecordIDConflictOrReplay(ctx, p.FamilyID, babyID, req.ID)
	if err != nil {
		return domain.CareRecord{}, false, err
	}
	if idConflict {
		return domain.CareRecord{}, false, domain.ErrConflict(domain.ErrCodeRecordIDConflict, "记录 ID 冲突")
	}
	if existing != nil {
		resolveMediaAttachmentURLs(ctx, s.storage, existing.Photos)
		return *existing, true, nil
	}

	if !domain.ValidCategorySubType(req.Category, req.SubType) {
		return domain.CareRecord{}, false, domain.ErrValidation("记录分类与子类型不匹配")
	}
	if req.StartTime.IsZero() {
		return domain.CareRecord{}, false, domain.ErrValidation("缺少 start_time")
	}
	now := time.Now().UTC()
	if req.StartTime.After(now.Add(5 * time.Minute)) {
		return domain.CareRecord{}, false, domain.ErrValidation("记录时间不能晚于当前时间")
	}
	loc := domain.LoadLocation(domain.DefaultTimeZone)
	if req.StartTime.In(loc).Format("2006-01-02") < birthDate.Format("2006-01-02") {
		return domain.CareRecord{}, false, domain.ErrUnprocessable("记录时间不能早于宝宝出生日期")
	}

	status := domain.CareStatusCompleted
	if req.Category == domain.CareCategorySleep {
		if req.EndTime == nil {
			return domain.CareRecord{}, false, domain.ErrValidation("补录睡眠必须提供 end_time；实时计时请调用 /sleep/start")
		}
		if req.EndTime.After(now.Add(5 * time.Minute)) {
			return domain.CareRecord{}, false, domain.ErrValidation("醒来时间不能晚于当前时间")
		}
		if req.EndTime.Before(req.StartTime) {
			return domain.CareRecord{}, false, domain.ErrValidation("醒来时间不能早于入睡时间")
		}
		if req.EndTime.Sub(req.StartTime) > 24*time.Hour {
			return domain.CareRecord{}, false, domain.ErrValidation("单段睡眠时长不能超过 24 小时")
		}
	} else if req.EndTime != nil {
		return domain.CareRecord{}, false, domain.ErrValidation("非睡眠记录不能传 end_time")
	}

	validatedTags, err := s.validateCareRecordTags(ctx, p.FamilyID, req.Tags, nil)
	if err != nil {
		return domain.CareRecord{}, false, err
	}
	if req.Note != nil && utf8.RuneCountInString(*req.Note) > 500 {
		return domain.CareRecord{}, false, domain.ErrValidation("备注长度最多 500 字")
	}

	payload, err := domain.ValidateAndNormalizeCarePayload(req.SubType, req.DetailPayload, req.StartTime)
	if err != nil {
		return domain.CareRecord{}, false, err
	}
	if req.Category == domain.CareCategorySleep && req.EndTime != nil {
		durMin := int(math.Round(req.EndTime.Sub(req.StartTime).Minutes()))
		payload["duration_min"] = durMin
	}

	// 5-minute family-wide duplicate detection (API-SPEC §4.3)
	if (req.Category == domain.CareCategoryFeeding || req.Category == domain.CareCategoryDiaper) && !req.IsBackfill && !req.Force {
		dup, err := s.careRepo.FindRecentDuplicate(ctx, p.FamilyID, req.Category, req.StartTime)
		if err != nil {
			return domain.CareRecord{}, false, err
		}
		if dup.Found {
			minsAgo := int(math.Round(math.Abs(req.StartTime.Sub(dup.StartTime).Minutes())))
			return domain.CareRecord{}, false, domain.ErrConflict(
				domain.ErrCodeDuplicateWithin5Min,
				fmt.Sprintf("%d分钟前【%s】刚记录过一次同类操作，是否仍要保存？", minsAgo, dup.CreatorName),
				map[string]any{
					"minutes_ago": minsAgo,
					"previous_record": map[string]any{
						"id":           dup.RecordID,
						"creator_name": dup.CreatorName,
						"sub_type":     dup.SubType,
						"start_time":   dup.StartTime,
					},
				},
			)
		}
	}

	if len(req.PhotoObjectIDs) > 0 {
		purpose, ok := carePhotoPurpose(req.Category)
		if !ok {
			return domain.CareRecord{}, false, domain.ErrValidation("仅尿布或日常状况记录支持上传照片附件")
		}
		if len(req.PhotoObjectIDs) > 3 {
			return domain.CareRecord{}, false, domain.ErrValidation("每条记录最多上传 3 张照片")
		}
		if _, _, err := validateOwnedActiveObjects(ctx, s.storage, s.careRepo.GetStorageObjectsByIDs, p.FamilyID, purpose, domain.MaxCarePhotoBytes, true, false, req.ID, req.PhotoObjectIDs); err != nil {
			return domain.CareRecord{}, false, err
		}
	}

	schemaVer := 1
	if req.DetailSchemaVersion != nil && *req.DetailSchemaVersion >= 1 {
		schemaVer = *req.DetailSchemaVersion
	}

	created, err := s.careRepo.CreateCareRecord(ctx, repo.CreateCareParams{
		ID:                  req.ID,
		FamilyID:            p.FamilyID,
		BabyID:              babyID,
		CreatorID:           p.MemberID,
		Category:            req.Category,
		SubType:             req.SubType,
		StartTime:           req.StartTime.UTC(),
		EndTime:             req.EndTime,
		Status:              status,
		DetailPayload:       payload,
		DetailSchemaVersion: schemaVer,
		Note:                req.Note,
		Tags:                validatedTags,
		IsBackfill:          req.IsBackfill,
		Source:              source,
		PhotoObjectIDs:      req.PhotoObjectIDs,
	})
	if err != nil {
		return domain.CareRecord{}, false, err
	}
	resolveMediaAttachmentURLs(ctx, s.storage, created.Photos)
	return created, false, nil
}

func (s *CareService) UpdateCareRecord(ctx context.Context, p domain.MemberPrincipal, babyID, recordID string, req domain.UpdateCareRecordRequest, expectedVersion *int64) (domain.CareRecord, error) {
	if p.Role == domain.MemberRoleViewer {
		return domain.CareRecord{}, domain.ErrForbidden("只读观察者不能修改护理记录")
	}
	cur, err := s.careRepo.GetCareRecordByID(ctx, p.FamilyID, babyID, recordID)
	if err != nil {
		return domain.CareRecord{}, err
	}
	if cur.IsDeleted {
		return domain.CareRecord{}, domain.ErrNotFound("护理记录已删除")
	}

	if err := s.checkEditPermission(ctx, p, cur.CreatorID); err != nil {
		return domain.CareRecord{}, err
	}

	subType := cur.SubType
	if req.SubType != nil {
		if !domain.ValidCategorySubType(cur.Category, *req.SubType) {
			return domain.CareRecord{}, domain.ErrValidation("子类型与原记录分类不匹配")
		}
		subType = *req.SubType
	}
	now := time.Now().UTC()
	startTime := cur.StartTime
	if req.StartTime != nil {
		if req.StartTime.After(now.Add(5 * time.Minute)) {
			return domain.CareRecord{}, domain.ErrValidation("记录时间不能晚于当前时间")
		}
		birthDate, err := s.careRepo.GetBabyBirthday(ctx, p.FamilyID, babyID)
		if err != nil {
			return domain.CareRecord{}, err
		}
		loc := domain.LoadLocation(domain.DefaultTimeZone)
		if req.StartTime.In(loc).Format("2006-01-02") < birthDate.Format("2006-01-02") {
			return domain.CareRecord{}, domain.ErrUnprocessable("记录时间不能早于宝宝出生日期")
		}
		startTime = req.StartTime.UTC()
	}
	endTime := cur.EndTime
	if req.EndTime != nil {
		if cur.Category != domain.CareCategorySleep {
			return domain.CareRecord{}, domain.ErrValidation("非睡眠记录不能设置 end_time")
		}
		if cur.Status == domain.CareStatusInProgress {
			return domain.CareRecord{}, domain.ErrConflict(domain.ErrCodeConflict, "进行中的睡眠记录不能直接设置 end_time，请调用 /sleep/stop 结束计时")
		}
		et := req.EndTime.UTC()
		if et.After(now.Add(5 * time.Minute)) {
			return domain.CareRecord{}, domain.ErrValidation("醒来时间不能晚于当前时间")
		}
		endTime = &et
	}
	if cur.Category == domain.CareCategorySleep && cur.Status == domain.CareStatusCompleted && endTime != nil {
		if endTime.Before(startTime) {
			return domain.CareRecord{}, domain.ErrValidation("醒来时间不能早于入睡时间")
		}
		if endTime.Sub(startTime) > 24*time.Hour {
			return domain.CareRecord{}, domain.ErrValidation("单段睡眠时长不能超过 24 小时")
		}
	}

	rawPayload := cur.DetailPayload
	if req.DetailPayload != nil {
		rawPayload = req.DetailPayload
	}
	payload, err := domain.ValidateAndNormalizeCarePayload(subType, rawPayload, startTime)
	if err != nil {
		return domain.CareRecord{}, err
	}
	if cur.Category == domain.CareCategorySleep && endTime != nil {
		payload["duration_min"] = int(math.Round(endTime.Sub(startTime).Minutes()))
	}

	note := cur.Note
	if req.Note != nil {
		trimmed := strings.TrimSpace(*req.Note)
		if utf8.RuneCountInString(trimmed) > 500 {
			return domain.CareRecord{}, domain.ErrValidation("备注最多 500 字")
		}
		if trimmed == "" {
			note = nil
		} else {
			note = &trimmed
		}
	}
	tags := cur.Tags
	if req.Tags != nil {
		validatedTags, err := s.validateCareRecordTags(ctx, p.FamilyID, *req.Tags, cur.Tags)
		if err != nil {
			return domain.CareRecord{}, err
		}
		if validatedTags == nil {
			validatedTags = []string{}
		}
		tags = validatedTags
	}
	schemaVer := cur.DetailSchemaVersion
	if req.DetailSchemaVersion != nil && *req.DetailSchemaVersion >= 1 {
		schemaVer = *req.DetailSchemaVersion
	}

	if req.PhotoObjectIDs != nil {
		purpose, ok := carePhotoPurpose(cur.Category)
		if !ok && len(*req.PhotoObjectIDs) > 0 {
			return domain.CareRecord{}, domain.ErrValidation("仅尿布或日常状况记录支持照片附件")
		}
		if len(*req.PhotoObjectIDs) > 3 {
			return domain.CareRecord{}, domain.ErrValidation("每条记录最多上传 3 张照片")
		}
		if len(*req.PhotoObjectIDs) > 0 {
			if _, _, err := validateOwnedActiveObjects(ctx, s.storage, s.careRepo.GetStorageObjectsByIDs, p.FamilyID, purpose, domain.MaxCarePhotoBytes, true, false, recordID, *req.PhotoObjectIDs); err != nil {
				return domain.CareRecord{}, err
			}
		}
	}

	updated, err := s.careRepo.UpdateCareRecord(ctx, p.FamilyID, babyID, recordID, p.MemberID, subType, startTime, endTime, payload, schemaVer, note, tags, req.PhotoObjectIDs, expectedVersion)
	if err != nil {
		return domain.CareRecord{}, err
	}
	resolveMediaAttachmentURLs(ctx, s.storage, updated.Photos)
	return updated, nil
}

func (s *CareService) DeleteCareRecord(ctx context.Context, p domain.MemberPrincipal, babyID, recordID string) error {
	if p.Role == domain.MemberRoleViewer {
		return domain.ErrForbidden("只读观察者不能删除护理记录")
	}
	cur, err := s.careRepo.GetCareRecordByID(ctx, p.FamilyID, babyID, recordID)
	if err != nil {
		return err
	}
	if cur.IsDeleted {
		return domain.ErrNotFound("护理记录不存在")
	}
	if err := s.checkEditPermission(ctx, p, cur.CreatorID); err != nil {
		return err
	}
	return s.careRepo.SoftDeleteCareRecord(ctx, p.FamilyID, babyID, recordID, p.MemberID)
}

func (s *CareService) checkEditPermission(ctx context.Context, p domain.MemberPrincipal, creatorID string) error {
	if isFamilyAdminRole(p.Role) || creatorID == p.MemberID {
		return nil
	}
	// Editor editing someone else's record depends on families.allow_mutual_edit
	fam, err := s.familyRepo.GetFamilyDetail(ctx, p.FamilyID, p.MemberID, time.Now().UTC())
	if err != nil {
		return err
	}
	if fam.Family.AllowMutualEdit {
		return nil
	}
	return domain.ErrForbidden("协同记录者当前仅可编辑或删除自己创建的记录")
}

func (s *CareService) SyncRecords(ctx context.Context, p domain.MemberPrincipal, babyID string, sinceStr, sinceID string, limit int) (domain.SyncResponse, error) {
	if limit < 1 || limit > 500 {
		return domain.SyncResponse{}, domain.ErrUnprocessable("limit 须为 1–500 之间的整数")
	}
	if err := s.careRepo.VerifyBabyInFamily(ctx, p.FamilyID, babyID); err != nil {
		return domain.SyncResponse{}, err
	}
	var since time.Time
	if strings.TrimSpace(sinceStr) == "" {
		since = time.Now().UTC().Add(-7 * 24 * time.Hour)
		sinceID = uuid.Nil.String()
	} else {
		parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(sinceStr))
		if err != nil {
			parsed, err = time.Parse(time.RFC3339, strings.TrimSpace(sinceStr))
			if err != nil {
				return domain.SyncResponse{}, domain.ErrValidation("since 需为 RFC3339 时间戳")
			}
		}
		since = parsed.UTC()
		if strings.TrimSpace(sinceID) != "" {
			if _, err := uuid.Parse(sinceID); err != nil {
				return domain.SyncResponse{}, domain.ErrValidation("since_id 须为 UUID")
			}
		}
	}
	res, err := s.careRepo.SyncRecords(ctx, p.FamilyID, babyID, since, sinceID, limit)
	if err != nil {
		return res, err
	}
	for i := range res.UpsertedRecords {
		resolveMediaAttachmentURLs(ctx, s.storage, res.UpsertedRecords[i].Photos)
	}
	return res, nil
}

func (s *CareService) StartSleep(ctx context.Context, p domain.MemberPrincipal, babyID, recordID string, startTime *time.Time, note *string) (domain.CareRecord, bool, error) {
	return s.startSleepWithSource(ctx, p, babyID, recordID, startTime, note, domain.CareSourceManual)
}

func (s *CareService) startSleepWithSource(ctx context.Context, p domain.MemberPrincipal, babyID, recordID string, startTime *time.Time, note *string, source string) (domain.CareRecord, bool, error) {
	if p.Role == domain.MemberRoleViewer {
		return domain.CareRecord{}, false, domain.ErrForbidden("只读观察者不能开始睡眠计时")
	}
	if _, err := uuid.Parse(recordID); err != nil {
		return domain.CareRecord{}, false, domain.ErrValidation("睡眠记录 id 须为合法 UUID")
	}
	birthDate, err := s.careRepo.GetBabyBirthday(ctx, p.FamilyID, babyID)
	if err != nil {
		return domain.CareRecord{}, false, err
	}
	now := time.Now().UTC()
	loc := domain.LoadLocation(domain.DefaultTimeZone)
	st := now
	if startTime != nil && !startTime.IsZero() {
		if startTime.After(now.Add(5 * time.Minute)) {
			return domain.CareRecord{}, false, domain.ErrValidation("入睡时间不能晚于当前时间")
		}
		if startTime.In(loc).Format("2006-01-02") < birthDate.Format("2006-01-02") {
			return domain.CareRecord{}, false, domain.ErrUnprocessable("入睡时间不能早于宝宝出生日期")
		}
		st = startTime.UTC()
	}
	hour := st.In(loc).Hour()
	subType := domain.SubTypeNap
	if hour >= 20 || hour < 6 {
		subType = domain.SubTypeNightSleep
	}

	rec, replayed, activeConflict, err := s.careRepo.StartSleepWithSource(ctx, p.FamilyID, babyID, p.MemberID, recordID, subType, st, note, source)
	if err != nil {
		return domain.CareRecord{}, false, err
	}
	if activeConflict != nil {
		return domain.CareRecord{}, false, domain.ErrConflict(
			domain.ErrCodeActiveSleepExists,
			"宝宝当前已有进行中的睡眠计时",
			map[string]any{"active_sleep": activeConflict},
		)
	}
	return rec, replayed, nil
}

func (s *CareService) StopSleep(ctx context.Context, p domain.MemberPrincipal, babyID, recordID string, endTime *time.Time, discard bool, note *string) (bool, *domain.CareRecord, error) {
	if p.Role == domain.MemberRoleViewer {
		return false, nil, domain.ErrForbidden("只读观察者不能结束睡眠计时")
	}
	if _, err := uuid.Parse(recordID); err != nil {
		return false, nil, domain.ErrValidation("record_id 须为合法 UUID")
	}
	if err := s.careRepo.VerifyBabyInFamily(ctx, p.FamilyID, babyID); err != nil {
		return false, nil, err
	}
	now := time.Now().UTC()
	et := now
	if endTime != nil && !endTime.IsZero() {
		if endTime.After(now.Add(5 * time.Minute)) {
			return false, nil, domain.ErrValidation("醒来时间不能晚于当前时间")
		}
		et = endTime.UTC()
	}
	return s.careRepo.StopSleep(ctx, p.FamilyID, babyID, p.MemberID, recordID, et, discard, note)
}

func (s *CareService) GetMedicalReport(ctx context.Context, p domain.MemberPrincipal, babyID, startDateStr, endDateStr, tz string) (domain.MedicalReportResponse, error) {
	if p.Role == domain.MemberRoleViewer {
		return domain.MedicalReportResponse{}, domain.ErrForbidden("只读观察者无权导出就医报告")
	}
	now := time.Now().UTC()
	baby, err := s.babyRepo.GetBaby(ctx, p.FamilyID, babyID, now)
	if err != nil {
		return domain.MedicalReportResponse{}, err
	}
	resolveBabyAvatarURL(ctx, s.storage, &baby)
	loc, err := domain.LoadLocationStrict(tz)
	if err != nil {
		return domain.MedicalReportResponse{}, err
	}
	normTZ := strings.TrimSpace(tz)
	if normTZ == "" {
		normTZ = domain.DefaultTimeZone
	}
	sDate, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(startDateStr), loc)
	if err != nil {
		return domain.MedicalReportResponse{}, domain.ErrValidation("start_date 须为 YYYY-MM-DD")
	}
	eDate, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(endDateStr), loc)
	if err != nil {
		return domain.MedicalReportResponse{}, domain.ErrValidation("end_date 须为 YYYY-MM-DD")
	}
	if eDate.Before(sDate) {
		return domain.MedicalReportResponse{}, domain.ErrValidation("end_date 不能早于 start_date")
	}
	if eDate.Format("2006-01-02") > now.In(loc).Format("2006-01-02") {
		return domain.MedicalReportResponse{}, domain.ErrValidation("end_date 不能晚于今天")
	}
	if !eDate.Before(sDate.AddDate(0, 0, 14)) {
		return domain.MedicalReportResponse{}, domain.ErrValidation("就医报告时间范围最长 14 天")
	}
	rangeStartUTC := time.Date(sDate.Year(), sDate.Month(), sDate.Day(), 0, 0, 0, 0, loc).UTC()
	rangeEndUTC := time.Date(eDate.Year(), eDate.Month(), eDate.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1).UTC()
	report, err := s.careRepo.GetMedicalReport(ctx, p.FamilyID, baby, sDate.Format("2006-01-02"), eDate.Format("2006-01-02"), normTZ, rangeStartUTC, rangeEndUTC, now)
	if err != nil {
		return report, err
	}
	if s.growthRepo != nil {
		if latest, gErr := s.growthRepo.GetLatestMeasurement(ctx, p.FamilyID, babyID); gErr == nil && latest != nil {
			enrichMeasurementWithWHO(newBabyGrowthContext(baby), latest)
			report.LatestGrowth = &domain.MedicalGrowthSummary{
				MeasuredAt:       latest.MeasuredAt,
				WeightKg:         latest.WeightKg,
				WeightPercentile: latest.WeightPercentile,
				HeightCm:         latest.HeightCm,
				HeightPercentile: latest.HeightPercentile,
				HeadCm:           latest.HeadCm,
				HeadPercentile:   latest.HeadPercentile,
			}
		}
	}
	return report, nil
}

// validateCareRecordTags verifies that every submitted tag is a preset tag,
// an active family custom tag, or (for updates) already preserved on the record.
func (s *CareService) validateCareRecordTags(ctx context.Context, familyID string, rawTags, preservedTags []string) ([]string, error) {
	if len(rawTags) == 0 {
		return nil, nil
	}
	if len(rawTags) > domain.MaxTagsPerRecord {
		return nil, domain.ErrValidation("每条记录最多选择 3 个标签")
	}
	customTags, err := s.familyRepo.ListCustomTags(ctx, familyID)
	if err != nil {
		return nil, err
	}
	allowedCustom := make(map[string]struct{}, len(customTags)+len(preservedTags))
	for _, ct := range customTags {
		allowedCustom[ct.Name] = struct{}{}
	}
	for _, pt := range preservedTags {
		if trimmed := strings.TrimSpace(pt); trimmed != "" {
			allowedCustom[trimmed] = struct{}{}
		}
	}
	seen := make(map[string]struct{}, len(rawTags))
	out := make([]string, 0, len(rawTags))
	for _, raw := range rawTags {
		tag := strings.TrimSpace(raw)
		if tag == "" {
			return nil, domain.ErrValidation("标签内容不能为空")
		}
		if _, dup := seen[tag]; dup {
			return nil, domain.ErrValidation("记录标签不能重复")
		}
		if !domain.IsPresetTag(tag) {
			if _, ok := allowedCustom[tag]; !ok {
				return nil, domain.ErrValidation("包含未在家庭标签库中注册的标签: " + tag)
			}
		}
		seen[tag] = struct{}{}
		out = append(out, tag)
	}
	return out, nil
}
