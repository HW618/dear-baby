-- 000011: health photos + health archive
BEGIN;

-- 1) storage purposes
ALTER TABLE storage_objects
    DROP CONSTRAINT IF EXISTS storage_objects_purpose_check;
ALTER TABLE storage_objects
    ADD CONSTRAINT storage_objects_purpose_check
    CHECK (purpose IN (
        'baby_avatar', 'medical_export', 'feedback_screenshot', 'db_backup',
        'diaper_photo', 'diary_photo', 'baby_album', 'health_photo', 'health_document'
    ));

-- 2) care record photos: diaper or status_note
CREATE OR REPLACE FUNCTION validate_care_record_photo()
RETURNS TRIGGER AS $$
DECLARE
    v_purpose  VARCHAR(32);
    v_family   UUID;
    v_status   VARCHAR(20);
    v_cat      VARCHAR(20);
    v_deleted  BOOLEAN;
    v_expected VARCHAR(32);
BEGIN
    SELECT purpose, family_id, status
    INTO v_purpose, v_family, v_status
    FROM storage_objects
    WHERE id = NEW.storage_object_id;

    SELECT category, is_deleted
    INTO v_cat, v_deleted
    FROM care_records
    WHERE id = NEW.record_id AND family_id = NEW.family_id;

    IF v_cat = 'diaper' THEN
        v_expected := 'diaper_photo';
    ELSIF v_cat = 'status_note' THEN
        v_expected := 'health_photo';
    ELSE
        v_expected := NULL;
    END IF;

    IF v_expected IS NULL
       OR v_purpose IS DISTINCT FROM v_expected
       OR v_family IS DISTINCT FROM NEW.family_id
       OR v_status IS DISTINCT FROM 'active'
       OR v_deleted IS DISTINCT FROM FALSE THEN
        RAISE EXCEPTION 'care record photo must match an active diaper/status_note record and purpose'
            USING ERRCODE = 'foreign_key_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

-- 3) health documents
CREATE TABLE health_documents (
    id              UUID PRIMARY KEY,
    family_id       UUID         NOT NULL REFERENCES families(id) ON DELETE CASCADE,
    baby_id         UUID         NOT NULL,
    creator_id      UUID         NOT NULL,
    updated_by_id   UUID,
    doc_type        VARCHAR(20)  NOT NULL
                    CHECK (doc_type IN ('vaccine_book', 'lab_report', 'visit_record', 'other')),
    title           VARCHAR(80)  NOT NULL
                    CHECK (char_length(btrim(title)) BETWEEN 1 AND 80),
    organization    VARCHAR(80),
    document_date   DATE         NOT NULL,
    note            VARCHAR(500),
    version         BIGINT       NOT NULL DEFAULT 1,
    is_deleted      BOOLEAN      NOT NULL DEFAULT FALSE,
    deleted_at      TIMESTAMPTZ,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT fk_health_documents_baby_family
        FOREIGN KEY (family_id, baby_id) REFERENCES babies(family_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_health_documents_creator_family
        FOREIGN KEY (family_id, creator_id) REFERENCES members(family_id, id) ON DELETE RESTRICT,
    CONSTRAINT fk_health_documents_updated_by_family
        FOREIGN KEY (family_id, updated_by_id) REFERENCES members(family_id, id) ON DELETE SET NULL (updated_by_id),
    CONSTRAINT uq_health_documents_family_id UNIQUE (family_id, id),
    CONSTRAINT chk_health_documents_deleted_at
        CHECK (is_deleted = (deleted_at IS NOT NULL))
);

CREATE INDEX idx_health_documents_sync
    ON health_documents(family_id, baby_id, updated_at, id);
CREATE INDEX idx_health_documents_list
    ON health_documents(family_id, baby_id, document_date DESC, id)
    WHERE is_deleted = FALSE;

CREATE OR REPLACE FUNCTION enforce_health_document_limit()
RETURNS TRIGGER AS $$
DECLARE
    cnt INT;
BEGIN
    PERFORM 1 FROM families WHERE id = NEW.family_id FOR UPDATE;
    SELECT count(*) INTO cnt
    FROM health_documents
    WHERE family_id = NEW.family_id AND is_deleted = FALSE;
    IF cnt >= 1000 THEN
        RAISE EXCEPTION 'health document limit reached'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_health_documents_limit
    BEFORE INSERT ON health_documents
    FOR EACH ROW EXECUTE FUNCTION enforce_health_document_limit();

CREATE TRIGGER trg_health_documents_version
    BEFORE UPDATE ON health_documents
    FOR EACH ROW EXECUTE FUNCTION bump_version_updated_at();

-- 4) health document files
CREATE TABLE health_document_files (
    document_id       UUID     NOT NULL,
    storage_object_id UUID     NOT NULL,
    family_id         UUID     NOT NULL,
    sort_order        SMALLINT NOT NULL DEFAULT 0 CHECK (sort_order BETWEEN 0 AND 11),
    created_at        TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (document_id, storage_object_id),
    CONSTRAINT fk_health_document_files_doc_family
        FOREIGN KEY (family_id, document_id) REFERENCES health_documents(family_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_health_document_files_object_family
        FOREIGN KEY (family_id, storage_object_id) REFERENCES storage_objects(family_id, id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX uq_health_document_files_sort
    ON health_document_files(document_id, sort_order);

CREATE OR REPLACE FUNCTION validate_health_document_file()
RETURNS TRIGGER AS $$
DECLARE
    v_purpose      VARCHAR(32);
    v_family       UUID;
    v_status       VARCHAR(20);
    v_content_type VARCHAR(64);
    v_count        INT;
    v_pdf_count    INT;
BEGIN
    SELECT purpose, family_id, status, content_type
    INTO v_purpose, v_family, v_status, v_content_type
    FROM storage_objects
    WHERE id = NEW.storage_object_id;

    IF v_purpose IS DISTINCT FROM 'health_document'
       OR v_family IS DISTINCT FROM NEW.family_id
       OR v_status IS DISTINCT FROM 'active' THEN
        RAISE EXCEPTION 'health document file must reference an active health_document object in the same family'
            USING ERRCODE = 'foreign_key_violation';
    END IF;

    IF v_content_type NOT IN ('image/jpeg', 'image/png', 'image/webp', 'application/pdf') THEN
        RAISE EXCEPTION 'health document file type not allowed'
            USING ERRCODE = 'check_violation';
    END IF;

    SELECT count(*), count(*) FILTER (WHERE so.content_type = 'application/pdf')
    INTO v_count, v_pdf_count
    FROM health_document_files f
    JOIN storage_objects so ON so.id = f.storage_object_id
    WHERE f.document_id = NEW.document_id
      AND NOT (TG_OP = 'UPDATE' AND f.storage_object_id = OLD.storage_object_id);

    IF v_content_type = 'application/pdf' AND v_count > 0 THEN
        RAISE EXCEPTION 'PDF must be the only attachment'
            USING ERRCODE = 'check_violation';
    END IF;
    IF v_pdf_count > 0 THEN
        RAISE EXCEPTION 'PDF document cannot accept image attachments'
            USING ERRCODE = 'check_violation';
    END IF;
    IF v_content_type <> 'application/pdf' AND v_count >= 12 THEN
        RAISE EXCEPTION 'health document allows at most 12 images'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_health_document_files_validate
    BEFORE INSERT OR UPDATE OF storage_object_id, document_id ON health_document_files
    FOR EACH ROW EXECUTE FUNCTION validate_health_document_file();

COMMIT;
