#!/usr/bin/env bash
# =============================================================================
# dear-baby 数据库迁移与约束测试
#
# 依赖：docker、bash
# 用法：./server/tests/run_migration_tests.sh
# 环境变量：
#   CONTAINER  容器名（默认 dearbaby-migration-test）
#   PORT       宿主机端口（默认 55432）
#   PG_IMAGE   PostgreSQL 镜像（默认 postgres:16）
# =============================================================================
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
MIGRATIONS="$ROOT/server/migrations"
TESTS="$ROOT/server/tests/migrations"
CONTAINER="${CONTAINER:-dearbaby-migration-test}"
PORT="${PORT:-55432}"
PG_IMAGE="${PG_IMAGE:-postgres:16}"

if ! command -v docker >/dev/null 2>&1; then
  echo "docker is required" >&2
  exit 1
fi

cleanup() {
  docker rm -f "$CONTAINER" >/dev/null 2>&1 || true
}
trap cleanup EXIT
cleanup

docker run -d --rm --name "$CONTAINER" \
  -e POSTGRES_PASSWORD=test \
  -e POSTGRES_DB=test \
  -p "${PORT}:5432" \
  -v "$MIGRATIONS:/migrations:ro" \
  -v "$TESTS:/tests:ro" \
  "$PG_IMAGE" >/dev/null

echo "waiting for postgres..."
# pg_isready also answers against the temporary initdb server that the
# postgres image runs before the real server starts, so require three
# consecutive successful queries to bridge that restart gap.
READY=0
for _ in $(seq 1 60); do
  if docker exec "$CONTAINER" psql -U postgres -d test -tAc "SELECT 1" >/dev/null 2>&1; then
    READY=$((READY + 1))
    if [ "$READY" -ge 3 ]; then
      break
    fi
  else
    READY=0
  fi
  sleep 1
done
docker exec "$CONTAINER" psql -U postgres -d test -tAc "SELECT 1" >/dev/null

apply() {
  local db="$1"; shift
  for f in "$@"; do
    docker exec "$CONTAINER" psql -U postgres -d "$db" -q -v ON_ERROR_STOP=1 \
      -f "/migrations/$f" >/dev/null
  done
}

echo "== applying migrations to fresh database =="
apply test 000001_init_schema.up.sql 000002_seed_defaults.up.sql \
  000003_tenant_integrity_and_sync.up.sql 000004_storage_audit_hardening.up.sql \
  000005_runtime_sequences.up.sql 000006_v11_growth_voice_m2_m3.up.sql \
  000007_admin_console_enhancements.up.sql 000008_custom_family_code_and_site_settings.up.sql \
  000009_admin_account_lifecycle.up.sql 000010_feeding_terminology.up.sql \
  000011_health_photos_and_archive.up.sql 000012_album_diary_fields.up.sql \
  000013_care_records_family_dedup.up.sql 000014_diary_media_limits.up.sql \
  000015_v13_private_deployment.up.sql 000016_album_taken_month_update.up.sql \
  000017_app_releases.up.sql \
  000018_media_thumbnails.up.sql \
  000019_v15_backup_reliability.up.sql

echo "== running constraint probes =="
OUT="$(docker exec "$CONTAINER" psql -U postgres -d test -f /tests/constraints_test.sql 2>&1)"
echo "$OUT" | grep -E "PASS|FAILED|ERROR" || true
if echo "$OUT" | grep -qE "FAILED|ERROR:"; then
  echo "constraint tests FAILED" >&2
  exit 1
fi
PASS_COUNT="$(echo "$OUT" | grep -c "PASS")"
echo "constraint tests passed: $PASS_COUNT checks"

