-- Services an admin let wait less than the global minimum release age.
ALTER TABLE applications ADD COLUMN release_age_exempt_services TEXT NOT NULL DEFAULT '[]';
