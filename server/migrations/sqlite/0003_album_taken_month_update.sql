-- Recompute taken_month when the capture time or offset is corrected.
DROP TRIGGER IF EXISTS trg_baby_album_taken_month_update;
CREATE TRIGGER trg_baby_album_taken_month_update
AFTER UPDATE OF taken_at, taken_offset_minutes ON baby_album_items FOR EACH ROW
WHEN NEW.taken_month = OLD.taken_month
BEGIN
  UPDATE baby_album_items
  SET taken_month = strftime('%Y-%m', NEW.taken_at, printf('%+d minutes', COALESCE(NEW.taken_offset_minutes, 0)))
  WHERE id = NEW.id;
END;

-- Repair rows whose capture offset was corrected before this trigger fix.
UPDATE baby_album_items
SET taken_month = strftime('%Y-%m', taken_at, printf('%+d minutes', taken_offset_minutes))
WHERE taken_offset_minutes IS NOT NULL;
