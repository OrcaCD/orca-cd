-- The outcome of the last image check of every application. A check may find
-- no images, so it can't be read from application_image_updates.
CREATE TABLE IF NOT EXISTS application_image_checks (
    application_id TEXT PRIMARY KEY,
    checked_at     DATETIME,
    error          TEXT NOT NULL DEFAULT '',
    FOREIGN KEY (application_id) REFERENCES applications(id) ON DELETE CASCADE
);

INSERT INTO application_image_checks (application_id, checked_at)
SELECT application_id, MAX(checked_at) FROM application_image_updates GROUP BY application_id;
