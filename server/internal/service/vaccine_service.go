package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
)

type VaccineService struct {
	vaccineRepo *repo.VaccineRepo
	careRepo    *repo.CareRepo
}

func NewVaccineService(vaccineRepo *repo.VaccineRepo, careRepo *repo.CareRepo) *VaccineService {
	return &VaccineService{vaccineRepo: vaccineRepo, careRepo: careRepo}
}

func (s *VaccineService) ListVaccines(ctx context.Context, p domain.MemberPrincipal, babyID string) (domain.VaccineCounts, []domain.VaccineRecord, error) {
	if err := s.careRepo.VerifyBabyInFamily(ctx, p.FamilyID, babyID); err != nil {
		return domain.VaccineCounts{}, nil, err
	}
	return s.vaccineRepo.ListVaccines(ctx, p.FamilyID, babyID, time.Now().UTC())
}

func (s *VaccineService) CreateCustomVaccine(ctx context.Context, p domain.MemberPrincipal, babyID string, clientRef *string, name string, isFree bool, doseNum, totalDoses int, schedDateStr string, specialReminder *string) (domain.VaccineRecord, error) {
	if !isFamilyAdminRole(p.Role) {
		return domain.VaccineRecord{}, domain.ErrForbidden("仅家庭管理员可添加自定义疫苗")
	}
	birthDate, err := s.careRepo.GetBabyBirthday(ctx, p.FamilyID, babyID)
	if err != nil {
		return domain.VaccineRecord{}, err
	}
	if clientRef != nil && utf8.RuneCountInString(strings.TrimSpace(*clientRef)) > 64 {
		return domain.VaccineRecord{}, domain.ErrValidation("client_ref 最多 64 字符")
	}
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 40 {
		return domain.VaccineRecord{}, domain.ErrValidation("疫苗名称长度需在 1–40 字之间")
	}
	if doseNum < 1 || totalDoses > 12 || doseNum > totalDoses {
		return domain.VaccineRecord{}, domain.ErrValidation("剂次与总针数范围无效")
	}
	schedDate, err := time.Parse("2006-01-02", strings.TrimSpace(schedDateStr))
	if err != nil {
		return domain.VaccineRecord{}, domain.ErrValidation("scheduled_date 须为 YYYY-MM-DD")
	}
	if schedDate.Format("2006-01-02") < birthDate.Format("2006-01-02") {
		return domain.VaccineRecord{}, domain.ErrUnprocessable("计划接种日期不能早于宝宝出生日期")
	}
	if specialReminder != nil {
		trimmed := strings.TrimSpace(*specialReminder)
		if utf8.RuneCountInString(trimmed) > 200 {
			return domain.VaccineRecord{}, domain.ErrValidation("专属提醒最多 200 字")
		}
		if trimmed == "" {
			specialReminder = nil
		} else {
			specialReminder = &trimmed
		}
	}
	return s.vaccineRepo.CreateCustomVaccine(ctx, p.FamilyID, babyID, p.MemberID, clientRef, name, isFree, doseNum, totalDoses, schedDate, specialReminder, time.Now().UTC())
}

type VaccinePatchInput struct {
	Action        string  `json:"action"`
	ActualDate    *string `json:"actual_date"`
	ScheduledDate *string `json:"scheduled_date"`
	ClinicName    *string `json:"clinic_name"`
	BatchNumber   *string `json:"batch_number"`
	ReactionNote  *string `json:"reaction_note"`
}

func (s *VaccineService) PatchVaccine(ctx context.Context, p domain.MemberPrincipal, babyID, recordID string, in VaccinePatchInput) (domain.VaccineRecord, error) {
	if !isFamilyAdminRole(p.Role) {
		return domain.VaccineRecord{}, domain.ErrForbidden("仅家庭管理员可修改疫苗计划")
	}
	birthDate, err := s.careRepo.GetBabyBirthday(ctx, p.FamilyID, babyID)
	if err != nil {
		return domain.VaccineRecord{}, err
	}

	loc := domain.LoadLocation(domain.DefaultTimeZone)
	now := time.Now().UTC()
	todayStr := now.In(loc).Format("2006-01-02")
	birthStr := birthDate.Format("2006-01-02")

	var actualDate, schedDate *time.Time
	switch in.Action {
	case "register":
		if in.ActualDate == nil || strings.TrimSpace(*in.ActualDate) == "" {
			return domain.VaccineRecord{}, domain.ErrValidation("接种登记必须提供 actual_date")
		}
		d, err := time.Parse("2006-01-02", strings.TrimSpace(*in.ActualDate))
		if err != nil {
			return domain.VaccineRecord{}, domain.ErrValidation("actual_date 须为 YYYY-MM-DD")
		}
		actualStr := d.Format("2006-01-02")
		if actualStr > todayStr {
			return domain.VaccineRecord{}, domain.ErrUnprocessable("实际接种日期不能晚于今天")
		}
		if actualStr < birthStr {
			return domain.VaccineRecord{}, domain.ErrUnprocessable("实际接种日期不能早于宝宝出生日期")
		}
		actualDate = &d
	case "book":
		if in.ScheduledDate == nil || strings.TrimSpace(*in.ScheduledDate) == "" {
			return domain.VaccineRecord{}, domain.ErrValidation("预约必须提供 scheduled_date")
		}
		d, err := time.Parse("2006-01-02", strings.TrimSpace(*in.ScheduledDate))
		if err != nil {
			return domain.VaccineRecord{}, domain.ErrValidation("scheduled_date 须为 YYYY-MM-DD")
		}
		if d.Format("2006-01-02") < birthStr {
			return domain.VaccineRecord{}, domain.ErrUnprocessable("预约接种日期不能早于宝宝出生日期")
		}
		schedDate = &d
	case "unbook", "skip", "restore":
	default:
		return domain.VaccineRecord{}, domain.ErrValidation("无效的疫苗操作 action")
	}
	if in.ClinicName != nil && utf8.RuneCountInString(strings.TrimSpace(*in.ClinicName)) > 80 {
		return domain.VaccineRecord{}, domain.ErrValidation("接种单位名称最多 80 字")
	}
	if in.BatchNumber != nil && utf8.RuneCountInString(strings.TrimSpace(*in.BatchNumber)) > 64 {
		return domain.VaccineRecord{}, domain.ErrValidation("疫苗批号最多 64 字符")
	}
	if in.ReactionNote != nil && utf8.RuneCountInString(strings.TrimSpace(*in.ReactionNote)) > 255 {
		return domain.VaccineRecord{}, domain.ErrValidation("接种反应备注最多 255 字")
	}

	return s.vaccineRepo.UpdateVaccineAction(ctx, p.FamilyID, babyID, recordID, p.MemberID, in.Action, actualDate, schedDate, in.ClinicName, in.BatchNumber, in.ReactionNote, time.Now().UTC())
}
