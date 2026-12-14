-- Keep baby_album_items.taken_month in sync when a V1.3 client corrects the
-- capture time or the capture-location offset. 000015 only derived the month
-- on insert, so album PATCH requests could leave the month grouping stale.
CREATE OR REPLACE FUNCTION set_baby_album_taken_month()
RETURNS TRIGGER AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NEW.taken_month IS NOT NULL THEN
            RETURN NEW;
        END IF;
    ELSIF NEW.taken_month IS DISTINCT FROM OLD.taken_month THEN
        -- A caller that explicitly supplied a different month keeps it.
        RETURN NEW;
    END IF;
    NEW.taken_month := to_char(
        (NEW.taken_at + make_interval(mins => COALESCE(NEW.taken_offset_minutes, 0))) AT TIME ZONE 'UTC',
        'YYYY-MM'
    );
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

-- Repair rows created after 000015 whose capture offset was corrected before
-- this trigger fix. Rows without an offset keep the 000015 Shanghai backfill.
UPDATE baby_album_items
SET taken_month = to_char(
    (taken_at + make_interval(mins => taken_offset_minutes)) AT TIME ZONE 'UTC',
    'YYYY-MM'
)
WHERE taken_offset_minutes IS NOT NULL;
