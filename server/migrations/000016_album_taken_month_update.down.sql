-- Restore the 000015 insert-only derivation.
CREATE OR REPLACE FUNCTION set_baby_album_taken_month()
RETURNS TRIGGER AS $$
BEGIN
    IF NEW.taken_month IS NULL THEN
        NEW.taken_month := to_char(
            (NEW.taken_at + make_interval(mins => COALESCE(NEW.taken_offset_minutes, 0))) AT TIME ZONE 'UTC',
            'YYYY-MM'
        );
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
