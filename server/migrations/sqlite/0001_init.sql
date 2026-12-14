-- SQLite schema for the default zero-dependency database backend.
-- Generated from the final PostgreSQL schema (000001-000015); keep the two
-- engines structurally equivalent when either side changes.
-- Timestamps use a fixed UTC millisecond format so (updated_at, id) cursors sort correctly.

CREATE TABLE IF NOT EXISTS admin_sessions (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    admin_user_id TEXT NOT NULL,
    refresh_token_hash TEXT NOT NULL,
    user_agent TEXT,
    ip_address TEXT,
    expires_at TIMESTAMP NOT NULL,
    revoked_at TIMESTAMP,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT admin_sessions_pkey PRIMARY KEY (id),
    CONSTRAINT admin_sessions_refresh_token_hash_key UNIQUE (refresh_token_hash),
    CONSTRAINT admin_sessions_admin_user_id_fkey FOREIGN KEY (admin_user_id) REFERENCES admin_users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS admin_users (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    name TEXT NOT NULL,
    email TEXT NOT NULL,
    role TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    twofa_enabled INTEGER DEFAULT 0 NOT NULL CHECK (twofa_enabled IN (0,1)),
    twofa_secret_enc TEXT,
    force_twofa_setup INTEGER DEFAULT 1 NOT NULL CHECK (force_twofa_setup IN (0,1)),
    status TEXT DEFAULT 'active' NOT NULL,
    token_version INTEGER DEFAULT 1 NOT NULL,
    last_login_at TIMESTAMP,
    last_login_ip TEXT,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    updated_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    must_change_password INTEGER DEFAULT 0 NOT NULL CHECK (must_change_password IN (0,1)),
    password_updated_at TIMESTAMP,
    disabled_reason TEXT,
    CONSTRAINT admin_users_role_check CHECK ((((role) IN ('platform_super', 'ops', 'support')))),
    CONSTRAINT admin_users_status_check CHECK ((((status) IN ('active', 'disabled')))),
    CONSTRAINT admin_users_pkey PRIMARY KEY (id)
);

CREATE TABLE IF NOT EXISTS app_flags (
    key TEXT NOT NULL,
    value TEXT NOT NULL,
    updated_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT app_flags_pkey PRIMARY KEY (key)
);

CREATE TABLE IF NOT EXISTS app_meta (
    key TEXT NOT NULL,
    value TEXT NOT NULL,
    updated_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT app_meta_pkey PRIMARY KEY (key)
);

CREATE TABLE IF NOT EXISTS audit_logs (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    actor_type TEXT NOT NULL,
    actor_id TEXT,
    actor_label TEXT NOT NULL,
    module TEXT NOT NULL,
    target_type TEXT,
    target_id TEXT,
    target_label TEXT NOT NULL,
    action TEXT NOT NULL,
    risk_level TEXT NOT NULL,
    reason TEXT,
    metadata TEXT DEFAULT '{}' NOT NULL,
    ip_address TEXT,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT audit_logs_actor_type_check CHECK ((((actor_type) IN ('admin', 'member', 'system')))),
    CONSTRAINT audit_logs_module_check CHECK ((((module) IN ('account', 'family', 'invite', 'config', 'content')))),
    CONSTRAINT audit_logs_risk_level_check CHECK ((((risk_level) IN ('low', 'medium', 'high')))),
    CONSTRAINT audit_logs_pkey PRIMARY KEY (id)
);

CREATE TABLE IF NOT EXISTS babies (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    family_id TEXT NOT NULL,
    nickname TEXT NOT NULL,
    full_name TEXT,
    avatar_url TEXT,
    gender TEXT DEFAULT 'unknown' NOT NULL,
    birthday TEXT NOT NULL,
    expected_birthday TEXT,
    blood_type TEXT,
    allergies TEXT,
    birth_weight_kg REAL,
    birth_length_cm REAL,
    feeding_mode TEXT,
    note TEXT,
    privacy_consent_at TIMESTAMP NOT NULL,
    privacy_consent_member_id TEXT,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    updated_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    version INTEGER DEFAULT 1 NOT NULL,
    avatar_object_id TEXT,
    is_default INTEGER DEFAULT 0 NOT NULL CHECK (is_default IN (0,1)),
    is_archived INTEGER DEFAULT 0 NOT NULL CHECK (is_archived IN (0,1)),
    display_order INTEGER DEFAULT 0 NOT NULL,
    CONSTRAINT babies_feeding_mode_check CHECK ((((feeding_mode IS NULL) OR ((feeding_mode) IN ('mixed', 'breast', 'formula', 'solid_milk'))))),
    CONSTRAINT babies_gender_check CHECK ((((gender) IN ('boy', 'girl', 'unknown')))),
    CONSTRAINT babies_pkey PRIMARY KEY (id),
    CONSTRAINT uq_babies_family_id UNIQUE (family_id, id),
    CONSTRAINT babies_family_id_fkey FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
    CONSTRAINT fk_babies_avatar_object_family FOREIGN KEY (avatar_object_id) REFERENCES storage_objects(id) ON DELETE SET NULL,
    CONSTRAINT fk_babies_privacy_consent_member_family FOREIGN KEY (privacy_consent_member_id) REFERENCES members(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS baby_album_items (
    id TEXT NOT NULL,
    family_id TEXT NOT NULL,
    baby_id TEXT NOT NULL,
    uploader_id TEXT NOT NULL,
    updated_by_id TEXT,
    storage_object_id TEXT NOT NULL,
    media_type TEXT NOT NULL,
    taken_at TIMESTAMP NOT NULL,
    caption TEXT,
    tags TEXT DEFAULT '[]' NOT NULL,
    width INTEGER,
    height INTEGER,
    duration_sec INTEGER,
    is_favorite INTEGER DEFAULT 0 NOT NULL CHECK (is_favorite IN (0,1)),
    version INTEGER DEFAULT 1 NOT NULL,
    is_deleted INTEGER DEFAULT 0 NOT NULL CHECK (is_deleted IN (0,1)),
    deleted_at TIMESTAMP,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    updated_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    title TEXT,
    description TEXT,
    message TEXT,
    taken_offset_minutes INTEGER,
    taken_month TEXT,
    taken_latitude REAL,
    taken_longitude REAL,
    location_city TEXT,
    location_district TEXT,
    location_source TEXT DEFAULT 'none' NOT NULL,
    metadata_source TEXT DEFAULT 'none' NOT NULL,
    content_hash TEXT,
    CONSTRAINT baby_album_items_duration_sec_check CHECK ((((duration_sec IS NULL) OR (duration_sec >= 0)))),
    CONSTRAINT baby_album_items_height_check CHECK ((((height IS NULL) OR (height > 0)))),
    CONSTRAINT baby_album_items_location_source_check CHECK ((((location_source) IN ('exif_gps', 'offline_geo', 'manual', 'none')))),
    CONSTRAINT baby_album_items_media_type_check CHECK ((((media_type) IN ('image', 'video')))),
    CONSTRAINT baby_album_items_metadata_source_check CHECK ((((metadata_source) IN ('exif', 'file', 'manual', 'none')))),
    CONSTRAINT baby_album_items_tags_check CHECK (((json_array_length(tags) <= 5))),
    CONSTRAINT baby_album_items_taken_latitude_check CHECK ((((taken_latitude IS NULL) OR ((taken_latitude >= ('-90')) AND (taken_latitude <= (90)))))),
    CONSTRAINT baby_album_items_taken_longitude_check CHECK ((((taken_longitude IS NULL) OR ((taken_longitude >= ('-180')) AND (taken_longitude <= (180)))))),
    CONSTRAINT baby_album_items_taken_offset_minutes_check CHECK ((((taken_offset_minutes IS NULL) OR ((taken_offset_minutes >= '-720') AND (taken_offset_minutes <= 840))))),
    CONSTRAINT baby_album_items_width_check CHECK ((((width IS NULL) OR (width > 0)))),
    CONSTRAINT chk_baby_album_deleted_at CHECK (((is_deleted = (deleted_at IS NOT NULL)))),
    CONSTRAINT chk_baby_album_description CHECK ((((description IS NULL) OR ((length(trim((description))) >= 1) AND (length(trim((description))) <= 500))))),
    CONSTRAINT chk_baby_album_message CHECK ((((message IS NULL) OR ((length(trim((message))) >= 1) AND (length(trim((message))) <= 200))))),
    CONSTRAINT chk_baby_album_title CHECK ((((title IS NULL) OR ((length(trim((title))) >= 1) AND (length(trim((title))) <= 40))))),
    CONSTRAINT baby_album_items_pkey PRIMARY KEY (id),
    CONSTRAINT baby_album_items_family_id_fkey FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
    CONSTRAINT fk_baby_album_baby_family FOREIGN KEY (family_id, baby_id) REFERENCES babies(family_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_baby_album_object_family FOREIGN KEY (family_id, storage_object_id) REFERENCES storage_objects(family_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_baby_album_updated_by_family FOREIGN KEY (updated_by_id) REFERENCES members(id) ON DELETE SET NULL,
    CONSTRAINT fk_baby_album_uploader_family FOREIGN KEY (family_id, uploader_id) REFERENCES members(family_id, id) ON DELETE RESTRICT
);

CREATE TABLE IF NOT EXISTS backup_jobs (
    id TEXT NOT NULL,
    backup_type TEXT NOT NULL,
    database_backend TEXT NOT NULL,
    storage_backend TEXT NOT NULL,
    include_media INTEGER DEFAULT 1 NOT NULL CHECK (include_media IN (0,1)),
    archive_path TEXT NOT NULL,
    manifest_sha256 TEXT,
    size_bytes INTEGER DEFAULT 0 NOT NULL,
    duration_ms INTEGER DEFAULT 0 NOT NULL,
    status TEXT DEFAULT 'running' NOT NULL,
    error_message TEXT,
    created_by TEXT,
    started_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    completed_at TIMESTAMP,
    CONSTRAINT backup_jobs_backup_type_check CHECK ((((backup_type) IN ('full', 'manual')))),
    CONSTRAINT backup_jobs_database_backend_check CHECK ((((database_backend) IN ('sqlite', 'postgres')))),
    CONSTRAINT backup_jobs_duration_ms_check CHECK (((duration_ms >= 0))),
    CONSTRAINT backup_jobs_size_bytes_check CHECK (((size_bytes >= 0))),
    CONSTRAINT backup_jobs_status_check CHECK ((((status) IN ('running', 'success', 'failed')))),
    CONSTRAINT backup_jobs_storage_backend_check CHECK ((((storage_backend) IN ('local', 's3')))),
    CONSTRAINT backup_jobs_pkey PRIMARY KEY (id),
    CONSTRAINT backup_jobs_created_by_fkey FOREIGN KEY (created_by) REFERENCES admin_users(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS care_record_photos (
    record_id TEXT NOT NULL,
    storage_object_id TEXT NOT NULL,
    family_id TEXT NOT NULL,
    sort_order INTEGER DEFAULT 0 NOT NULL,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT care_record_photos_sort_order_check CHECK ((((sort_order >= 0) AND (sort_order <= 2)))),
    CONSTRAINT care_record_photos_pkey PRIMARY KEY (record_id, storage_object_id),
    CONSTRAINT fk_care_record_photos_object_family FOREIGN KEY (family_id, storage_object_id) REFERENCES storage_objects(family_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_care_record_photos_record_family FOREIGN KEY (family_id, record_id) REFERENCES care_records(family_id, id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS care_records (
    id TEXT NOT NULL,
    family_id TEXT NOT NULL,
    baby_id TEXT NOT NULL,
    creator_id TEXT NOT NULL,
    ended_by_id TEXT,
    updated_by_id TEXT,
    category TEXT NOT NULL,
    sub_type TEXT NOT NULL,
    start_time TIMESTAMP NOT NULL,
    end_time TIMESTAMP,
    status TEXT DEFAULT 'completed' NOT NULL,
    detail_payload TEXT DEFAULT '{}' NOT NULL,
    note TEXT,
    tags TEXT DEFAULT '[]' NOT NULL,
    is_backfill INTEGER DEFAULT 0 NOT NULL CHECK (is_backfill IN (0,1)),
    source TEXT DEFAULT 'manual' NOT NULL,
    is_deleted INTEGER DEFAULT 0 NOT NULL CHECK (is_deleted IN (0,1)),
    deleted_at TIMESTAMP,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    updated_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    version INTEGER DEFAULT 1 NOT NULL,
    detail_schema_version INTEGER DEFAULT 1 NOT NULL,
    CONSTRAINT care_records_category_check CHECK ((((category) IN ('feeding', 'diaper', 'sleep', 'status_note')))),
    CONSTRAINT care_records_detail_schema_version_check CHECK (((detail_schema_version >= 1))),
    CONSTRAINT care_records_source_check CHECK ((((source) IN ('manual', 'voice_v11')))),
    CONSTRAINT care_records_status_check CHECK ((((status) IN ('completed', 'in_progress')))),
    CONSTRAINT care_records_sub_type_check CHECK ((((sub_type) IN ('formula', 'breast_direct', 'bottle', 'food', 'dry', 'pee', 'poop', 'both', 'nap', 'night_sleep', 'temp', 'med', 'spit_up', 'mood', 'skin', 'illness', 'other')))),
    CONSTRAINT care_records_tags_check CHECK (((json_array_length(tags) <= 3))),
    CONSTRAINT chk_care_records_category_subtype CHECK ((((((category) = 'feeding') AND ((sub_type) IN ('formula', 'breast_direct', 'bottle', 'food'))) OR (((category) = 'diaper') AND ((sub_type) IN ('dry', 'pee', 'poop', 'both'))) OR (((category) = 'sleep') AND ((sub_type) IN ('nap', 'night_sleep'))) OR (((category) = 'status_note') AND ((sub_type) IN ('temp', 'med', 'spit_up', 'mood', 'skin', 'illness', 'other')))))),
    CONSTRAINT chk_care_records_deleted_at CHECK (((is_deleted = (deleted_at IS NOT NULL)))),
    CONSTRAINT chk_care_records_sleep_max_24h CHECK (((((category) <> 'sleep') OR (end_time IS NULL) OR ((julianday(end_time)-julianday(start_time))*24 <= 24)))),
    CONSTRAINT chk_care_records_sleep_state CHECK ((((((category) <> 'sleep') AND ((status) = 'completed') AND (end_time IS NULL)) OR (((category) = 'sleep') AND ((((status) = 'in_progress') AND (end_time IS NULL)) OR (((status) = 'completed') AND (end_time IS NOT NULL))))))),
    CONSTRAINT chk_care_records_time_order CHECK ((((end_time IS NULL) OR (end_time >= start_time)))),
    CONSTRAINT care_records_pkey PRIMARY KEY (id),
    CONSTRAINT uq_care_records_family_id UNIQUE (family_id, id),
    CONSTRAINT care_records_family_id_fkey FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
    CONSTRAINT fk_care_records_baby_family FOREIGN KEY (family_id, baby_id) REFERENCES babies(family_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_care_records_creator_family FOREIGN KEY (family_id, creator_id) REFERENCES members(family_id, id) ON DELETE RESTRICT,
    CONSTRAINT fk_care_records_ended_by_family FOREIGN KEY (ended_by_id) REFERENCES members(id) ON DELETE SET NULL,
    CONSTRAINT fk_care_records_updated_by_family FOREIGN KEY (updated_by_id) REFERENCES members(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS db_backups (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    backup_type TEXT NOT NULL,
    object_key TEXT NOT NULL,
    size_bytes INTEGER DEFAULT 0 NOT NULL,
    duration_ms INTEGER DEFAULT 0 NOT NULL,
    status TEXT NOT NULL,
    started_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    completed_at TIMESTAMP,
    CONSTRAINT db_backups_backup_type_check CHECK ((((backup_type) IN ('full', 'manual')))),
    CONSTRAINT db_backups_status_check CHECK ((((status) IN ('running', 'success', 'failed_retried', 'failed')))),
    CONSTRAINT db_backups_pkey PRIMARY KEY (id)
);

CREATE TABLE IF NOT EXISTS db_connection_configs (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    engine TEXT DEFAULT 'postgresql' NOT NULL,
    engine_version TEXT DEFAULT '16.2' NOT NULL,
    host TEXT NOT NULL,
    port INTEGER DEFAULT 5432 NOT NULL,
    db_name TEXT NOT NULL,
    db_user TEXT NOT NULL,
    pool_min INTEGER DEFAULT 20 NOT NULL,
    pool_max INTEGER DEFAULT 100 NOT NULL,
    secret_ref TEXT NOT NULL,
    pending_restart INTEGER DEFAULT 0 NOT NULL CHECK (pending_restart IN (0,1)),
    last_test_status TEXT,
    last_test_latency_ms INTEGER,
    last_tested_at TIMESTAMP,
    updated_by TEXT,
    updated_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    is_active INTEGER DEFAULT 1 NOT NULL CHECK (is_active IN (0,1)),
    ssl_mode TEXT DEFAULT 'disable' NOT NULL,
    password_enc TEXT,
    CONSTRAINT chk_db_connection_pool CHECK ((((pool_min >= 1) AND (pool_max >= pool_min) AND (pool_max <= 1000)))),
    CONSTRAINT db_connection_configs_engine_check CHECK ((((engine) = 'postgresql'))),
    CONSTRAINT db_connection_configs_port_check CHECK ((((port >= 1) AND (port <= 65535)))),
    CONSTRAINT db_connection_configs_ssl_mode_check CHECK ((((ssl_mode) IN ('disable', 'require', 'verify-ca', 'verify-full')))),
    CONSTRAINT db_connection_configs_pkey PRIMARY KEY (id),
    CONSTRAINT db_connection_configs_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES admin_users(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS diary_entry_photos (
    entry_id TEXT NOT NULL,
    storage_object_id TEXT NOT NULL,
    family_id TEXT NOT NULL,
    sort_order INTEGER DEFAULT 0 NOT NULL,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT diary_entry_photos_sort_order_check CHECK ((((sort_order >= 0) AND (sort_order <= 3)))),
    CONSTRAINT diary_entry_photos_pkey PRIMARY KEY (entry_id, storage_object_id),
    CONSTRAINT fk_diary_entry_photos_entry_family FOREIGN KEY (family_id, entry_id) REFERENCES growth_diary_entries(family_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_diary_entry_photos_object_family FOREIGN KEY (family_id, storage_object_id) REFERENCES storage_objects(family_id, id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS ephemeral_kv (
    key TEXT NOT NULL,
    value TEXT NOT NULL,
    expires_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT ephemeral_kv_pkey PRIMARY KEY (key)
);

CREATE TABLE IF NOT EXISTS families (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    family_code TEXT NOT NULL,
    name TEXT NOT NULL,
    super_admin_email TEXT NOT NULL,
    status TEXT DEFAULT 'active' NOT NULL,
    allow_mutual_edit INTEGER DEFAULT 0 NOT NULL CHECK (allow_mutual_edit IN (0,1)),
    city TEXT,
    registered_via_invite_id TEXT,
    disabled_at TIMESTAMP,
    last_active_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    updated_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT chk_families_disabled_at CHECK (((((status) = 'disabled') = (disabled_at IS NOT NULL)))),
    CONSTRAINT families_family_code_check CHECK (((((family_code) REGEXP '^[a-z0-9_]{6,20}$') AND ((family_code) REGEXP '[a-z0-9]')))),
    CONSTRAINT families_status_check CHECK ((((status) IN ('active', 'attention', 'disabled')))),
    CONSTRAINT families_pkey PRIMARY KEY (id),
    CONSTRAINT families_family_code_key UNIQUE (family_code),
    CONSTRAINT families_registered_via_invite_id_fkey FOREIGN KEY (registered_via_invite_id) REFERENCES registration_invites(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS family_custom_tags (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    family_id TEXT NOT NULL,
    name TEXT NOT NULL,
    created_by_id TEXT,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT chk_family_custom_tags_not_preset CHECK (((trim((name)) NOT IN ('随手记', '吐奶', '体温', '吃药', '情绪', '皮肤', '其他')))),
    CONSTRAINT family_custom_tags_name_check CHECK ((((length(trim((name))) >= 1) AND (length(trim((name))) <= 8)))),
    CONSTRAINT family_custom_tags_pkey PRIMARY KEY (id),
    CONSTRAINT family_custom_tags_family_id_name_key UNIQUE (family_id, name),
    CONSTRAINT family_custom_tags_family_id_fkey FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
    CONSTRAINT fk_family_custom_tags_created_by_family FOREIGN KEY (created_by_id) REFERENCES members(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS feedback_replies (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    ticket_id TEXT NOT NULL,
    admin_user_id TEXT,
    author_label TEXT NOT NULL,
    content TEXT NOT NULL,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT feedback_replies_pkey PRIMARY KEY (id),
    CONSTRAINT feedback_replies_admin_user_id_fkey FOREIGN KEY (admin_user_id) REFERENCES admin_users(id) ON DELETE SET NULL,
    CONSTRAINT feedback_replies_ticket_id_fkey FOREIGN KEY (ticket_id) REFERENCES feedback_tickets(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS feedback_screenshots (
    ticket_id TEXT NOT NULL,
    storage_object_id TEXT NOT NULL,
    family_id TEXT NOT NULL,
    sort_order INTEGER DEFAULT 0 NOT NULL,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT feedback_screenshots_sort_order_check CHECK ((((sort_order >= 0) AND (sort_order <= 3)))),
    CONSTRAINT feedback_screenshots_pkey PRIMARY KEY (ticket_id, storage_object_id),
    CONSTRAINT fk_feedback_screenshots_object_family FOREIGN KEY (family_id, storage_object_id) REFERENCES storage_objects(family_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_feedback_screenshots_ticket_family FOREIGN KEY (family_id, ticket_id) REFERENCES feedback_tickets(family_id, id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS feedback_tickets (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    ticket_no TEXT NOT NULL,
    family_id TEXT NOT NULL,
    member_id TEXT,
    contact_name TEXT,
    category TEXT NOT NULL,
    content TEXT NOT NULL,
    status TEXT DEFAULT 'pending' NOT NULL,
    internal_note TEXT,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    updated_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT feedback_tickets_category_check CHECK ((((category) IN ('record_bug', 'feature_request', 'usage_question', 'vaccine_reminder', 'data_export', 'account_issue', 'other')))),
    CONSTRAINT feedback_tickets_status_check CHECK ((((status) IN ('pending', 'in_progress', 'resolved')))),
    CONSTRAINT feedback_tickets_pkey PRIMARY KEY (id),
    CONSTRAINT feedback_tickets_ticket_no_key UNIQUE (ticket_no),
    CONSTRAINT uq_feedback_tickets_family_id UNIQUE (family_id, id),
    CONSTRAINT feedback_tickets_family_id_fkey FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
    CONSTRAINT fk_feedback_tickets_member_family FOREIGN KEY (member_id) REFERENCES members(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS growth_diary_entries (
    id TEXT NOT NULL,
    family_id TEXT NOT NULL,
    baby_id TEXT NOT NULL,
    creator_id TEXT NOT NULL,
    updated_by_id TEXT,
    entry_type TEXT NOT NULL,
    catalog_code TEXT,
    entry_date TEXT NOT NULL,
    title TEXT NOT NULL,
    content TEXT,
    version INTEGER DEFAULT 1 NOT NULL,
    is_deleted INTEGER DEFAULT 0 NOT NULL CHECK (is_deleted IN (0,1)),
    deleted_at TIMESTAMP,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    updated_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    album_refs TEXT DEFAULT '[]' NOT NULL,
    CONSTRAINT chk_growth_diary_album_refs CHECK (((json_array_length(album_refs) <= 3))),
    CONSTRAINT chk_growth_diary_deleted_at CHECK (((is_deleted = (deleted_at IS NOT NULL)))),
    CONSTRAINT chk_growth_diary_wish_no_catalog CHECK (((((entry_type) <> 'wish') OR (catalog_code IS NULL)))),
    CONSTRAINT growth_diary_entries_entry_type_check CHECK ((((entry_type) IN ('milestone', 'wish')))),
    CONSTRAINT growth_diary_entries_pkey PRIMARY KEY (id),
    CONSTRAINT growth_diary_entries_family_id_id_key UNIQUE (family_id, id),
    CONSTRAINT fk_growth_diary_baby_family FOREIGN KEY (family_id, baby_id) REFERENCES babies(family_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_growth_diary_creator_family FOREIGN KEY (family_id, creator_id) REFERENCES members(family_id, id) ON DELETE RESTRICT,
    CONSTRAINT fk_growth_diary_updated_by_family FOREIGN KEY (updated_by_id) REFERENCES members(id) ON DELETE SET NULL,
    CONSTRAINT growth_diary_entries_catalog_code_fkey FOREIGN KEY (catalog_code) REFERENCES milestone_catalog(code) ON DELETE SET NULL,
    CONSTRAINT growth_diary_entries_family_id_fkey FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS growth_measurements (
    id TEXT NOT NULL,
    family_id TEXT NOT NULL,
    baby_id TEXT NOT NULL,
    creator_id TEXT NOT NULL,
    updated_by_id TEXT,
    measured_at TIMESTAMP NOT NULL,
    weight_kg REAL,
    height_cm REAL,
    head_cm REAL,
    note TEXT,
    version INTEGER DEFAULT 1 NOT NULL,
    is_deleted INTEGER DEFAULT 0 NOT NULL CHECK (is_deleted IN (0,1)),
    deleted_at TIMESTAMP,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    updated_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT chk_growth_measurements_deleted_at CHECK (((is_deleted = (deleted_at IS NOT NULL)))),
    CONSTRAINT chk_growth_measurements_non_empty CHECK ((((weight_kg IS NOT NULL) OR (height_cm IS NOT NULL) OR (head_cm IS NOT NULL)))),
    CONSTRAINT growth_measurements_head_cm_check CHECK ((((head_cm IS NULL) OR ((head_cm >= 20.0) AND (head_cm <= 65.0))))),
    CONSTRAINT growth_measurements_height_cm_check CHECK ((((height_cm IS NULL) OR ((height_cm >= 25.0) AND (height_cm <= 150.0))))),
    CONSTRAINT growth_measurements_weight_kg_check CHECK ((((weight_kg IS NULL) OR ((weight_kg >= 0.300) AND (weight_kg <= 50.000))))),
    CONSTRAINT growth_measurements_pkey PRIMARY KEY (id),
    CONSTRAINT fk_growth_measurements_baby_family FOREIGN KEY (family_id, baby_id) REFERENCES babies(family_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_growth_measurements_creator_family FOREIGN KEY (family_id, creator_id) REFERENCES members(family_id, id) ON DELETE RESTRICT,
    CONSTRAINT fk_growth_measurements_updated_by_family FOREIGN KEY (updated_by_id) REFERENCES members(id) ON DELETE SET NULL,
    CONSTRAINT growth_measurements_family_id_fkey FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS health_document_files (
    document_id TEXT NOT NULL,
    storage_object_id TEXT NOT NULL,
    family_id TEXT NOT NULL,
    sort_order INTEGER DEFAULT 0 NOT NULL,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT health_document_files_sort_order_check CHECK ((((sort_order >= 0) AND (sort_order <= 11)))),
    CONSTRAINT health_document_files_pkey PRIMARY KEY (document_id, storage_object_id),
    CONSTRAINT fk_health_document_files_doc_family FOREIGN KEY (family_id, document_id) REFERENCES health_documents(family_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_health_document_files_object_family FOREIGN KEY (family_id, storage_object_id) REFERENCES storage_objects(family_id, id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS health_documents (
    id TEXT NOT NULL,
    family_id TEXT NOT NULL,
    baby_id TEXT NOT NULL,
    creator_id TEXT NOT NULL,
    updated_by_id TEXT,
    doc_type TEXT NOT NULL,
    title TEXT NOT NULL,
    organization TEXT,
    document_date TEXT NOT NULL,
    note TEXT,
    version INTEGER DEFAULT 1 NOT NULL,
    is_deleted INTEGER DEFAULT 0 NOT NULL CHECK (is_deleted IN (0,1)),
    deleted_at TIMESTAMP,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    updated_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT chk_health_documents_deleted_at CHECK (((is_deleted = (deleted_at IS NOT NULL)))),
    CONSTRAINT health_documents_doc_type_check CHECK ((((doc_type) IN ('vaccine_book', 'lab_report', 'visit_record', 'other')))),
    CONSTRAINT health_documents_title_check CHECK ((((length(trim((title))) >= 1) AND (length(trim((title))) <= 80)))),
    CONSTRAINT health_documents_pkey PRIMARY KEY (id),
    CONSTRAINT uq_health_documents_family_id UNIQUE (family_id, id),
    CONSTRAINT fk_health_documents_baby_family FOREIGN KEY (family_id, baby_id) REFERENCES babies(family_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_health_documents_creator_family FOREIGN KEY (family_id, creator_id) REFERENCES members(family_id, id) ON DELETE RESTRICT,
    CONSTRAINT fk_health_documents_updated_by_family FOREIGN KEY (updated_by_id) REFERENCES members(id) ON DELETE SET NULL,
    CONSTRAINT health_documents_family_id_fkey FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS invite_tokens (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    token_hash TEXT NOT NULL,
    token_preview TEXT NOT NULL,
    family_id TEXT NOT NULL,
    member_id TEXT NOT NULL,
    created_by_id TEXT,
    expires_at TIMESTAMP NOT NULL,
    used_at TIMESTAMP,
    is_revoked INTEGER DEFAULT 0 NOT NULL CHECK (is_revoked IN (0,1)),
    revoked_at TIMESTAMP,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT chk_invite_tokens_revoked CHECK (((is_revoked = (revoked_at IS NOT NULL)))),
    CONSTRAINT invite_tokens_pkey PRIMARY KEY (id),
    CONSTRAINT invite_tokens_token_hash_key UNIQUE (token_hash),
    CONSTRAINT fk_invite_tokens_created_by_family FOREIGN KEY (created_by_id) REFERENCES members(id) ON DELETE SET NULL,
    CONSTRAINT fk_invite_tokens_member_family FOREIGN KEY (family_id, member_id) REFERENCES members(family_id, id) ON DELETE CASCADE,
    CONSTRAINT invite_tokens_family_id_fkey FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS member_oauth_bindings (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    family_id TEXT NOT NULL,
    member_id TEXT NOT NULL,
    provider TEXT NOT NULL,
    app_id TEXT DEFAULT '' NOT NULL,
    open_id TEXT NOT NULL,
    union_id TEXT,
    nickname TEXT,
    avatar_url TEXT,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    updated_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT member_oauth_bindings_provider_check CHECK ((((provider) IN ('wechat_miniapp', 'wechat_open')))),
    CONSTRAINT member_oauth_bindings_pkey PRIMARY KEY (id),
    CONSTRAINT member_oauth_bindings_family_id_member_id_provider_key UNIQUE (family_id, member_id, provider),
    CONSTRAINT member_oauth_bindings_provider_open_id_key UNIQUE (provider, open_id),
    CONSTRAINT fk_member_oauth_member_family FOREIGN KEY (family_id, member_id) REFERENCES members(family_id, id) ON DELETE CASCADE,
    CONSTRAINT member_oauth_bindings_family_id_fkey FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS member_sessions (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    member_id TEXT NOT NULL,
    family_id TEXT NOT NULL,
    refresh_token_hash TEXT NOT NULL,
    device_name TEXT,
    platform TEXT DEFAULT 'ios' NOT NULL,
    ip_address TEXT,
    last_seen_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    expires_at TIMESTAMP NOT NULL,
    revoked_at TIMESTAMP,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT member_sessions_platform_check CHECK ((((platform) IN ('ios', 'android', 'web', 'wechat_miniapp')))),
    CONSTRAINT member_sessions_pkey PRIMARY KEY (id),
    CONSTRAINT member_sessions_refresh_token_hash_key UNIQUE (refresh_token_hash),
    CONSTRAINT fk_member_sessions_member_family FOREIGN KEY (family_id, member_id) REFERENCES members(family_id, id) ON DELETE CASCADE,
    CONSTRAINT member_sessions_family_id_fkey FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS members (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    family_id TEXT NOT NULL,
    username TEXT NOT NULL,
    role TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    must_change_password INTEGER DEFAULT 0 NOT NULL CHECK (must_change_password IN (0,1)),
    is_active INTEGER DEFAULT 1 NOT NULL CHECK (is_active IN (0,1)),
    tone TEXT DEFAULT 'coral' NOT NULL,
    token_version INTEGER DEFAULT 1 NOT NULL,
    last_active_at TIMESTAMP,
    disabled_at TIMESTAMP,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    updated_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    version INTEGER DEFAULT 1 NOT NULL,
    CONSTRAINT chk_members_active_disabled CHECK (((is_active = (disabled_at IS NULL)))),
    CONSTRAINT members_role_check CHECK ((((role) IN ('super_admin', 'admin', 'editor', 'viewer')))),
    CONSTRAINT members_tone_check CHECK ((((tone) IN ('coral', 'blue', 'sage', 'amber', 'muted')))),
    CONSTRAINT members_username_check CHECK ((((length(trim((username))) >= 2) AND (length(trim((username))) <= 12)))),
    CONSTRAINT members_pkey PRIMARY KEY (id),
    CONSTRAINT members_family_id_username_key UNIQUE (family_id, username),
    CONSTRAINT uq_members_family_id UNIQUE (family_id, id),
    CONSTRAINT members_family_id_fkey FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS messaging_logs (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    channel TEXT NOT NULL,
    recipient_masked TEXT NOT NULL,
    template_code TEXT NOT NULL,
    status TEXT NOT NULL,
    latency_ms INTEGER,
    error_summary TEXT,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT messaging_logs_channel_check CHECK ((((channel) IN ('email', 'sms')))),
    CONSTRAINT messaging_logs_status_check CHECK ((((status) IN ('queued', 'delivered', 'bounced_retried', 'failed')))),
    CONSTRAINT messaging_logs_template_code_check CHECK ((((template_code) IN ('password_reset', 'registration_invite', 'member_invite', 'verification_code', 'test_message')))),
    CONSTRAINT messaging_logs_pkey PRIMARY KEY (id)
);

CREATE TABLE IF NOT EXISTS milestone_catalog (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    code TEXT NOT NULL,
    title TEXT NOT NULL,
    stage_label TEXT NOT NULL,
    min_month INTEGER NOT NULL,
    max_month INTEGER NOT NULL,
    description TEXT,
    sort_order INTEGER DEFAULT 100 NOT NULL,
    is_enabled INTEGER DEFAULT 1 NOT NULL CHECK (is_enabled IN (0,1)),
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    updated_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT milestone_catalog_check CHECK ((((max_month >= min_month) AND (max_month <= 72)))),
    CONSTRAINT milestone_catalog_code_check CHECK ((((code) REGEXP '^[a-z0-9_]{2,40}$'))),
    CONSTRAINT milestone_catalog_min_month_check CHECK ((((min_month >= 0) AND (min_month <= 72)))),
    CONSTRAINT milestone_catalog_pkey PRIMARY KEY (id),
    CONSTRAINT milestone_catalog_code_key UNIQUE (code)
);

CREATE TABLE IF NOT EXISTS ops_requests (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    request_type TEXT NOT NULL,
    target_id TEXT,
    reason TEXT NOT NULL,
    status TEXT DEFAULT 'pending' NOT NULL,
    requested_by TEXT NOT NULL,
    approved_by TEXT,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    updated_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    approved_at TIMESTAMP,
    completed_at TIMESTAMP,
    CONSTRAINT chk_ops_requests_no_self_approval CHECK ((((approved_by IS NULL) OR (approved_by <> requested_by)))),
    CONSTRAINT chk_ops_requests_timeline CHECK ((((((status) = 'pending') AND (approved_by IS NULL) AND (approved_at IS NULL) AND (completed_at IS NULL)) OR (((status) IN ('approved', 'rejected')) AND (approved_at IS NOT NULL) AND (completed_at IS NULL)) OR (((status) = 'completed') AND (completed_at IS NOT NULL))))),
    CONSTRAINT ops_requests_request_type_check CHECK ((((request_type) IN ('service_restart', 'backup_download', 'family_export', 'manual_backup')))),
    CONSTRAINT ops_requests_status_check CHECK ((((status) IN ('pending', 'approved', 'rejected', 'completed')))),
    CONSTRAINT ops_requests_pkey PRIMARY KEY (id),
    CONSTRAINT ops_requests_approved_by_fkey FOREIGN KEY (approved_by) REFERENCES admin_users(id) ON DELETE SET NULL,
    CONSTRAINT ops_requests_requested_by_fkey FOREIGN KEY (requested_by) REFERENCES admin_users(id) ON DELETE RESTRICT
);

CREATE TABLE IF NOT EXISTS password_reset_links (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    reset_no TEXT NOT NULL,
    family_id TEXT NOT NULL,
    member_id TEXT NOT NULL,
    temp_password_hash TEXT NOT NULL,
    token_hash TEXT NOT NULL,
    view_count INTEGER DEFAULT 0 NOT NULL,
    expires_at TIMESTAMP NOT NULL,
    reason TEXT NOT NULL,
    reason_detail TEXT,
    status TEXT DEFAULT 'pending' NOT NULL,
    used_at TIMESTAMP,
    created_by TEXT NOT NULL,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT chk_password_reset_links_used_at CHECK (((((status) = 'used') = (used_at IS NOT NULL)))),
    CONSTRAINT password_reset_links_reason_check CHECK ((((reason) IN ('forgot_password', 'phone_or_email_changed', 'suspected_compromise', 'other')))),
    CONSTRAINT password_reset_links_status_check CHECK ((((status) IN ('pending', 'used', 'expired', 'revoked')))),
    CONSTRAINT password_reset_links_view_count_check CHECK ((((view_count >= 0) AND (view_count <= 3)))),
    CONSTRAINT password_reset_links_pkey PRIMARY KEY (id),
    CONSTRAINT password_reset_links_reset_no_key UNIQUE (reset_no),
    CONSTRAINT password_reset_links_token_hash_key UNIQUE (token_hash),
    CONSTRAINT fk_password_reset_links_member_family FOREIGN KEY (family_id, member_id) REFERENCES members(family_id, id) ON DELETE CASCADE,
    CONSTRAINT password_reset_links_created_by_fkey FOREIGN KEY (created_by) REFERENCES admin_users(id) ON DELETE RESTRICT,
    CONSTRAINT password_reset_links_family_id_fkey FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS platform_settings (
    key TEXT NOT NULL,
    value TEXT NOT NULL,
    description TEXT,
    updated_by TEXT,
    updated_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT platform_settings_pkey PRIMARY KEY (key),
    CONSTRAINT platform_settings_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES admin_users(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS registration_invite_redemptions (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    invite_id TEXT NOT NULL,
    family_id TEXT NOT NULL,
    redeemed_ip TEXT,
    redeemed_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT registration_invite_redemptions_pkey PRIMARY KEY (id),
    CONSTRAINT registration_invite_redemptions_invite_id_family_id_key UNIQUE (invite_id, family_id),
    CONSTRAINT registration_invite_redemptions_family_id_fkey FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
    CONSTRAINT registration_invite_redemptions_invite_id_fkey FOREIGN KEY (invite_id) REFERENCES registration_invites(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS registration_invites (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    invite_no TEXT NOT NULL,
    code TEXT NOT NULL,
    note TEXT NOT NULL,
    max_uses INTEGER DEFAULT 1 NOT NULL,
    used_count INTEGER DEFAULT 0 NOT NULL,
    expires_at TIMESTAMP NOT NULL,
    state TEXT DEFAULT 'active' NOT NULL,
    created_by TEXT NOT NULL,
    revoked_by TEXT,
    revoked_at TIMESTAMP,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    updated_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT registration_invites_check CHECK ((((used_count >= 0) AND (used_count <= max_uses)))),
    CONSTRAINT registration_invites_max_uses_check CHECK ((((max_uses >= 1) AND (max_uses <= 10000)))),
    CONSTRAINT registration_invites_state_check CHECK ((((state) IN ('active', 'revoked')))),
    CONSTRAINT registration_invites_pkey PRIMARY KEY (id),
    CONSTRAINT registration_invites_code_key UNIQUE (code),
    CONSTRAINT registration_invites_invite_no_key UNIQUE (invite_no),
    CONSTRAINT registration_invites_created_by_fkey FOREIGN KEY (created_by) REFERENCES admin_users(id) ON DELETE RESTRICT,
    CONSTRAINT registration_invites_revoked_by_fkey FOREIGN KEY (revoked_by) REFERENCES admin_users(id) ON DELETE SET NULL
);

-- SQLite replacement for PostgreSQL sequences (runtime identifiers).
CREATE TABLE IF NOT EXISTS sequences (
    name TEXT PRIMARY KEY,
    current_value INTEGER NOT NULL DEFAULT 0
);
INSERT OR IGNORE INTO sequences (name, current_value) VALUES
    ('family_code_seq', 0),
    ('feedback_ticket_no_seq', 0),
    ('reg_invite_no_seq', 0),
    ('pwd_reset_no_seq', 0);

CREATE TABLE IF NOT EXISTS schema_migrations (
    version INTEGER NOT NULL,
    name TEXT NOT NULL,
    checksum TEXT NOT NULL,
    applied_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT schema_migrations_pkey PRIMARY KEY (version)
);

CREATE TABLE IF NOT EXISTS storage_configs (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    vendor TEXT DEFAULT 's3_minio' NOT NULL,
    bucket TEXT NOT NULL,
    endpoint TEXT NOT NULL,
    region TEXT NOT NULL,
    cdn_domain TEXT,
    signed_url_ttl_minutes INTEGER DEFAULT 15 NOT NULL,
    max_file_mb INTEGER DEFAULT 5 NOT NULL,
    allowed_types TEXT DEFAULT 'JPG / PNG / WebP' NOT NULL,
    secret_ref TEXT NOT NULL,
    is_active INTEGER DEFAULT 1 NOT NULL CHECK (is_active IN (0,1)),
    last_test_status TEXT,
    last_tested_at TIMESTAMP,
    updated_by TEXT,
    updated_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    public_endpoint TEXT,
    use_path_style INTEGER DEFAULT 1 NOT NULL CHECK (use_path_style IN (0,1)),
    access_key TEXT,
    secret_key_enc TEXT,
    CONSTRAINT storage_configs_vendor_check CHECK ((((vendor) IN ('s3_minio', 'aliyun_oss', 'tencent_cos')))),
    CONSTRAINT storage_configs_pkey PRIMARY KEY (id),
    CONSTRAINT storage_configs_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES admin_users(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS storage_objects (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    family_id TEXT,
    object_key TEXT NOT NULL,
    bucket TEXT NOT NULL,
    purpose TEXT NOT NULL,
    content_type TEXT NOT NULL,
    size_bytes INTEGER NOT NULL,
    ref_entity_type TEXT,
    ref_entity_id TEXT,
    status TEXT DEFAULT 'active' NOT NULL,
    uploaded_by_member_id TEXT,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    deleted_at TIMESTAMP,
    storage_backend TEXT DEFAULT 's3' NOT NULL,
    content_hash TEXT,
    CONSTRAINT chk_storage_objects_deleted_at CHECK (((((status) = 'deleted') = (deleted_at IS NOT NULL)))),
    CONSTRAINT chk_storage_objects_family_for_member CHECK ((((uploaded_by_member_id IS NULL) OR (family_id IS NOT NULL)))),
    CONSTRAINT chk_storage_objects_scope CHECK ((((family_id IS NOT NULL) OR ((purpose) = 'db_backup')))),
    CONSTRAINT storage_objects_purpose_check CHECK ((((purpose) IN ('baby_avatar', 'medical_export', 'feedback_screenshot', 'db_backup', 'diaper_photo', 'diary_photo', 'baby_album', 'health_photo', 'health_document')))),
    CONSTRAINT storage_objects_size_bytes_check CHECK (((size_bytes >= 0))),
    CONSTRAINT storage_objects_status_check CHECK ((((status) IN ('active', 'orphan', 'deleted')))),
    CONSTRAINT storage_objects_storage_backend_check CHECK ((((storage_backend) IN ('local', 's3')))),
    CONSTRAINT storage_objects_pkey PRIMARY KEY (id),
    CONSTRAINT uq_storage_objects_backend_bucket_key UNIQUE (storage_backend, bucket, object_key),
    CONSTRAINT uq_storage_objects_family_id UNIQUE (family_id, id),
    CONSTRAINT fk_storage_objects_family FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
    CONSTRAINT fk_storage_objects_uploaded_by_family FOREIGN KEY (uploaded_by_member_id) REFERENCES members(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS upload_sessions (
    id TEXT NOT NULL,
    family_id TEXT NOT NULL,
    baby_id TEXT,
    member_id TEXT NOT NULL,
    purpose TEXT NOT NULL,
    filename TEXT NOT NULL,
    content_type TEXT NOT NULL,
    size_bytes INTEGER NOT NULL,
    sha256 TEXT,
    upload_token_hash TEXT NOT NULL,
    offset_bytes INTEGER DEFAULT 0 NOT NULL,
    status TEXT DEFAULT 'created' NOT NULL,
    staging_path TEXT NOT NULL,
    storage_backend TEXT,
    storage_key TEXT,
    storage_object_id TEXT,
    expires_at TIMESTAMP NOT NULL,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    updated_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT chk_upload_sessions_baby_purpose CHECK ((((((purpose) = 'feedback_screenshot') AND (baby_id IS NULL)) OR (((purpose) <> 'feedback_screenshot') AND (baby_id IS NOT NULL))))),
    CONSTRAINT chk_upload_sessions_completed_object CHECK (((((status) <> 'completed') OR (storage_object_id IS NOT NULL)))),
    CONSTRAINT upload_sessions_offset_bytes_check CHECK (((offset_bytes >= 0))),
    CONSTRAINT upload_sessions_purpose_check CHECK ((((purpose) IN ('baby_avatar', 'diaper_photo', 'health_photo', 'diary_photo', 'baby_album', 'health_document', 'feedback_screenshot')))),
    CONSTRAINT upload_sessions_size_bytes_check CHECK (((size_bytes > 0))),
    CONSTRAINT upload_sessions_status_check CHECK ((((status) IN ('created', 'uploading', 'completed', 'expired', 'cancelled')))),
    CONSTRAINT upload_sessions_storage_backend_check CHECK ((((storage_backend) IN ('local', 's3')))),
    CONSTRAINT upload_sessions_pkey PRIMARY KEY (id),
    CONSTRAINT upload_sessions_upload_token_hash_key UNIQUE (upload_token_hash),
    CONSTRAINT fk_upload_sessions_baby_family FOREIGN KEY (family_id, baby_id) REFERENCES babies(family_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_upload_sessions_member_family FOREIGN KEY (family_id, member_id) REFERENCES members(family_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_upload_sessions_object FOREIGN KEY (storage_object_id) REFERENCES storage_objects(id) ON DELETE SET NULL,
    CONSTRAINT upload_sessions_family_id_fkey FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS vaccine_catalog (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    code TEXT NOT NULL,
    name TEXT NOT NULL,
    is_free INTEGER DEFAULT 1 NOT NULL CHECK (is_free IN (0,1)),
    total_doses INTEGER NOT NULL,
    recommended_age_desc TEXT NOT NULL,
    dose_schedule_months TEXT DEFAULT '[]' NOT NULL,
    applicable_population TEXT DEFAULT '全部儿童' NOT NULL,
    is_enabled INTEGER DEFAULT 1 NOT NULL CHECK (is_enabled IN (0,1)),
    note TEXT,
    special_reminder TEXT,
    sort_order INTEGER DEFAULT 100 NOT NULL,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    updated_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT chk_vaccine_catalog_code_format CHECK ((((code) REGEXP '^[a-z0-9_]{2,40}$'))),
    CONSTRAINT vaccine_catalog_total_doses_check CHECK ((((total_doses >= 1) AND (total_doses <= 12)))),
    CONSTRAINT vaccine_catalog_pkey PRIMARY KEY (id),
    CONSTRAINT vaccine_catalog_code_key UNIQUE (code)
);

CREATE TABLE IF NOT EXISTS vaccine_records (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    family_id TEXT NOT NULL,
    baby_id TEXT NOT NULL,
    catalog_id TEXT,
    vaccine_name TEXT NOT NULL,
    is_free INTEGER DEFAULT 1 NOT NULL CHECK (is_free IN (0,1)),
    dose_number INTEGER NOT NULL,
    total_doses INTEGER NOT NULL,
    is_custom INTEGER DEFAULT 0 NOT NULL CHECK (is_custom IN (0,1)),
    status TEXT DEFAULT 'pending' NOT NULL,
    scheduled_date TEXT NOT NULL,
    actual_date TEXT,
    clinic_name TEXT,
    batch_number TEXT,
    reaction_note TEXT,
    detail_payload TEXT DEFAULT '{}' NOT NULL,
    updated_by_id TEXT,
    is_deleted INTEGER DEFAULT 0 NOT NULL CHECK (is_deleted IN (0,1)),
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    updated_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    client_ref TEXT,
    CONSTRAINT vaccine_records_check CHECK ((((total_doses >= dose_number) AND (total_doses <= 12)))),
    CONSTRAINT vaccine_records_dose_number_check CHECK (((dose_number >= 1))),
    CONSTRAINT vaccine_records_status_check CHECK ((((status) IN ('pending', 'scheduled', 'completed', 'skipped')))),
    CONSTRAINT vaccine_records_pkey PRIMARY KEY (id),
    CONSTRAINT fk_vaccine_records_baby_family FOREIGN KEY (family_id, baby_id) REFERENCES babies(family_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_vaccine_records_updated_by_family FOREIGN KEY (updated_by_id) REFERENCES members(id) ON DELETE SET NULL,
    CONSTRAINT vaccine_records_catalog_id_fkey FOREIGN KEY (catalog_id) REFERENCES vaccine_catalog(id) ON DELETE SET NULL,
    CONSTRAINT vaccine_records_family_id_fkey FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS voice_parse_logs (
    id TEXT DEFAULT (gen_random_uuid()) NOT NULL,
    family_id TEXT NOT NULL,
    baby_id TEXT NOT NULL,
    member_id TEXT,
    input_type TEXT NOT NULL,
    provider TEXT NOT NULL,
    status TEXT NOT NULL,
    parsed_count INTEGER DEFAULT 0 NOT NULL,
    latency_ms INTEGER DEFAULT 0 NOT NULL,
    error_summary TEXT,
    created_at TIMESTAMP DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')) NOT NULL,
    CONSTRAINT voice_parse_logs_input_type_check CHECK ((((input_type) IN ('audio', 'text')))),
    CONSTRAINT voice_parse_logs_status_check CHECK ((((status) IN ('saved', 'needs_confirmation', 'failed')))),
    CONSTRAINT voice_parse_logs_pkey PRIMARY KEY (id),
    CONSTRAINT fk_voice_parse_logs_baby_family FOREIGN KEY (family_id, baby_id) REFERENCES babies(family_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_voice_parse_logs_member_family FOREIGN KEY (member_id) REFERENCES members(id) ON DELETE SET NULL,
    CONSTRAINT voice_parse_logs_family_id_fkey FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE
);

-- Indexes ---------------------------------------------------------------
CREATE INDEX IF NOT EXISTS idx_admin_sessions_active ON admin_sessions (admin_user_id) WHERE (revoked_at IS NULL);
CREATE INDEX IF NOT EXISTS idx_audit_logs_created ON audit_logs (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_logs_filter ON audit_logs (module, risk_level, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_babies_family ON babies (family_id);
CREATE INDEX IF NOT EXISTS idx_babies_family_order ON babies (family_id, is_archived, is_default DESC, display_order, created_at);
CREATE INDEX IF NOT EXISTS idx_baby_album_content_hash ON baby_album_items (family_id, baby_id, content_hash) WHERE ((content_hash IS NOT NULL) AND (is_deleted = 0));
CREATE INDEX IF NOT EXISTS idx_baby_album_month ON baby_album_items (family_id, baby_id, taken_month, taken_at DESC, id DESC) WHERE (is_deleted = 0);
CREATE INDEX IF NOT EXISTS idx_baby_album_sync ON baby_album_items (family_id, baby_id, updated_at, id);
CREATE INDEX IF NOT EXISTS idx_baby_album_timeline ON baby_album_items (baby_id, taken_at DESC, created_at DESC) WHERE (is_deleted = 0);
CREATE INDEX IF NOT EXISTS idx_backup_jobs_started ON backup_jobs (started_at DESC);
CREATE INDEX IF NOT EXISTS idx_care_records_dedup ON care_records (baby_id, category, start_time DESC) WHERE (is_deleted = 0);
CREATE INDEX IF NOT EXISTS idx_care_records_family_dedup ON care_records (family_id, category, start_time DESC) WHERE (is_deleted = 0);
CREATE INDEX IF NOT EXISTS idx_care_records_sleep_end ON care_records (baby_id, end_time DESC) WHERE (((category) = 'sleep') AND (is_deleted = 0));
CREATE INDEX IF NOT EXISTS idx_care_records_sync ON care_records (family_id, updated_at, id);
CREATE INDEX IF NOT EXISTS idx_care_records_timeline ON care_records (baby_id, start_time DESC) WHERE (is_deleted = 0);
CREATE INDEX IF NOT EXISTS idx_ephemeral_kv_expires ON ephemeral_kv (expires_at);
CREATE INDEX IF NOT EXISTS idx_families_status_active ON families (status, last_active_at DESC);
CREATE INDEX IF NOT EXISTS idx_feedback_replies_ticket ON feedback_replies (ticket_id, created_at);
CREATE INDEX IF NOT EXISTS idx_feedback_screenshots_ticket ON feedback_screenshots (ticket_id, sort_order);
CREATE INDEX IF NOT EXISTS idx_feedback_tickets_family_created ON feedback_tickets (family_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_feedback_tickets_status ON feedback_tickets (status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_growth_diary_sync ON growth_diary_entries (family_id, baby_id, updated_at, id);
CREATE INDEX IF NOT EXISTS idx_growth_diary_timeline ON growth_diary_entries (baby_id, entry_date DESC, created_at DESC) WHERE (is_deleted = 0);
CREATE INDEX IF NOT EXISTS idx_growth_measurements_baby_time ON growth_measurements (baby_id, measured_at DESC) WHERE (is_deleted = 0);
CREATE INDEX IF NOT EXISTS idx_growth_measurements_sync ON growth_measurements (family_id, baby_id, updated_at, id);
CREATE INDEX IF NOT EXISTS idx_health_documents_list ON health_documents (family_id, baby_id, document_date DESC, id) WHERE (is_deleted = 0);
CREATE INDEX IF NOT EXISTS idx_health_documents_sync ON health_documents (family_id, baby_id, updated_at, id);
CREATE INDEX IF NOT EXISTS idx_invite_tokens_family_created ON invite_tokens (family_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_invite_tokens_member ON invite_tokens (member_id) WHERE ((used_at IS NULL) AND (is_revoked = 0));
CREATE INDEX IF NOT EXISTS idx_member_oauth_union ON member_oauth_bindings (union_id) WHERE (union_id IS NOT NULL);
CREATE INDEX IF NOT EXISTS idx_member_sessions_active ON member_sessions (member_id) WHERE (revoked_at IS NULL);
CREATE INDEX IF NOT EXISTS idx_members_family_active ON members (family_id, is_active);
CREATE INDEX IF NOT EXISTS idx_messaging_logs_channel_created ON messaging_logs (channel, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_messaging_logs_created ON messaging_logs (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_password_reset_links_family ON password_reset_links (family_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_registration_invites_state_expires ON registration_invites (state, expires_at DESC);
CREATE INDEX IF NOT EXISTS idx_storage_objects_content_hash ON storage_objects (content_hash) WHERE (content_hash IS NOT NULL);
CREATE INDEX IF NOT EXISTS idx_storage_objects_family ON storage_objects (family_id) WHERE ((status) = 'active');
CREATE INDEX IF NOT EXISTS idx_storage_objects_family_created ON storage_objects (family_id, created_at DESC) WHERE ((status) = 'active');
CREATE INDEX IF NOT EXISTS idx_storage_objects_ref ON storage_objects (ref_entity_type, ref_entity_id);
CREATE INDEX IF NOT EXISTS idx_storage_objects_status ON storage_objects (status, purpose);
CREATE INDEX IF NOT EXISTS idx_upload_sessions_expiry ON upload_sessions (status, expires_at);
CREATE INDEX IF NOT EXISTS idx_upload_sessions_member ON upload_sessions (family_id, member_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_vaccine_records_baby ON vaccine_records (baby_id, scheduled_date) WHERE (is_deleted = 0);
CREATE INDEX IF NOT EXISTS idx_vaccine_records_sync ON vaccine_records (family_id, updated_at, id);
CREATE INDEX IF NOT EXISTS idx_voice_parse_logs_family_day ON voice_parse_logs (family_id, created_at DESC);
CREATE UNIQUE INDEX IF NOT EXISTS uq_admin_users_email_lower ON admin_users (lower((email)));
CREATE UNIQUE INDEX IF NOT EXISTS uq_admin_users_single_active_super ON admin_users (role) WHERE (((role) = 'platform_super') AND ((status) = 'active'));
CREATE UNIQUE INDEX IF NOT EXISTS uq_babies_one_default ON babies (family_id) WHERE ((is_default = 1) AND (is_archived = 0));
CREATE UNIQUE INDEX IF NOT EXISTS uq_baby_album_dedup ON baby_album_items (family_id, baby_id, content_hash) WHERE ((content_hash IS NOT NULL) AND (is_deleted = 0));
CREATE UNIQUE INDEX IF NOT EXISTS uq_backup_jobs_one_running ON backup_jobs (status) WHERE ((status) = 'running');
CREATE UNIQUE INDEX IF NOT EXISTS uq_care_record_photos_sort ON care_record_photos (record_id, sort_order);
CREATE UNIQUE INDEX IF NOT EXISTS uq_care_records_one_active_sleep ON care_records (baby_id) WHERE (((category) = 'sleep') AND ((status) = 'in_progress') AND (is_deleted = 0));
CREATE UNIQUE INDEX IF NOT EXISTS uq_db_connection_configs_single_active ON db_connection_configs ((1)) WHERE is_active;
CREATE UNIQUE INDEX IF NOT EXISTS uq_diary_entry_photos_sort ON diary_entry_photos (entry_id, sort_order);
CREATE UNIQUE INDEX IF NOT EXISTS uq_families_family_code_lower ON families (lower((family_code)));
CREATE UNIQUE INDEX IF NOT EXISTS uq_families_super_admin_email_lower ON families (lower((super_admin_email)));
CREATE UNIQUE INDEX IF NOT EXISTS uq_feedback_screenshots_sort ON feedback_screenshots (ticket_id, sort_order);
CREATE UNIQUE INDEX IF NOT EXISTS uq_growth_diary_milestone_catalog ON growth_diary_entries (baby_id, catalog_code) WHERE ((catalog_code IS NOT NULL) AND (is_deleted = 0));
CREATE UNIQUE INDEX IF NOT EXISTS uq_health_document_files_sort ON health_document_files (document_id, sort_order);
CREATE UNIQUE INDEX IF NOT EXISTS uq_storage_configs_single_active ON storage_configs ((1)) WHERE is_active;
CREATE UNIQUE INDEX IF NOT EXISTS uq_vaccine_records_catalog_dose ON vaccine_records (baby_id, catalog_id, dose_number) WHERE ((catalog_id IS NOT NULL) AND (is_deleted = 0));
CREATE UNIQUE INDEX IF NOT EXISTS uq_vaccine_records_client_ref ON vaccine_records (baby_id, client_ref) WHERE ((client_ref IS NOT NULL) AND (is_deleted = 0));
-- ---------------------------------------------------------------------------
-- Triggers: updated_at / version, album month, validation and limits.
-- ---------------------------------------------------------------------------
CREATE TRIGGER IF NOT EXISTS trg_admin_users_updated_at AFTER UPDATE ON admin_users FOR EACH ROW
BEGIN UPDATE admin_users SET updated_at = clock_timestamp() WHERE id = NEW.id; END;

CREATE TRIGGER IF NOT EXISTS trg_db_connection_configs_updated_at AFTER UPDATE ON db_connection_configs FOR EACH ROW
BEGIN UPDATE db_connection_configs SET updated_at = clock_timestamp() WHERE id = NEW.id; END;

CREATE TRIGGER IF NOT EXISTS trg_families_updated_at AFTER UPDATE ON families FOR EACH ROW
BEGIN UPDATE families SET updated_at = clock_timestamp() WHERE id = NEW.id; END;

CREATE TRIGGER IF NOT EXISTS trg_feedback_tickets_updated_at AFTER UPDATE ON feedback_tickets FOR EACH ROW
BEGIN UPDATE feedback_tickets SET updated_at = clock_timestamp() WHERE id = NEW.id; END;

CREATE TRIGGER IF NOT EXISTS trg_member_oauth_bindings_updated_at AFTER UPDATE ON member_oauth_bindings FOR EACH ROW
BEGIN UPDATE member_oauth_bindings SET updated_at = clock_timestamp() WHERE id = NEW.id; END;

CREATE TRIGGER IF NOT EXISTS trg_milestone_catalog_updated_at AFTER UPDATE ON milestone_catalog FOR EACH ROW
BEGIN UPDATE milestone_catalog SET updated_at = clock_timestamp() WHERE id = NEW.id; END;

CREATE TRIGGER IF NOT EXISTS trg_ops_requests_updated_at AFTER UPDATE ON ops_requests FOR EACH ROW
BEGIN UPDATE ops_requests SET updated_at = clock_timestamp() WHERE id = NEW.id; END;

CREATE TRIGGER IF NOT EXISTS trg_storage_configs_updated_at AFTER UPDATE ON storage_configs FOR EACH ROW
BEGIN UPDATE storage_configs SET updated_at = clock_timestamp() WHERE id = NEW.id; END;

CREATE TRIGGER IF NOT EXISTS trg_upload_sessions_updated_at AFTER UPDATE ON upload_sessions FOR EACH ROW
BEGIN UPDATE upload_sessions SET updated_at = clock_timestamp() WHERE id = NEW.id; END;

CREATE TRIGGER IF NOT EXISTS trg_vaccine_catalog_updated_at AFTER UPDATE ON vaccine_catalog FOR EACH ROW
BEGIN UPDATE vaccine_catalog SET updated_at = clock_timestamp() WHERE id = NEW.id; END;

CREATE TRIGGER IF NOT EXISTS trg_vaccine_records_updated_at AFTER UPDATE ON vaccine_records FOR EACH ROW
BEGIN UPDATE vaccine_records SET updated_at = clock_timestamp() WHERE id = NEW.id; END;

CREATE TRIGGER IF NOT EXISTS trg_platform_settings_updated_at AFTER UPDATE ON platform_settings FOR EACH ROW
BEGIN UPDATE platform_settings SET updated_at = clock_timestamp() WHERE key = NEW.key; END;

CREATE TRIGGER IF NOT EXISTS trg_babies_updated_at AFTER UPDATE ON babies FOR EACH ROW
BEGIN UPDATE babies SET updated_at = clock_timestamp(), version = OLD.version + 1 WHERE id = NEW.id; END;

CREATE TRIGGER IF NOT EXISTS trg_baby_album_items_updated_at AFTER UPDATE ON baby_album_items FOR EACH ROW
BEGIN UPDATE baby_album_items SET updated_at = clock_timestamp(), version = OLD.version + 1 WHERE id = NEW.id; END;

CREATE TRIGGER IF NOT EXISTS trg_care_records_updated_at AFTER UPDATE ON care_records FOR EACH ROW
BEGIN UPDATE care_records SET updated_at = clock_timestamp(), version = OLD.version + 1 WHERE id = NEW.id; END;

CREATE TRIGGER IF NOT EXISTS trg_growth_diary_entries_updated_at AFTER UPDATE ON growth_diary_entries FOR EACH ROW
BEGIN UPDATE growth_diary_entries SET updated_at = clock_timestamp(), version = OLD.version + 1 WHERE id = NEW.id; END;

CREATE TRIGGER IF NOT EXISTS trg_growth_measurements_updated_at AFTER UPDATE ON growth_measurements FOR EACH ROW
BEGIN UPDATE growth_measurements SET updated_at = clock_timestamp(), version = OLD.version + 1 WHERE id = NEW.id; END;

CREATE TRIGGER IF NOT EXISTS trg_health_documents_updated_at AFTER UPDATE ON health_documents FOR EACH ROW
BEGIN UPDATE health_documents SET updated_at = clock_timestamp(), version = OLD.version + 1 WHERE id = NEW.id; END;

CREATE TRIGGER IF NOT EXISTS trg_members_updated_at AFTER UPDATE ON members FOR EACH ROW
BEGIN UPDATE members SET updated_at = clock_timestamp(), version = OLD.version + 1 WHERE id = NEW.id; END;

-- Album taken_month is derived when a V1.2 client omits it.
CREATE TRIGGER IF NOT EXISTS trg_baby_album_taken_month_insert
AFTER INSERT ON baby_album_items FOR EACH ROW
WHEN NEW.taken_month IS NULL
BEGIN
  UPDATE baby_album_items
  SET taken_month = strftime('%Y-%m', NEW.taken_at, printf('%+d minutes', COALESCE(NEW.taken_offset_minutes, 0)))
  WHERE id = NEW.id;
END;

CREATE TRIGGER IF NOT EXISTS trg_baby_album_taken_month_update
AFTER UPDATE ON baby_album_items FOR EACH ROW
WHEN NEW.taken_month IS NULL
BEGIN
  UPDATE baby_album_items
  SET taken_month = strftime('%Y-%m', NEW.taken_at, printf('%+d minutes', COALESCE(NEW.taken_offset_minutes, 0)))
  WHERE id = NEW.id;
END;

-- Active storage object validation -------------------------------------------
CREATE TRIGGER IF NOT EXISTS trg_baby_album_validate_object_insert
BEFORE INSERT ON baby_album_items FOR EACH ROW
WHEN NOT EXISTS (
  SELECT 1 FROM storage_objects so
  WHERE so.id = NEW.storage_object_id AND so.family_id = NEW.family_id
    AND so.purpose = 'baby_album' AND so.status = 'active')
BEGIN
  SELECT RAISE(ABORT, 'baby album item must reference an active baby_album object in the same family');
END;

CREATE TRIGGER IF NOT EXISTS trg_baby_album_validate_object_update
BEFORE UPDATE ON baby_album_items FOR EACH ROW
WHEN NEW.storage_object_id IS NOT OLD.storage_object_id AND NOT EXISTS (
  SELECT 1 FROM storage_objects so
  WHERE so.id = NEW.storage_object_id AND so.family_id = NEW.family_id
    AND so.purpose = 'baby_album' AND so.status = 'active')
BEGIN
  SELECT RAISE(ABORT, 'baby album item must reference an active baby_album object in the same family');
END;

CREATE TRIGGER IF NOT EXISTS trg_babies_avatar_insert
BEFORE INSERT ON babies FOR EACH ROW
WHEN NEW.avatar_object_id IS NOT NULL AND NOT EXISTS (
  SELECT 1 FROM storage_objects so
  WHERE so.id = NEW.avatar_object_id AND so.family_id = NEW.family_id
    AND so.purpose = 'baby_avatar' AND so.status = 'active')
BEGIN SELECT RAISE(ABORT, 'avatar_object_id must reference an active baby_avatar object in the same family'); END;

CREATE TRIGGER IF NOT EXISTS trg_babies_avatar_update
BEFORE UPDATE ON babies FOR EACH ROW
WHEN NEW.avatar_object_id IS NOT NULL
  AND NEW.avatar_object_id IS NOT OLD.avatar_object_id AND NOT EXISTS (
  SELECT 1 FROM storage_objects so
  WHERE so.id = NEW.avatar_object_id AND so.family_id = NEW.family_id
    AND so.purpose = 'baby_avatar' AND so.status = 'active')
BEGIN SELECT RAISE(ABORT, 'avatar_object_id must reference an active baby_avatar object in the same family'); END;

CREATE TRIGGER IF NOT EXISTS trg_care_record_photos_validate_insert
BEFORE INSERT ON care_record_photos FOR EACH ROW
WHEN NOT EXISTS (
  SELECT 1 FROM storage_objects so
  JOIN care_records cr ON cr.id = NEW.record_id AND cr.family_id = NEW.family_id
  WHERE so.id = NEW.storage_object_id AND so.family_id = NEW.family_id
    AND so.status = 'active' AND cr.is_deleted = 0
    AND so.purpose = CASE cr.category
        WHEN 'diaper' THEN 'diaper_photo'
        WHEN 'status_note' THEN 'health_photo'
        ELSE '' END)
BEGIN SELECT RAISE(ABORT, 'care record photo must match an active diaper/status_note record and purpose'); END;

CREATE TRIGGER IF NOT EXISTS trg_care_record_photos_validate_update
BEFORE UPDATE ON care_record_photos FOR EACH ROW
WHEN (NEW.storage_object_id IS NOT OLD.storage_object_id OR NEW.record_id IS NOT OLD.record_id)
  AND NOT EXISTS (
  SELECT 1 FROM storage_objects so
  JOIN care_records cr ON cr.id = NEW.record_id AND cr.family_id = NEW.family_id
  WHERE so.id = NEW.storage_object_id AND so.family_id = NEW.family_id
    AND so.status = 'active' AND cr.is_deleted = 0
    AND so.purpose = CASE cr.category
        WHEN 'diaper' THEN 'diaper_photo'
        WHEN 'status_note' THEN 'health_photo'
        ELSE '' END)
BEGIN SELECT RAISE(ABORT, 'care record photo must match an active diaper/status_note record and purpose'); END;

CREATE TRIGGER IF NOT EXISTS trg_diary_entry_photos_validate_insert
BEFORE INSERT ON diary_entry_photos FOR EACH ROW
WHEN NOT EXISTS (
  SELECT 1 FROM storage_objects so
  WHERE so.id = NEW.storage_object_id AND so.family_id = NEW.family_id
    AND so.purpose = 'diary_photo' AND so.status = 'active')
BEGIN SELECT RAISE(ABORT, 'diary entry photo must reference an active diary_photo object in the same family'); END;

CREATE TRIGGER IF NOT EXISTS trg_diary_entry_photos_validate_update
BEFORE UPDATE ON diary_entry_photos FOR EACH ROW
WHEN NEW.storage_object_id IS NOT OLD.storage_object_id AND NOT EXISTS (
  SELECT 1 FROM storage_objects so
  WHERE so.id = NEW.storage_object_id AND so.family_id = NEW.family_id
    AND so.purpose = 'diary_photo' AND so.status = 'active')
BEGIN SELECT RAISE(ABORT, 'diary entry photo must reference an active diary_photo object in the same family'); END;

CREATE TRIGGER IF NOT EXISTS trg_feedback_screenshots_object_insert
BEFORE INSERT ON feedback_screenshots FOR EACH ROW
WHEN NOT EXISTS (
  SELECT 1 FROM storage_objects so
  WHERE so.id = NEW.storage_object_id AND so.family_id = NEW.family_id
    AND so.purpose = 'feedback_screenshot' AND so.status = 'active')
BEGIN SELECT RAISE(ABORT, 'feedback screenshot must reference an active feedback_screenshot object in the same family'); END;

CREATE TRIGGER IF NOT EXISTS trg_feedback_screenshots_object_update
BEFORE UPDATE ON feedback_screenshots FOR EACH ROW
WHEN NEW.storage_object_id IS NOT OLD.storage_object_id AND NOT EXISTS (
  SELECT 1 FROM storage_objects so
  WHERE so.id = NEW.storage_object_id AND so.family_id = NEW.family_id
    AND so.purpose = 'feedback_screenshot' AND so.status = 'active')
BEGIN SELECT RAISE(ABORT, 'feedback screenshot must reference an active feedback_screenshot object in the same family'); END;

-- Attachment limits -----------------------------------------------------------
CREATE TRIGGER IF NOT EXISTS trg_care_record_photos_limit
BEFORE INSERT ON care_record_photos FOR EACH ROW
WHEN (SELECT count(*) FROM care_record_photos WHERE record_id = NEW.record_id) >= 3
BEGIN SELECT RAISE(ABORT, 'care record photos max 3 per record'); END;

CREATE TRIGGER IF NOT EXISTS trg_family_custom_tags_limit
BEFORE INSERT ON family_custom_tags FOR EACH ROW
WHEN (SELECT count(*) FROM family_custom_tags WHERE family_id = NEW.family_id) >= 20
BEGIN SELECT RAISE(ABORT, 'family_custom_tags limit reached (max 20)'); END;

CREATE TRIGGER IF NOT EXISTS trg_feedback_screenshots_limit
BEFORE INSERT ON feedback_screenshots FOR EACH ROW
WHEN (SELECT count(*) FROM feedback_screenshots WHERE ticket_id = NEW.ticket_id) >= 4
BEGIN SELECT RAISE(ABORT, 'feedback screenshots max 4 per ticket'); END;

CREATE TRIGGER IF NOT EXISTS trg_health_documents_limit
BEFORE INSERT ON health_documents FOR EACH ROW
WHEN (SELECT count(*) FROM health_documents WHERE family_id = NEW.family_id AND is_deleted = 0) >= 1000
BEGIN SELECT RAISE(ABORT, 'health document limit reached'); END;

CREATE TRIGGER IF NOT EXISTS trg_diary_entry_photos_limit
BEFORE INSERT ON diary_entry_photos FOR EACH ROW
WHEN (
  (COALESCE((SELECT content_type FROM storage_objects WHERE id = NEW.storage_object_id), '') LIKE 'video/%'
    AND (SELECT count(*) FROM diary_entry_photos dep JOIN storage_objects so ON so.id = dep.storage_object_id
         WHERE dep.entry_id = NEW.entry_id AND so.content_type LIKE 'video/%') >= 1)
  OR (COALESCE((SELECT content_type FROM storage_objects WHERE id = NEW.storage_object_id), '') NOT LIKE 'video/%'
    AND (SELECT count(*) FROM diary_entry_photos dep JOIN storage_objects so ON so.id = dep.storage_object_id
         WHERE dep.entry_id = NEW.entry_id AND so.content_type LIKE 'image/%') >= 3)
  OR (SELECT count(*) FROM diary_entry_photos WHERE entry_id = NEW.entry_id) >= 4
)
BEGIN SELECT RAISE(ABORT, 'diary entry media limit reached'); END;

CREATE TRIGGER IF NOT EXISTS trg_health_document_files_validate_insert
BEFORE INSERT ON health_document_files FOR EACH ROW
WHEN NOT EXISTS (
  SELECT 1 FROM storage_objects so
  WHERE so.id = NEW.storage_object_id AND so.family_id = NEW.family_id
    AND so.purpose = 'health_document' AND so.status = 'active'
    AND so.content_type IN ('image/jpeg', 'image/png', 'image/webp', 'application/pdf'))
  OR ((SELECT so.content_type FROM storage_objects so WHERE so.id = NEW.storage_object_id) = 'application/pdf'
      AND (SELECT count(*) FROM health_document_files WHERE document_id = NEW.document_id) > 0)
  OR (SELECT count(*) FROM health_document_files f JOIN storage_objects so ON so.id = f.storage_object_id
      WHERE f.document_id = NEW.document_id AND so.content_type = 'application/pdf') > 0
  OR ((SELECT so.content_type FROM storage_objects so WHERE so.id = NEW.storage_object_id) <> 'application/pdf'
      AND (SELECT count(*) FROM health_document_files WHERE document_id = NEW.document_id) >= 12)
BEGIN SELECT RAISE(ABORT, 'health document attachment rule violated'); END;

CREATE TRIGGER IF NOT EXISTS trg_health_document_files_validate_update
BEFORE UPDATE ON health_document_files FOR EACH ROW
WHEN (NEW.storage_object_id IS NOT OLD.storage_object_id OR NEW.document_id IS NOT OLD.document_id) AND (
  NOT EXISTS (
    SELECT 1 FROM storage_objects so
    WHERE so.id = NEW.storage_object_id AND so.family_id = NEW.family_id
      AND so.purpose = 'health_document' AND so.status = 'active'
      AND so.content_type IN ('image/jpeg', 'image/png', 'image/webp', 'application/pdf'))
  OR ((SELECT so.content_type FROM storage_objects so WHERE so.id = NEW.storage_object_id) = 'application/pdf'
      AND (SELECT count(*) FROM health_document_files
           WHERE document_id = NEW.document_id AND storage_object_id <> OLD.storage_object_id) > 0)
  OR (SELECT count(*) FROM health_document_files f JOIN storage_objects so ON so.id = f.storage_object_id
      WHERE f.document_id = NEW.document_id AND f.storage_object_id <> OLD.storage_object_id
        AND so.content_type = 'application/pdf') > 0
  OR ((SELECT so.content_type FROM storage_objects so WHERE so.id = NEW.storage_object_id) <> 'application/pdf'
      AND (SELECT count(*) FROM health_document_files
           WHERE document_id = NEW.document_id AND storage_object_id <> OLD.storage_object_id) >= 12)
)
BEGIN SELECT RAISE(ABORT, 'health document attachment rule violated'); END;

-- Audit log is append-only; retention purge sets an in-process flag.
CREATE TRIGGER IF NOT EXISTS trg_audit_logs_append_only_update
BEFORE UPDATE ON audit_logs FOR EACH ROW
BEGIN SELECT RAISE(ABORT, 'audit_logs is append-only (op=UPDATE)'); END;

CREATE TRIGGER IF NOT EXISTS trg_audit_logs_append_only_delete
BEFORE DELETE ON audit_logs FOR EACH ROW
WHEN audit_purge_enabled() = 0
BEGIN SELECT RAISE(ABORT, 'audit_logs is append-only (op=DELETE)'); END;

-- Time-based validations (SQLite forbids non-deterministic functions in CHECK).
CREATE TRIGGER IF NOT EXISTS trg_babies_birthday_not_future_insert
BEFORE INSERT ON babies FOR EACH ROW
WHEN NEW.birthday > date('now','+8 hours')
BEGIN SELECT RAISE(ABORT, 'birthday must not be in the future'); END;

CREATE TRIGGER IF NOT EXISTS trg_babies_birthday_not_future_update
BEFORE UPDATE OF birthday ON babies FOR EACH ROW
WHEN NEW.birthday > date('now','+8 hours')
BEGIN SELECT RAISE(ABORT, 'birthday must not be in the future'); END;

CREATE TRIGGER IF NOT EXISTS trg_care_records_start_not_future_insert
BEFORE INSERT ON care_records FOR EACH ROW
WHEN NEW.start_time > strftime('%Y-%m-%dT%H:%M:%fZ','now','+5 minutes')
BEGIN SELECT RAISE(ABORT, 'care record start_time must not be in the future'); END;

CREATE TRIGGER IF NOT EXISTS trg_growth_measurements_not_future_insert
BEFORE INSERT ON growth_measurements FOR EACH ROW
WHEN NEW.measured_at > strftime('%Y-%m-%dT%H:%M:%fZ','now','+5 minutes')
BEGIN SELECT RAISE(ABORT, 'measured_at must not be in the future'); END;
