-- Turns off x-orcacd in the compose file for the application.
ALTER TABLE applications ADD COLUMN compose_settings_disabled INTEGER NOT NULL DEFAULT 0;
