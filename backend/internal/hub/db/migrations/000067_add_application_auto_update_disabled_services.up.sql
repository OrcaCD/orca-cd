-- Compose services whose images automatic image updates leave as they are.
ALTER TABLE applications ADD COLUMN auto_update_disabled_services TEXT NOT NULL DEFAULT '[]';