echo "== verifying rollback and re-apply =="
docker exec "$CONTAINER" psql -U postgres -d postgres -q -c "CREATE DATABASE rollback;" >/dev/null
apply rollback 000001_init_schema.up.sql 000002_seed_defaults.up.sql \
  000003_tenant_integrity_and_sync.up.sql 000004_storage_audit_hardening.up.sql \
  000005_runtime_sequences.up.sql 000006_v11_growth_voice_m2_m3.up.sql \
  000007_admin_console_enhancements.up.sql 000008_custom_family_code_and_site_settings.up.sql \
  000009_admin_account_lifecycle.up.sql 000010_feeding_terminology.up.sql \
  000011_health_photos_and_archive.up.sql 000012_album_diary_fields.up.sql \
  000013_care_records_family_dedup.up.sql 000014_diary_media_limits.up.sql \
  000015_v13_private_deployment.up.sql 000016_album_taken_month_update.up.sql \
  000017_app_releases.up.sql \
  000018_media_thumbnails.up.sql \
  000019_v15_backup_reliability.up.sql
echo "== seeding a health upload before 000011 rollback =="
docker exec "$CONTAINER" psql -U postgres -d rollback -q -v ON_ERROR_STOP=1 -c \
  "INSERT INTO families (id, family_code, name, super_admin_email)
   VALUES ('11111111-1111-1111-1111-111111111111','987654','rollback-family','rollback@example.com');" >/dev/null
docker exec "$CONTAINER" psql -U postgres -d rollback -q -v ON_ERROR_STOP=1 -c \
  "INSERT INTO storage_objects (family_id, object_key, bucket, purpose, content_type, size_bytes)
   VALUES ('11111111-1111-1111-1111-111111111111','test/rollback-health-photo','test-bucket','health_photo','image/jpeg',10);" >/dev/null
apply rollback 000019_v15_backup_reliability.down.sql 000018_media_thumbnails.down.sql 000017_app_releases.down.sql 000016_album_taken_month_update.down.sql 000015_v13_private_deployment.down.sql 000014_diary_media_limits.down.sql 000012_album_diary_fields.down.sql 000013_care_records_family_dedup.down.sql
apply rollback 000011_health_photos_and_archive.down.sql
apply rollback 000010_feeding_terminology.down.sql

echo "== verifying 000012 rollback removes album/diary columns =="
ROLLBACK_000012_COLS="$(docker exec "$CONTAINER" psql -U postgres -d rollback -tAc \
  "SELECT count(*) FROM information_schema.columns WHERE table_schema='public' AND ((table_name='baby_album_items' AND column_name IN ('title','description','message')) OR (table_name='growth_diary_entries' AND column_name='album_refs'));")"
if [[ "$ROLLBACK_000012_COLS" != "0" ]]; then
  echo "000012 rollback left album/diary columns behind (count: $ROLLBACK_000012_COLS)" >&2
  exit 1
fi
echo "000012 rollback OK"

echo "== verifying 000012 rollback restores the pre-illness sub-type checks =="
ROLLBACK_ILLNESS="$(docker exec "$CONTAINER" psql -U postgres -d rollback -tAc \
  "SELECT (SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname='chk_care_records_category_subtype') LIKE '%illness%'
       OR (SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname='care_records_sub_type_check') LIKE '%illness%';")"
if [[ "$ROLLBACK_ILLNESS" != "f" ]]; then
  echo "000012 rollback left illness in a category/sub_type check ($ROLLBACK_ILLNESS)" >&2
  exit 1
fi
echo "000012 illness check rollback OK"

echo "== verifying 000013 rollback removes the family dedup index =="
ROLLBACK_DEDUP_IDX="$(docker exec "$CONTAINER" psql -U postgres -d rollback -tAc \
  "SELECT count(*) FROM pg_indexes WHERE schemaname='public' AND indexname='idx_care_records_family_dedup';")"
if [[ "$ROLLBACK_DEDUP_IDX" != "0" ]]; then
  echo "000013 rollback left idx_care_records_family_dedup behind (count: $ROLLBACK_DEDUP_IDX)" >&2
  exit 1
fi
echo "000013 rollback OK"

echo "== verifying 000011 rollback removes health uploads and restores the old purpose check =="
ROLLBACK_HEALTH_OBJ="$(docker exec "$CONTAINER" psql -U postgres -d rollback -tAc \
  "SELECT count(*) FROM storage_objects WHERE object_key='test/rollback-health-photo';")"
