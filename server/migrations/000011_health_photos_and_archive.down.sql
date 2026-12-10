BEGIN;

DROP TRIGGER IF EXISTS trg_health_document_files_validate ON health_document_files;
DROP TABLE IF EXISTS health_document_files;
DROP TRIGGER IF EXISTS trg_health_documents_version ON health_documents;
DROP TRIGGER IF EXISTS trg_health_documents_limit ON health_documents;
DROP TABLE IF EXISTS health_documents;

-- Rollback discards V1.2 health uploads. Remove them before narrowing the
-- purpose check; otherwise the constraint cannot be restored once a single
-- health photo exists. Deleting the storage objects cascades care_record_photos.
DELETE FROM storage_objects WHERE purpose IN ('health_photo', 'health_document');

CREATE OR REPLACE FUNCTION validate_care_record_photo()
RETURNS TRIGGER AS $$
DECLARE
    v_purpose  VARCHAR(32);
    v_family   UUID;
    v_status   VARCHAR(20);
    v_cat      VARCHAR(20);
    v_deleted  BOOLEAN;
BEGIN
    SELECT purpose, family_id, status
    INTO v_purpose, v_family, v_status
    FROM storage_objects
    WHERE id = NEW.storage_object_id;

    IF v_purpose IS DISTINCT FROM 'diaper_photo'
       OR v_family IS DISTINCT FROM NEW.family_id
       OR v_status IS DISTINCT FROM 'active' THEN
        RAISE EXCEPTION 'care record photo must reference an active diaper_photo object in the same family'
            USING ERRCODE = 'foreign_key_violation';
    END IF;

    SELECT category, is_deleted
    INTO v_cat, v_deleted
    FROM care_records
    WHERE id = NEW.record_id AND family_id = NEW.family_id;

    IF v_cat IS DISTINCT FROM 'diaper' OR v_deleted IS DISTINCT FROM FALSE THEN
        RAISE EXCEPTION 'care record photos are only allowed on active diaper records'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP FUNCTION IF EXISTS validate_health_document_file();
DROP FUNCTION IF EXISTS enforce_health_document_limit();

ALTER TABLE storage_objects
    DROP CONSTRAINT IF EXISTS storage_objects_purpose_check;
ALTER TABLE storage_objects
    ADD CONSTRAINT storage_objects_purpose_check
    CHECK (purpose IN (
        'baby_avatar', 'medical_export', 'feedback_screenshot', 'db_backup',
        'diaper_photo', 'diary_photo', 'baby_album'
    ));

COMMIT;
