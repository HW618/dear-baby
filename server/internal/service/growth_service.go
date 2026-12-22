package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/google/uuid"
)

type GrowthService struct {
	growthRepo *repo.GrowthRepo
	babyRepo   *repo.BabyRepo
	careRepo   *repo.CareRepo
	familyRepo *repo.FamilyRepo
	albumRepo  *repo.AlbumRepo
	storage    repo.ObjectStore
}

func NewGrowthService(
	growthRepo *repo.GrowthRepo,
	babyRepo *repo.BabyRepo,
	careRepo *repo.CareRepo,
	familyRepo *repo.FamilyRepo,
	albumRepo *repo.AlbumRepo,
	storage repo.ObjectStore,
) *GrowthService {
	return &GrowthService{
		growthRepo: growthRepo,
		babyRepo:   babyRepo,
		careRepo:   careRepo,
		familyRepo: familyRepo,
		albumRepo:  albumRepo,
		storage:    storage,
	}
}

func parseBabyDatesForGrowth(b domain.BabyProfile) (time.Time, *time.Time) {
	loc := domain.LoadLocation(domain.DefaultTimeZone)
	bday, _ := time.ParseInLocation("2006-01-02", b.Birthday, loc)
	var exp *time.Time
	if b.ExpectedBirthday != nil && *b.ExpectedBirthday != "" {
		if parsed, err := time.ParseInLocation("2006-01-02", *b.ExpectedBirthday, loc); err == nil {
			exp = &parsed
		}
	}
	return bday, exp
}

// babyGrowthContext caches the per-baby inputs shared by every measurement in
// one response, so enrichment does not re-parse the timezone per row.
type babyGrowthContext struct {
	birthday time.Time
	expected *time.Time
	gender   string
}

func newBabyGrowthContext(b domain.BabyProfile) babyGrowthContext {
	bday, exp := parseBabyDatesForGrowth(b)
	gender := b.Gender
	if gender != "boy" && gender != "girl" {
		gender = "boy"
	}
	return babyGrowthContext{birthday: bday, expected: exp, gender: gender}
}

func enrichMeasurementWithWHO(ctx babyGrowthContext, m *domain.GrowthMeasurement) {
	ageM, _ := domain.CalcGrowthAgeMonths(ctx.birthday, ctx.expected, m.MeasuredAt, false)
	m.AgeMonths = ageM
	if m.WeightKg != nil {
		_, pct := domain.EvaluateWHOGrowth("weight", ctx.gender, ageM, *m.WeightKg)
		m.WeightPercentile = pct
	}
	if m.HeightCm != nil {
		_, pct := domain.EvaluateWHOGrowth("height", ctx.gender, ageM, *m.HeightCm)
		m.HeightPercentile = pct
	}
	if m.HeadCm != nil {
		_, pct := domain.EvaluateWHOGrowth("head", ctx.gender, ageM, *m.HeadCm)
		m.HeadPercentile = pct
	}
}

func (s *GrowthService) checkGrowthEditPermission(ctx context.Context, p domain.MemberPrincipal, creatorID string) error {
	if isFamilyAdminRole(p.Role) || creatorID == p.MemberID {
		return nil
	}
	fam, err := s.familyRepo.GetFamilyDetail(ctx, p.FamilyID, p.MemberID, time.Now().UTC())
	if err != nil {
		return err
	}
	if fam.Family.AllowMutualEdit {
		return nil
	}
	return domain.ErrForbidden("当前家庭协同设置仅允许修改或删除自己创建的记录")
}

