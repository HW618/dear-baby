package repo

import (
	"context"
	"encoding/json"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
)

type VoiceRepo struct {
	pg *Postgres
}

func NewVoiceRepo(pg *Postgres) *VoiceRepo {
	return &VoiceRepo{pg: pg}
}

func (r *VoiceRepo) GetVoiceSettings(ctx context.Context) (enabled bool, dailyQuota int) {
	enabled = true
	dailyQuota = 100
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT key, value FROM platform_settings
		WHERE key IN ('voice.enabled', 'voice.daily_quota_per_family')
	`)
	if err != nil {
		return enabled, dailyQuota
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var raw []byte
		if err := rows.Scan(&k, &raw); err == nil {
			switch k {
			case domain.SettingVoiceEnabled:
				_ = json.Unmarshal(raw, &enabled)
			case domain.SettingVoiceDailyQuota:
				_ = json.Unmarshal(raw, &dailyQuota)
			}
		}
	}
	if dailyQuota < 1 {
		dailyQuota = 100
	}
	return enabled, dailyQuota
}

func (r *VoiceRepo) UpdateVoiceSettings(ctx context.Context, enabled *bool, dailyQuota *int, adminID string) error {
	if enabled != nil {
		if err := upsertPlatformSetting(ctx, r.pg.Pool, domain.SettingVoiceEnabled, *enabled, &adminID); err != nil {
			return err
		}
	}
	if dailyQuota != nil {
		if err := upsertPlatformSetting(ctx, r.pg.Pool, domain.SettingVoiceDailyQuota, *dailyQuota, &adminID); err != nil {
			return err
		}
	}
	return nil
}

func (r *VoiceRepo) InsertParseLog(ctx context.Context, familyID, babyID, memberID, inputType, provider, status string, parsedCount, latencyMs int, errSummary *string) {
	_, _ = r.pg.Pool.Exec(ctx, `
		INSERT INTO voice_parse_logs (
			family_id, baby_id, member_id, input_type, provider, status,
			parsed_count, latency_ms, error_summary
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
	`, familyID, babyID, memberID, inputType, provider, status, parsedCount, latencyMs, errSummary)
}

func (r *VoiceRepo) GetVoiceStats24h(ctx context.Context, now time.Time) (domain.AdminVoiceStatsResponse, error) {
	enabled, quota := r.GetVoiceSettings(ctx)
	res := domain.AdminVoiceStatsResponse{
		Enabled:             enabled,
		DailyQuotaPerFamily: quota,
	}
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT
			count(*)::int,
			count(*) FILTER (WHERE status = 'saved')::int,
			count(*) FILTER (WHERE status = 'needs_confirmation')::int,
			count(*) FILTER (WHERE status = 'failed')::int,
			COALESCE(AVG(latency_ms), 0)::int
		FROM voice_parse_logs
		WHERE created_at >= $1
	`, now.Add(-24*time.Hour)).Scan(
		&res.Total24h, &res.Saved24h, &res.NeedsConfirmation24, &res.Failed24h, &res.AvgLatencyMs,
	)
	return res, err
}

func (r *VoiceRepo) GetVoiceParseContext(ctx context.Context, familyID, babyID string) (lastBrand string, activeSleepID *string, customTags []string) {
	_ = r.pg.Pool.QueryRow(ctx, `
		SELECT COALESCE(detail_payload->>'brand', '')
		FROM care_records
		WHERE family_id = $1 AND baby_id = $2 AND sub_type = 'formula' AND is_deleted = FALSE
		  AND detail_payload ? 'brand'
		ORDER BY start_time DESC
		LIMIT 1
	`, familyID, babyID).Scan(&lastBrand)

	var sid string
	if err := r.pg.Pool.QueryRow(ctx, `
		SELECT id FROM care_records
		WHERE family_id = $1 AND baby_id = $2 AND category = 'sleep' AND status = 'in_progress' AND is_deleted = FALSE
		LIMIT 1
	`, familyID, babyID).Scan(&sid); err == nil && sid != "" {
		activeSleepID = &sid
	}

	rows, err := r.pg.Pool.Query(ctx, `SELECT name FROM family_custom_tags WHERE family_id = $1 ORDER BY created_at ASC`, familyID)
	if err == nil {
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err == nil {
				customTags = append(customTags, n)
			}
		}
		rows.Close()
	}
	return lastBrand, activeSleepID, customTags
}
