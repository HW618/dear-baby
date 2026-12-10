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
for _ in $(seq 1 40); do
  if docker exec "$CONTAINER" pg_isready -U postgres -d test >/dev/null 2>&1; then
    break
  fi
  sleep 1
done
docker exec "$CONTAINER" pg_isready -U postgres -d test >/dev/null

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
  000011_health_photos_and_archive.up.sql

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
  000011_health_photos_and_archive.up.sql
apply rollback 000011_health_photos_and_archive.down.sql
apply rollback 000010_feeding_terminology.down.sql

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
  000011_health_photos_and_archive.up.sql

echo "all migration tests passed"
