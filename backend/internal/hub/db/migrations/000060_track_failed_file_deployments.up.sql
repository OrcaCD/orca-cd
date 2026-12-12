ALTER TABLE applications ADD COLUMN failed_files_commit TEXT NOT NULL DEFAULT '';
ALTER TABLE applications ADD COLUMN failed_files_revision TEXT NOT NULL DEFAULT '';
