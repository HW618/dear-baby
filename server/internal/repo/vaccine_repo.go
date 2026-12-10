package repo

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
)

type VaccineRepo struct {
	pg *Postgres
}

const vaccineSpecialReminderExpr = `COALESCE(NULLIF(vr.detail_payload->>'special_reminder', ''), vc.special_reminder)`

func NewVaccineRepo(pg *Postgres) *VaccineRepo {
	return &VaccineRepo{pg: pg}
}

func (r *VaccineRepo) ListVaccines(ctx context.Context, familyID, babyID string, now time.Time) (domain.VaccineCounts, []domain.VaccineRecord, error) {
	var counts domain.VaccineCounts
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT
			vr.id, vr.baby_id, vr.catalog_id, vr.vaccine_name, vr.is_free,
			vr.dose_number, vr.total_doses, vr.is_custom, vr.status,
			vr.scheduled_date, vr.actual_date, vr.clinic_name, vr.batch_number,
			vr.reaction_note, `+vaccineSpecialReminderExpr+`, vr.client_ref, vr.updated_at
		FROM vaccine_records vr
		LEFT JOIN vaccine_catalog vc ON vc.id = vr.catalog_id
		WHERE vr.family_id = $1 AND vr.baby_id = $2 AND vr.is_deleted = FALSE
		ORDER BY vr.scheduled_date ASC, vr.dose_number ASC, vr.created_at ASC
	`, familyID, babyID)
	if err != nil {
		return counts, nil, err
	}
	defer rows.Close()

	items := make([]domain.VaccineRecord, 0)
	for rows.Next() {
		rec, err := scanVaccineRecord(rows, now)
		if err != nil {
			return counts, nil, err
		}
		items = append(items, rec)
		switch rec.DisplayStatus {
		case domain.VaccineDisplayOverdue:
			counts.Overdue++
		case domain.VaccineStatusPending:
			counts.Pending++
		case domain.VaccineStatusScheduled:
			counts.Scheduled++
		case domain.VaccineStatusCompleted:
			counts.Completed++
		case domain.VaccineStatusSkipped:
			counts.Skipped++
		}
	}
	return counts, items, rows.Err()
}

func scanVaccineRecord(row interface{ Scan(...any) error }, now time.Time) (domain.VaccineRecord, error) {
	var rec domain.VaccineRecord
	var schedDate time.Time
	var actualDate *time.Time
	var updatedAt time.Time
	err := row.Scan(
		&rec.ID, &rec.BabyID, &rec.CatalogID, &rec.VaccineName, &rec.IsFree,
		&rec.DoseNumber, &rec.TotalDoses, &rec.IsCustom, &rec.Status,
		&schedDate, &actualDate, &rec.ClinicName, &rec.BatchNumber,
		&rec.ReactionNote, &rec.SpecialReminder, &rec.ClientRef, &updatedAt,
	)
	if err != nil {
		return rec, err
	}
	rec.ScheduledDate = schedDate.Format("2006-01-02")
	if actualDate != nil {
		s := actualDate.Format("2006-01-02")
		rec.ActualDate = &s
	}
	rec.DisplayStatus = domain.VaccineDisplayStatus(rec.Status, schedDate, now)
	rec.UpdatedAt = &updatedAt
	return rec, nil
}

func (r *VaccineRepo) GetVaccineRecord(ctx context.Context, familyID, babyID, recordID string, now time.Time) (domain.VaccineRecord, error) {
	rec, err := scanVaccineRecord(r.pg.Pool.QueryRow(ctx, `
		SELECT
			vr.id, vr.baby_id, vr.catalog_id, vr.vaccine_name, vr.is_free,
			vr.dose_number, vr.total_doses, vr.is_custom, vr.status,
			vr.scheduled_date, vr.actual_date, vr.clinic_name, vr.batch_number,
			vr.reaction_note, `+vaccineSpecialReminderExpr+`, vr.client_ref, vr.updated_at
		FROM vaccine_records vr
		LEFT JOIN vaccine_catalog vc ON vc.id = vr.catalog_id
		WHERE vr.id = $1 AND vr.family_id = $2 AND vr.baby_id = $3 AND vr.is_deleted = FALSE
	`, recordID, familyID, babyID), now)
	if IsNoRows(err) || IsInvalidTextRep(err) {
		return rec, domain.ErrNotFound("疫苗记录不存在")
	}
	return rec, err
}

func (r *VaccineRepo) CreateCustomVaccine(
	ctx context.Context,
	familyID, babyID, memberID string,
	clientRef *string,
	name string,
	isFree bool,
	doseNumber, totalDoses int,
	scheduledDate time.Time,
	specialReminder *string,
	now time.Time,
) (domain.VaccineRecord, error) {
	if clientRef != nil {
		ref := strings.TrimSpace(*clientRef)
		if ref == "" {
			clientRef = nil
		} else {
			existing, err := scanVaccineRecord(r.pg.Pool.QueryRow(ctx, `
				SELECT
					vr.id, vr.baby_id, vr.catalog_id, vr.vaccine_name, vr.is_free,
					vr.dose_number, vr.total_doses, vr.is_custom, vr.status,
					vr.scheduled_date, vr.actual_date, vr.clinic_name, vr.batch_number,
					vr.reaction_note, `+vaccineSpecialReminderExpr+`, vr.client_ref, vr.updated_at
				FROM vaccine_records vr
				LEFT JOIN vaccine_catalog vc ON vc.id = vr.catalog_id
				WHERE vr.family_id = $1 AND vr.baby_id = $2 AND vr.client_ref = $3 AND vr.is_deleted = FALSE
			`, familyID, babyID, ref), now)
			if err == nil {
				return existing, nil
			}
			clientRef = &ref
		}
	}

	payload := "{}"
	if specialReminder != nil && strings.TrimSpace(*specialReminder) != "" {
		b, _ := json.Marshal(map[string]string{"special_reminder": strings.TrimSpace(*specialReminder)})
		payload = string(b)
	}

	var id string
	err := r.pg.Pool.QueryRow(ctx, `
		INSERT INTO vaccine_records (
			family_id, baby_id, vaccine_name, is_free, dose_number, total_doses,
			is_custom, status, scheduled_date, detail_payload, updated_by_id, client_ref
		) VALUES ($1, $2, $3, $4, $5, $6, TRUE, 'pending', $7, $8::jsonb, $9, $10)
		RETURNING id
	`, familyID, babyID, name, isFree, doseNumber, totalDoses, scheduledDate, payload, memberID, clientRef).Scan(&id)
	if err != nil {
		if _, ok := IsUniqueViolation(err); ok && clientRef != nil {
			// Concurrent retries with the same client_ref can lose the INSERT race.
			existing, qErr := scanVaccineRecord(r.pg.Pool.QueryRow(ctx, `
				SELECT
					vr.id, vr.baby_id, vr.catalog_id, vr.vaccine_name, vr.is_free,
					vr.dose_number, vr.total_doses, vr.is_custom, vr.status,
					vr.scheduled_date, vr.actual_date, vr.clinic_name, vr.batch_number,
					vr.reaction_note, `+vaccineSpecialReminderExpr+`, vr.client_ref, vr.updated_at
				FROM vaccine_records vr
				LEFT JOIN vaccine_catalog vc ON vc.id = vr.catalog_id
				WHERE vr.family_id = $1 AND vr.baby_id = $2 AND vr.client_ref = $3 AND vr.is_deleted = FALSE
			`, familyID, babyID, *clientRef), now)
			if qErr == nil {
				return existing, nil
			}
			if IsNoRows(qErr) {
				return domain.VaccineRecord{}, domain.ErrConflict(domain.ErrCodeRecordIDConflict, "记录 ID 冲突")
			}
			return domain.VaccineRecord{}, qErr
		}
		if IsCheckViolation(err) {
			return domain.VaccineRecord{}, domain.ErrValidation("剂次或总针数超出允许范围")
		}
		return domain.VaccineRecord{}, err
	}
	return r.GetVaccineRecord(ctx, familyID, babyID, id, now)
}

func (r *VaccineRepo) UpdateVaccineAction(
	ctx context.Context,
	familyID, babyID, recordID, memberID, action string,
	actualDate, scheduledDate *time.Time,
	clinicName, batchNumber, reactionNote *string,
	now time.Time,
) (domain.VaccineRecord, error) {
	var tagRows int64
	switch action {
	case "register":
		tag, err := r.pg.Pool.Exec(ctx, `
			UPDATE vaccine_records
			SET status = 'completed',
			    actual_date = $4,
			    clinic_name = COALESCE($5, clinic_name),
			    batch_number = COALESCE($6, batch_number),
			    reaction_note = COALESCE($7, reaction_note),
			    updated_by_id = $8
			WHERE id = $1 AND family_id = $2 AND baby_id = $3 AND is_deleted = FALSE
		`, recordID, familyID, babyID, actualDate, clinicName, batchNumber, reactionNote, memberID)
		if IsInvalidTextRep(err) {
			return domain.VaccineRecord{}, domain.ErrNotFound("疫苗记录不存在")
		}
		if err != nil {
			return domain.VaccineRecord{}, err
		}
		tagRows = tag.RowsAffected()
	case "book":
		tag, err := r.pg.Pool.Exec(ctx, `
			UPDATE vaccine_records
			SET status = 'scheduled',
			    scheduled_date = $4,
			    clinic_name = COALESCE($5, clinic_name),
			    updated_by_id = $6
			WHERE id = $1 AND family_id = $2 AND baby_id = $3 AND is_deleted = FALSE
		`, recordID, familyID, babyID, scheduledDate, clinicName, memberID)
		if IsInvalidTextRep(err) {
			return domain.VaccineRecord{}, domain.ErrNotFound("疫苗记录不存在")
		}
		if err != nil {
			return domain.VaccineRecord{}, err
		}
		tagRows = tag.RowsAffected()
	case "unbook", "restore":
		tag, err := r.pg.Pool.Exec(ctx, `
			UPDATE vaccine_records
			SET status = 'pending',
			    actual_date = NULL,
			    updated_by_id = $4
			WHERE id = $1 AND family_id = $2 AND baby_id = $3 AND is_deleted = FALSE
		`, recordID, familyID, babyID, memberID)
		if IsInvalidTextRep(err) {
			return domain.VaccineRecord{}, domain.ErrNotFound("疫苗记录不存在")
		}
		if err != nil {
			return domain.VaccineRecord{}, err
		}
		tagRows = tag.RowsAffected()
	case "skip":
		tag, err := r.pg.Pool.Exec(ctx, `
			UPDATE vaccine_records
			SET status = 'skipped',
			    updated_by_id = $4
			WHERE id = $1 AND family_id = $2 AND baby_id = $3 AND is_deleted = FALSE
		`, recordID, familyID, babyID, memberID)
		if IsInvalidTextRep(err) {
			return domain.VaccineRecord{}, domain.ErrNotFound("疫苗记录不存在")
		}
		if err != nil {
			return domain.VaccineRecord{}, err
		}
		tagRows = tag.RowsAffected()
	default:
		return domain.VaccineRecord{}, domain.ErrValidation("不支持的疫苗操作")
	}

	if tagRows == 0 {
		return domain.VaccineRecord{}, domain.ErrNotFound("疫苗记录不存在")
	}
	return r.GetVaccineRecord(ctx, familyID, babyID, recordID, now)
}