func (s *GrowthService) ListMeasurements(ctx context.Context, p domain.MemberPrincipal, babyID string, limit int) ([]domain.GrowthMeasurement, error) {
	baby, err := s.babyRepo.GetBaby(ctx, p.FamilyID, babyID, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	items, err := s.growthRepo.ListMeasurements(ctx, p.FamilyID, babyID, limit)
	if err != nil {
		return nil, err
	}
	ctxGrowth := newBabyGrowthContext(baby)
	for i := range items {
		enrichMeasurementWithWHO(ctxGrowth, &items[i])
	}
	return items, nil
}

func validateMeasurementValues(weightKg, heightCm, headCm *float64, note *string) error {
	if weightKg == nil && heightCm == nil && headCm == nil {
		return domain.ErrValidation("请至少填写体重、身高或头围中的一项")
	}
	if weightKg != nil && (*weightKg < 0.3 || *weightKg > 50.0) {
		return domain.ErrValidation("体重须在 0.3–50.0 kg 之间")
	}
	if heightCm != nil && (*heightCm < 25.0 || *heightCm > 150.0) {
		return domain.ErrValidation("身高/身长须在 25.0–150.0 cm 之间")
	}
	if headCm != nil && (*headCm < 20.0 || *headCm > 65.0) {
		return domain.ErrValidation("头围须在 20.0–65.0 cm 之间")
	}
	if note != nil && utf8.RuneCountInString(*note) > 300 {
		return domain.ErrValidation("测量备注最多 300 字")
	}
	return nil
}

func (s *GrowthService) CreateMeasurement(ctx context.Context, p domain.MemberPrincipal, babyID string, req domain.CreateGrowthMeasurementRequest) (domain.GrowthMeasurement, bool, error) {
	if p.Role == domain.MemberRoleViewer {
		return domain.GrowthMeasurement{}, false, domain.ErrForbidden("只读观察者不能记录生长数据")
	}
	if _, err := uuid.Parse(req.ID); err != nil {
		return domain.GrowthMeasurement{}, false, domain.ErrValidation("id 须为合法 UUID")
	}
	baby, err := s.babyRepo.GetBaby(ctx, p.FamilyID, babyID, time.Now().UTC())
	if err != nil {
		return domain.GrowthMeasurement{}, false, err
	}
	existing, conflict, err := s.growthRepo.CheckMeasurementConflictOrReplay(ctx, p.FamilyID, babyID, req.ID)
	if err != nil {
		return domain.GrowthMeasurement{}, false, err
	}
	if conflict {
		return domain.GrowthMeasurement{}, false, domain.ErrConflict(domain.ErrCodeRecordIDConflict, "记录 ID 冲突")
	}
	if existing != nil {
		enrichMeasurementWithWHO(newBabyGrowthContext(baby), existing)
		return *existing, true, nil
	}

	if req.MeasuredAt.IsZero() {
		return domain.GrowthMeasurement{}, false, domain.ErrValidation("缺少 measured_at")
	}
	if req.MeasuredAt.After(time.Now().UTC().Add(5 * time.Minute)) {
		return domain.GrowthMeasurement{}, false, domain.ErrValidation("测量时间不能晚于当前时间")
	}
	if err := validateMeasurementValues(req.WeightKg, req.HeightCm, req.HeadCm, req.Note); err != nil {
		return domain.GrowthMeasurement{}, false, err
	}

	created, err := s.growthRepo.CreateMeasurement(ctx, p.FamilyID, babyID, p.MemberID, req)
	if err != nil {
		return domain.GrowthMeasurement{}, false, err
	}
	enrichMeasurementWithWHO(newBabyGrowthContext(baby), &created)
	return created, false, nil
}

func (s *GrowthService) UpdateMeasurement(ctx context.Context, p domain.MemberPrincipal, babyID, measurementID string, req domain.UpdateGrowthMeasurementRequest, expectedVersion *int64) (domain.GrowthMeasurement, error) {
	if p.Role == domain.MemberRoleViewer {
		return domain.GrowthMeasurement{}, domain.ErrForbidden("只读观察者不能修改生长数据")
	}
	baby, err := s.babyRepo.GetBaby(ctx, p.FamilyID, babyID, time.Now().UTC())
	if err != nil {
		return domain.GrowthMeasurement{}, err
	}
	cur, err := s.growthRepo.GetMeasurementByID(ctx, p.FamilyID, babyID, measurementID)
	if err != nil {
		return domain.GrowthMeasurement{}, err
	}
	if cur.IsDeleted {
		return domain.GrowthMeasurement{}, domain.ErrNotFound("生长测量记录不存在")
	}
	if err := s.checkGrowthEditPermission(ctx, p, cur.CreatorID); err != nil {
		return domain.GrowthMeasurement{}, err
	}
	if req.MeasuredAt != nil && req.MeasuredAt.After(time.Now().UTC().Add(5*time.Minute)) {
		return domain.GrowthMeasurement{}, domain.ErrValidation("测量时间不能晚于当前时间")
	}
	w, h, hd := cur.WeightKg, cur.HeightCm, cur.HeadCm
	if req.ClearWeight {
		w = nil
	} else if req.WeightKg != nil {
		w = req.WeightKg
	}
	if req.ClearHeight {
		h = nil
	} else if req.HeightCm != nil {
		h = req.HeightCm
	}
	if req.ClearHead {
		hd = nil
	} else if req.HeadCm != nil {
		hd = req.HeadCm
	}
	if req.Note != nil {
		trimmed := strings.TrimSpace(*req.Note)
		if trimmed == "" {
			req.ClearNote = true
			req.Note = nil
		} else {
			req.Note = &trimmed
		}
	}
	if err := validateMeasurementValues(w, h, hd, req.Note); err != nil {
		return domain.GrowthMeasurement{}, err
	}

	updated, err := s.growthRepo.UpdateMeasurement(ctx, p.FamilyID, babyID, measurementID, p.MemberID, req, expectedVersion)
	if err != nil {
		return domain.GrowthMeasurement{}, err
	}
	enrichMeasurementWithWHO(newBabyGrowthContext(baby), &updated)
	return updated, nil
}

func (s *GrowthService) DeleteMeasurement(ctx context.Context, p domain.MemberPrincipal, babyID, measurementID string) error {
	if p.Role == domain.MemberRoleViewer {
		return domain.ErrForbidden("只读观察者不能删除生长数据")
	}
	cur, err := s.growthRepo.GetMeasurementByID(ctx, p.FamilyID, babyID, measurementID)
	if err != nil {
		return err
	}
	if cur.IsDeleted {
		return domain.ErrNotFound("生长测量记录不存在")
	}
	if err := s.checkGrowthEditPermission(ctx, p, cur.CreatorID); err != nil {
		return err
	}
	return s.growthRepo.SoftDeleteMeasurement(ctx, p.FamilyID, babyID, measurementID, p.MemberID)
}

func (s *GrowthService) GetGrowthCurves(ctx context.Context, p domain.MemberPrincipal, babyID, metric string, useCorrectedAge bool) (domain.GrowthCurvesResponse, error) {
	if metric == "" {
		metric = "weight"
	}
	var unit string
	switch metric {
	case "weight":
		unit = "kg"
	case "height":
		unit = "cm"
	case "head":
		unit = "cm"
	default:
		return domain.GrowthCurvesResponse{}, domain.ErrValidation("metric 仅支持 weight / height / head")
	}

	baby, err := s.babyRepo.GetBaby(ctx, p.FamilyID, babyID, time.Now().UTC())
	if err != nil {
		return domain.GrowthCurvesResponse{}, err
	}
	bday, exp := parseBabyDatesForGrowth(baby)
	refGender := baby.Gender
	var notice *string
	if refGender != "boy" && refGender != "girl" {
		refGender = "boy"
		msg := "当前宝宝性别尚未设置，参考曲线暂按通用标准展示；完善性别后将自动匹配专属 WHO 曲线"
		notice = &msg
	}

	measurements, err := s.growthRepo.ListMeasurements(ctx, p.FamilyID, babyID, 500)
	if err != nil {
		return domain.GrowthCurvesResponse{}, err
	}

	points := make([]domain.BabyCurvePoint, 0, len(measurements)+1)
	hasBirthPoint := false
	correctedApplied := false

	// Sort chronologically ascending for curve rendering
	for i := len(measurements) - 1; i >= 0; i-- {
		m := measurements[i]
		var val *float64
		switch metric {
		case "weight":
			val = m.WeightKg
		case "height":
			val = m.HeightCm
		case "head":
			val = m.HeadCm
		}
		if val == nil {
			continue
		}
		ageM, corr := domain.CalcGrowthAgeMonths(bday, exp, m.MeasuredAt, useCorrectedAge)
		if corr {
			correctedApplied = true
		}
		if ageM < 0.1 {
			hasBirthPoint = true
		}
		z, pct := domain.EvaluateWHOGrowth(metric, refGender, ageM, *val)
		points = append(points, domain.BabyCurvePoint{
			MeasurementID: m.ID,
			MeasuredAt:    m.MeasuredAt,
			AgeMonths:     ageM,
			Value:         *val,
			ZScore:        z,
			Percentile:    pct,
		})
	}

	// Inject birth baseline if missing from explicit measurements
	if !hasBirthPoint {
		var birthVal *float64
		if metric == "weight" {
			birthVal = baby.BirthWeightKg
		} else if metric == "height" {
			birthVal = baby.BirthLengthCm
		}
		if birthVal != nil && *birthVal > 0 {
			z, pct := domain.EvaluateWHOGrowth(metric, refGender, 0, *birthVal)
			baseline := domain.BabyCurvePoint{
				MeasurementID:   "birth-baseline",
				MeasuredAt:      bday.UTC(),
				AgeMonths:       0,
				Value:           *birthVal,
				ZScore:          z,
				Percentile:      pct,
				IsBirthBaseline: true,
			}
			points = append([]domain.BabyCurvePoint{baseline}, points...)
		}
	}

	return domain.GrowthCurvesResponse{
		BabyID:              babyID,
		Gender:              baby.Gender,
		Metric:              metric,
		Unit:                unit,
		UseCorrectedAge:     useCorrectedAge,
		CorrectedAgeApplied: correctedApplied,
		Notice:              notice,
		WHOReference:        domain.BuildWHOReferenceCurve(metric, refGender),
		BabyPoints:          points,
	}, nil
}

func (s *GrowthService) RequestDiaryPhotoUploadURL(ctx context.Context, p domain.MemberPrincipal, babyID, contentType string, sizeBytes int64) (domain.ObjectUploadURLResponse, error) {
	if p.Role == domain.MemberRoleViewer {
		return domain.ObjectUploadURLResponse{}, domain.ErrForbidden("只读观察者不能上传日记配图")
	}
	if err := ensureStorageAvailable(s.storage); err != nil {
		return domain.ObjectUploadURLResponse{}, err
	}
	if err := s.careRepo.VerifyBabyInFamily(ctx, p.FamilyID, babyID); err != nil {
		return domain.ObjectUploadURLResponse{}, err
	}
	if !domain.IsAllowedImageMIME(contentType) && !domain.IsAllowedAlbumVideoMIME(contentType) {
		return domain.ObjectUploadURLResponse{}, domain.ErrValidation("仅支持 JPG / PNG / WebP 图片或 MP4 / MOV 视频")
	}
	_, ttlMin := s.growthRepo.GetStorageLimits(ctx)
	if sizeBytes < 1 || sizeBytes > domain.MaxMediaObjectBytes {
		if sizeBytes > domain.MaxMediaObjectBytes {
			return domain.ObjectUploadURLResponse{}, domain.ErrPayloadTooLarge("文件大小不能超过 50MB")
		}
		return domain.ObjectUploadURLResponse{}, domain.ErrValidation("文件大小不能为空")
	}
	objectKey := buildMediaObjectKey(p.FamilyID, babyID, "diary", contentType)
	ttl := resolvePresignedTTL(s.storage, ttlMin)
	uploadURL, err := presignUploadURL(ctx, s.storage, objectKey, contentType, sizeBytes, ttl)
	if err != nil {
		return domain.ObjectUploadURLResponse{}, err
	}
	objID, err := s.growthRepo.CreateStorageObject(ctx, p.FamilyID, p.MemberID, s.storage.Bucket(), s.storage.Backend(), objectKey, domain.StoragePurposeDiaryPhoto, contentType, sizeBytes, "growth_diary_entry", nil)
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

func (s *GrowthService) ListDiaryEntries(ctx context.Context, p domain.MemberPrincipal, babyID, entryType string, limit int, cursor string) (domain.DiaryListResponse, error) {
	if err := s.careRepo.VerifyBabyInFamily(ctx, p.FamilyID, babyID); err != nil {
		return domain.DiaryListResponse{}, err
	}
	if entryType == "" {
		entryType = "all"
	}
	if entryType != "all" && entryType != "milestone" && entryType != "wish" {
		return domain.DiaryListResponse{}, domain.ErrValidation("entry_type 仅支持 all / milestone / wish")
	}
	milestones, err := s.growthRepo.ListMilestoneCatalogForBaby(ctx, p.FamilyID, babyID)
	if err != nil {
		return domain.DiaryListResponse{}, err
	}
	entries, nextCursor, err := s.growthRepo.ListDiaryEntries(ctx, p.FamilyID, babyID, entryType, limit, cursor)
	if err != nil {
		return domain.DiaryListResponse{}, err
	}
	for i := range entries {
		resolveMediaAttachmentURLs(ctx, s.storage, entries[i].Photos)
	}
	return domain.DiaryListResponse{
		Milestones: milestones,
		Entries:    entries,
		NextCursor: nextCursor,
	}, nil
}

func (s *GrowthService) CreateDiaryEntry(ctx context.Context, p domain.MemberPrincipal, babyID string, req domain.CreateDiaryEntryRequest) (domain.GrowthDiaryEntry, bool, error) {
	if p.Role == domain.MemberRoleViewer {
		return domain.GrowthDiaryEntry{}, false, domain.ErrForbidden("只读观察者不能发布成长日记")
	}
	if _, err := uuid.Parse(req.ID); err != nil {
		return domain.GrowthDiaryEntry{}, false, domain.ErrValidation("id 须为合法 UUID")
	}
	if err := s.careRepo.VerifyBabyInFamily(ctx, p.FamilyID, babyID); err != nil {
		return domain.GrowthDiaryEntry{}, false, err
	}
	existing, conflict, err := s.growthRepo.CheckDiaryConflictOrReplay(ctx, p.FamilyID, babyID, req.ID)
	if err != nil {
		return domain.GrowthDiaryEntry{}, false, err
	}
	if conflict {
		return domain.GrowthDiaryEntry{}, false, domain.ErrConflict(domain.ErrCodeRecordIDConflict, "日记 ID 冲突")
	}
	if existing != nil {
		resolveMediaAttachmentURLs(ctx, s.storage, existing.Photos)
		return *existing, true, nil
	}

	if req.EntryType != "milestone" && req.EntryType != "wish" {
		return domain.GrowthDiaryEntry{}, false, domain.ErrValidation("entry_type 仅支持 milestone 或 wish")
	}
	if req.EntryType == "wish" && req.CatalogCode != nil && strings.TrimSpace(*req.CatalogCode) != "" {
		return domain.GrowthDiaryEntry{}, false, domain.ErrValidation("家人寄语不能绑定里程碑目录编码")
	}
	loc := domain.LoadLocation(domain.DefaultTimeZone)
	entryDate, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(req.EntryDate), loc)
	if err != nil {
		return domain.GrowthDiaryEntry{}, false, domain.ErrValidation("entry_date 须为 YYYY-MM-DD")
	}
	req.Title = strings.TrimSpace(req.Title)
	if n := utf8.RuneCountInString(req.Title); n < 1 || n > 40 {
		return domain.GrowthDiaryEntry{}, false, domain.ErrValidation("日记标题长度需在 1–40 字之间")
	}
	if req.Content != nil && utf8.RuneCountInString(*req.Content) > 500 {
		return domain.GrowthDiaryEntry{}, false, domain.ErrValidation("日记正文最多 500 字")
	}
	if len(req.PhotoObjectIDs) > 4 {
		return domain.GrowthDiaryEntry{}, false, domain.ErrValidation("每条日记最多附带 3 张图片 + 1 段视频")
	}
	if len(req.PhotoObjectIDs) > 0 {
		imgN, vidN, err := validateOwnedActiveObjects(ctx, s.storage, s.growthRepo.GetStorageObjectsByIDs, p.FamilyID, domain.StoragePurposeDiaryPhoto, domain.MaxMediaObjectBytes, true, true, req.ID, req.PhotoObjectIDs)
		if err != nil {
			return domain.GrowthDiaryEntry{}, false, err
		}
		if imgN > 3 || vidN > 1 {
			return domain.GrowthDiaryEntry{}, false, domain.ErrValidation("每条日记最多附带 3 张图片 + 1 段视频")
		}
	}
	if req.AlbumRefs == nil {
		req.AlbumRefs = []string{}
	}
	if err := s.growthRepo.ValidateDiaryAlbumRefs(ctx, p.FamilyID, babyID, "", req.AlbumRefs); err != nil {
		return domain.GrowthDiaryEntry{}, false, err
	}

	created, err := s.growthRepo.CreateDiaryEntry(ctx, p.FamilyID, babyID, p.MemberID, entryDate, req)
	if err != nil {
		return domain.GrowthDiaryEntry{}, false, err
	}
	resolveMediaAttachmentURLs(ctx, s.storage, created.Photos)
	return created, false, nil
}

func (s *GrowthService) UpdateDiaryEntry(ctx context.Context, p domain.MemberPrincipal, babyID, entryID string, req domain.UpdateDiaryEntryRequest, expectedVersion *int64) (domain.GrowthDiaryEntry, error) {
	if p.Role == domain.MemberRoleViewer {
		return domain.GrowthDiaryEntry{}, domain.ErrForbidden("只读观察者不能修改成长日记")
	}
	cur, err := s.growthRepo.GetDiaryEntryByID(ctx, p.FamilyID, babyID, entryID)
	if err != nil {
		return domain.GrowthDiaryEntry{}, err
	}
	if cur.IsDeleted {
		return domain.GrowthDiaryEntry{}, domain.ErrNotFound("成长日记条目不存在")
	}
	if err := s.checkGrowthEditPermission(ctx, p, cur.CreatorID); err != nil {
		return domain.GrowthDiaryEntry{}, err
	}

	var parsedDate *time.Time
	if req.EntryDate != nil {
		loc := domain.LoadLocation(domain.DefaultTimeZone)
		d, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(*req.EntryDate), loc)
		if err != nil {
			return domain.GrowthDiaryEntry{}, domain.ErrValidation("entry_date 须为 YYYY-MM-DD")
		}
		parsedDate = &d
	}
	if req.Title != nil {
		t := strings.TrimSpace(*req.Title)
		if n := utf8.RuneCountInString(t); n < 1 || n > 40 {
			return domain.GrowthDiaryEntry{}, domain.ErrValidation("日记标题长度需在 1–40 字之间")
		}
		req.Title = &t
	}
	if req.Content != nil && utf8.RuneCountInString(*req.Content) > 500 {
		return domain.GrowthDiaryEntry{}, domain.ErrValidation("日记正文最多 500 字")
	}
	if req.ClearContent {
		req.Content = nil
	}
	if req.PhotoObjectIDs != nil {
		if len(*req.PhotoObjectIDs) > 4 {
			return domain.GrowthDiaryEntry{}, domain.ErrValidation("每条日记最多附带 3 张图片 + 1 段视频")
		}
		if len(*req.PhotoObjectIDs) > 0 {
			imgN, vidN, err := validateOwnedActiveObjects(ctx, s.storage, s.growthRepo.GetStorageObjectsByIDs, p.FamilyID, domain.StoragePurposeDiaryPhoto, domain.MaxMediaObjectBytes, true, true, entryID, *req.PhotoObjectIDs)
			if err != nil {
				return domain.GrowthDiaryEntry{}, err
			}
			if imgN > 3 || vidN > 1 {
				return domain.GrowthDiaryEntry{}, domain.ErrValidation("每条日记最多附带 3 张图片 + 1 段视频")
			}
		}
	}
	if req.AlbumRefs != nil {
		if err := s.growthRepo.ValidateDiaryAlbumRefs(ctx, p.FamilyID, babyID, entryID, *req.AlbumRefs); err != nil {
			return domain.GrowthDiaryEntry{}, err
		}
	}

	updated, err := s.growthRepo.UpdateDiaryEntry(ctx, p.FamilyID, babyID, entryID, p.MemberID, parsedDate, req.Title, req.Content, req.PhotoObjectIDs, req.AlbumRefs, req.ClearContent, expectedVersion)
	if err != nil {
		return domain.GrowthDiaryEntry{}, err
	}
	resolveMediaAttachmentURLs(ctx, s.storage, updated.Photos)
	return updated, nil
}

