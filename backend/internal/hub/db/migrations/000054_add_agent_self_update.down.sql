DROP TABLE IF EXISTS agent_updates;
ALTER TABLE agents DROP COLUMN update_blocker;
ALTER TABLE agents DROP COLUMN image_ref;