if [[ "$ROLLBACK_HEALTH_OBJ" != "0" ]]; then
  echo "000011 rollback left health uploads behind (count: $ROLLBACK_HEALTH_OBJ)" >&2
  exit 1
fi
ROLLBACK_HEALTH_TABLES="$(docker exec "$CONTAINER" psql -U postgres -d rollback -tAc \
  "SELECT count(*) FROM information_schema.tables WHERE table_schema='public' AND table_name IN ('health_documents','health_document_files');")"
if [[ "$ROLLBACK_HEALTH_TABLES" != "0" ]]; then
  echo "000011 rollback left health tables behind (count: $ROLLBACK_HEALTH_TABLES)" >&2
  exit 1
fi
ROLLBACK_HEALTH_FUNCS="$(docker exec "$CONTAINER" psql -U postgres -d rollback -tAc \
  "SELECT count(*) FROM pg_proc WHERE proname IN ('validate_health_document_file','enforce_health_document_limit');")"
if [[ "$ROLLBACK_HEALTH_FUNCS" != "0" ]]; then
  echo "000011 rollback left health functions behind (count: $ROLLBACK_HEALTH_FUNCS)" >&2
  exit 1
fi
ROLLBACK_PURPOSE="$(docker exec "$CONTAINER" psql -U postgres -d rollback -tAc \
  "SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname='storage_objects_purpose_check';")"
if [[ "$ROLLBACK_PURPOSE" == *health_photo* || "$ROLLBACK_PURPOSE" == *health_document* ]]; then
  echo "000011 rollback left health purposes in the constraint: $ROLLBACK_PURPOSE" >&2
  exit 1
fi
echo "000011 rollback OK"

OLD_HERO="为家人设计的极简私密育儿记录：喂奶、尿布、睡眠、生长曲线与就医一页纸，全家实时同步。"
OLD_NOTE="口服疫苗，注意与喂奶间隔"

echo "== verifying feeding terminology rollback =="
ROLLBACK_HERO="$(docker exec "$CONTAINER" psql -U postgres -d rollback -tAc \
  "SELECT value #>> '{}' FROM platform_settings WHERE key='site.hero_subtitle';")"
if [[ "$ROLLBACK_HERO" != "$OLD_HERO" ]]; then
  echo "rollback did not restore hero subtitle default exactly (got: $ROLLBACK_HERO)" >&2
  exit 1
fi
ROLLBACK_NOTE="$(docker exec "$CONTAINER" psql -U postgres -d rollback -tAc \
  "SELECT note FROM vaccine_catalog WHERE code='rotavirus';")"
if [[ "$ROLLBACK_NOTE" != "$OLD_NOTE" ]]; then
  echo "rollback did not restore vaccine note default exactly (got: $ROLLBACK_NOTE)" >&2
  exit 1
fi
echo "feeding terminology rollback OK"

echo "== verifying feeding terminology conditional guard =="
docker exec "$CONTAINER" psql -U postgres -d postgres -q -c "CREATE DATABASE guardtest;" >/dev/null
apply guardtest 000001_init_schema.up.sql 000002_seed_defaults.up.sql \
  000003_tenant_integrity_and_sync.up.sql 000004_storage_audit_hardening.up.sql \
  000005_runtime_sequences.up.sql 000006_v11_growth_voice_m2_m3.up.sql \
  000007_admin_console_enhancements.up.sql 000008_custom_family_code_and_site_settings.up.sql \
  000009_admin_account_lifecycle.up.sql
CUSTOM_HERO="运维自定义的首页副标题"
CUSTOM_NOTE="运维自定义的疫苗备注"
docker exec "$CONTAINER" psql -U postgres -d guardtest -q -v ON_ERROR_STOP=1 -c \
  "UPDATE platform_settings SET value = to_jsonb('$CUSTOM_HERO'::text) WHERE key='site.hero_subtitle';" >/dev/null
docker exec "$CONTAINER" psql -U postgres -d guardtest -q -v ON_ERROR_STOP=1 -c \
  "UPDATE vaccine_catalog SET note = '$CUSTOM_NOTE' WHERE code='rotavirus';" >/dev/null