func (s *GrowthService) DeleteDiaryEntry(ctx context.Context, p domain.MemberPrincipal, babyID, entryID string, deleteLinkedPhotos bool) error {
	if p.Role == domain.MemberRoleViewer {
		return domain.ErrForbidden("只读观察者不能删除成长日记")
	}
	cur, err := s.growthRepo.GetDiaryEntryByID(ctx, p.FamilyID, babyID, entryID)
	if err != nil {
		return err
	}
	if cur.IsDeleted {
		return domain.ErrNotFound("成长日记条目不存在")
	}
	if err := s.checkGrowthEditPermission(ctx, p, cur.CreatorID); err != nil {
		return err
	}
	if deleteLinkedPhotos && len(cur.AlbumRefs) > 0 {
		// Linked album items may have been uploaded by other members; apply the
		// same ownership rules as the album delete endpoints before removing them.
		if err := s.checkAlbumDeletePermission(ctx, p, babyID, cur.AlbumRefs); err != nil {
			return err
		}
	}
	return s.growthRepo.SoftDeleteDiaryEntry(ctx, p.FamilyID, babyID, entryID, p.MemberID, deleteLinkedPhotos)
}

// checkAlbumDeletePermission lets admins delete any album item, uploads of the
// caller always, and everyone else only when the family allows mutual edits.
func (s *GrowthService) checkAlbumDeletePermission(ctx context.Context, p domain.MemberPrincipal, babyID string, itemIDs []string) error {
	if isFamilyAdminRole(p.Role) {
		return nil
	}
	metas, err := s.albumRepo.GetAlbumItemMetas(ctx, p.FamilyID, babyID, itemIDs)
	if err != nil {
		return err
	}
	needFamilySetting := false
	for _, id := range itemIDs {
		meta, ok := metas[id]
		if !ok || meta.IsDeleted || meta.UploaderID == p.MemberID {
			continue
		}
		needFamilySetting = true
		break
	}
	if !needFamilySetting {
		return nil
	}
	fam, err := s.familyRepo.GetFamilyDetail(ctx, p.FamilyID, p.MemberID, time.Now().UTC())
	if err != nil {
		return err
	}
	if fam.Family.AllowMutualEdit {
		return nil
	}
	return domain.ErrForbidden("当前家庭协同设置仅允许编辑或删除自己上传的相册条目")
}

func (s *GrowthService) SyncGrowth(ctx context.Context, p domain.MemberPrincipal, babyID, sinceStr, sinceIDStr string, limit int, includeDiary bool) (domain.GrowthSyncResponse, error) {
	baby, err := s.babyRepo.GetBaby(ctx, p.FamilyID, babyID, time.Now().UTC())
	if err != nil {
		return domain.GrowthSyncResponse{}, err
	}
	since := time.Unix(0, 0).UTC()
	if strings.TrimSpace(sinceStr) != "" {
		t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(sinceStr))
		if err != nil {
			t, err = time.Parse(time.RFC3339, strings.TrimSpace(sinceStr))
			if err != nil {
				return domain.GrowthSyncResponse{}, domain.ErrBadRequest("since 须为 RFC3339 时间")
			}
		}
		since = t.UTC()
	}
	sinceID := uuid.Nil.String()
	if strings.TrimSpace(sinceIDStr) != "" {
		if _, err := uuid.Parse(sinceIDStr); err != nil {
			return domain.GrowthSyncResponse{}, domain.ErrBadRequest("since_id 须为合法 UUID")
		}
		sinceID = sinceIDStr
	}

	res, err := s.growthRepo.SyncGrowth(ctx, p.FamilyID, babyID, since, sinceID, limit, includeDiary)
	if err != nil {
		return res, err
	}
	ctxGrowth := newBabyGrowthContext(baby)
	for i := range res.UpsertedMeasurements {
		enrichMeasurementWithWHO(ctxGrowth, &res.UpsertedMeasurements[i])
	}
	for i := range res.UpsertedDiaryEntries {
		resolveMediaAttachmentURLs(ctx, s.storage, res.UpsertedDiaryEntries[i].Photos)
	}
	return res, nil
}