apply guardtest 000010_feeding_terminology.up.sql
GUARD_HERO="$(docker exec "$CONTAINER" psql -U postgres -d guardtest -tAc \
  "SELECT value #>> '{}' FROM platform_settings WHERE key='site.hero_subtitle';")"
GUARD_NOTE="$(docker exec "$CONTAINER" psql -U postgres -d guardtest -tAc \
  "SELECT note FROM vaccine_catalog WHERE code='rotavirus';")"
if [[ "$GUARD_HERO" != "$CUSTOM_HERO" || "$GUARD_NOTE" != "$CUSTOM_NOTE" ]]; then
  echo "000010 up overwrote curated content (hero: $GUARD_HERO / note: $GUARD_NOTE)" >&2
  exit 1
fi
apply guardtest 000010_feeding_terminology.down.sql
GUARD_HERO_DOWN="$(docker exec "$CONTAINER" psql -U postgres -d guardtest -tAc \
  "SELECT value #>> '{}' FROM platform_settings WHERE key='site.hero_subtitle';")"
GUARD_NOTE_DOWN="$(docker exec "$CONTAINER" psql -U postgres -d guardtest -tAc \
  "SELECT note FROM vaccine_catalog WHERE code='rotavirus';")"
if [[ "$GUARD_HERO_DOWN" != "$CUSTOM_HERO" || "$GUARD_NOTE_DOWN" != "$CUSTOM_NOTE" ]]; then
  echo "000010 down overwrote curated content (hero: $GUARD_HERO_DOWN / note: $GUARD_NOTE_DOWN)" >&2
  exit 1
fi
echo "feeding terminology conditional guard OK"

apply rollback 000009_admin_account_lifecycle.down.sql \
  000008_custom_family_code_and_site_settings.down.sql \
  000007_admin_console_enhancements.down.sql \
  000006_v11_growth_voice_m2_m3.down.sql \
  000005_runtime_sequences.down.sql \
  000004_storage_audit_hardening.down.sql \
  000003_tenant_integrity_and_sync.down.sql

apply rollback 000003_tenant_integrity_and_sync.up.sql \
  000004_storage_audit_hardening.up.sql \
  000005_runtime_sequences.up.sql \
  000006_v11_growth_voice_m2_m3.up.sql \
  000007_admin_console_enhancements.up.sql \
  000008_custom_family_code_and_site_settings.up.sql \
  000009_admin_account_lifecycle.up.sql \
  000010_feeding_terminology.up.sql \
  000011_health_photos_and_archive.up.sql \
  000012_album_diary_fields.up.sql \
  000013_care_records_family_dedup.up.sql \
  000014_diary_media_limits.up.sql

echo "== verifying 000017 app_releases rollback =="
ROLLBACK_APP_RELEASES="$(docker exec "$CONTAINER" psql -U postgres -d rollback -tAc \
  "SELECT count(*) FROM information_schema.tables WHERE table_schema='public' AND table_name='app_releases';")"
if [[ "$ROLLBACK_APP_RELEASES" != "0" ]]; then
  echo "000017 rollback left app_releases table behind (count: $ROLLBACK_APP_RELEASES)" >&2
  exit 1
fi
ROLLBACK_APP_POLICY="$(docker exec "$CONTAINER" psql -U postgres -d rollback -tAc \
  "SELECT count(*) FROM platform_settings WHERE key='app_update.policy';")"
if [[ "$ROLLBACK_APP_POLICY" != "0" ]]; then
  echo "000017 rollback left app_update.policy setting behind (count: $ROLLBACK_APP_POLICY)" >&2
  exit 1
fi
echo "000017 rollback OK"

apply rollback 000017_app_releases.up.sql
REAPPLY_APP_TABLE="$(docker exec "$CONTAINER" psql -U postgres -d rollback -tAc \
  "SELECT count(*) FROM information_schema.tables WHERE table_schema='public' AND table_name='app_releases';")"
if [[ "$REAPPLY_APP_TABLE" != "1" ]]; then
  echo "000017 re-apply did not recreate app_releases (count: $REAPPLY_APP_TABLE)" >&2
  exit 1
fi
REAPPLY_APP_POLICY="$(docker exec "$CONTAINER" psql -U postgres -d rollback -tAc \
  "SELECT count(*) FROM platform_settings WHERE key='app_update.policy';")"
if [[ "$REAPPLY_APP_POLICY" != "1" ]]; then
  echo "000017 re-apply did not restore app_update.policy (count: $REAPPLY_APP_POLICY)" >&2
  exit 1
fi
echo "000017 re-apply OK"

echo "== verifying 000018 media_thumbnails rollback and re-apply =="
apply rollback 000018_media_thumbnails.up.sql
apply rollback 000018_media_thumbnails.down.sql
DOWN_THUMB_COLS="$(docker exec "$CONTAINER" psql -U postgres -d rollback -tAc \
  "SELECT count(*) FROM information_schema.columns WHERE table_schema='public' AND table_name='storage_objects' AND column_name LIKE 'thumb_%';")"
if [[ "$DOWN_THUMB_COLS" != "0" ]]; then
  echo "000018 rollback left thumb_* columns behind (count: $DOWN_THUMB_COLS)" >&2
  exit 1
fi
apply rollback 000018_media_thumbnails.up.sql
REAPPLY_THUMB_COLS="$(docker exec "$CONTAINER" psql -U postgres -d rollback -tAc \
  "SELECT count(*) FROM information_schema.columns WHERE table_schema='public' AND table_name='storage_objects' AND column_name LIKE 'thumb_%';")"
if [[ "$REAPPLY_THUMB_COLS" != "7" ]]; then
  echo "000018 re-apply did not restore all 7 thumb_* columns (count: $REAPPLY_THUMB_COLS)" >&2
  exit 1
fi
echo "000018 rollback and re-apply OK"

echo "all migration tests passed"

echo "== verifying 000015 V1.3 rollback =="
docker exec "$CONTAINER" psql -U postgres -d postgres -q -c "CREATE DATABASE v13rollback;" >/dev/null
apply v13rollback 000001_init_schema.up.sql 000002_seed_defaults.up.sql \
  000003_tenant_integrity_and_sync.up.sql 000004_storage_audit_hardening.up.sql \
  000005_runtime_sequences.up.sql 000006_v11_growth_voice_m2_m3.up.sql \
  000007_admin_console_enhancements.up.sql 000008_custom_family_code_and_site_settings.up.sql \
  000009_admin_account_lifecycle.up.sql 000010_feeding_terminology.up.sql \
  000011_health_photos_and_archive.up.sql 000012_album_diary_fields.up.sql \
  000013_care_records_family_dedup.up.sql 000014_diary_media_limits.up.sql \
  000015_v13_private_deployment.up.sql 000016_album_taken_month_update.up.sql \
  000017_app_releases.up.sql \
  000018_media_thumbnails.up.sql
apply v13rollback 000018_media_thumbnails.down.sql 000017_app_releases.down.sql 000016_album_taken_month_update.down.sql 000015_v13_private_deployment.down.sql
V13_TABLES="$(docker exec "$CONTAINER" psql -U postgres -d v13rollback -tAc \
  "SELECT count(*) FROM information_schema.tables WHERE table_schema='public' AND table_name IN ('upload_sessions','backup_jobs','ephemeral_kv','app_meta','app_flags');")"
if [[ "$V13_TABLES" != "0" ]]; then
  echo "000015 rollback left V1.3 tables behind (count: $V13_TABLES)" >&2
  exit 1
fi
V13_COLS="$(docker exec "$CONTAINER" psql -U postgres -d v13rollback -tAc \
  "SELECT count(*) FROM information_schema.columns WHERE table_name IN ('baby_album_items','storage_objects') AND column_name IN ('taken_month','content_hash','storage_backend','location_source');")"
if [[ "$V13_COLS" != "0" ]]; then
  echo "000015 rollback left V1.3 columns behind (count: $V13_COLS)" >&2
  exit 1
fi
echo "000015 rollback OK"
