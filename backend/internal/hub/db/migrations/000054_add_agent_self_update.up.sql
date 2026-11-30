ALTER TABLE agents ADD COLUMN image_ref TEXT NOT NULL DEFAULT '';
ALTER TABLE agents ADD COLUMN update_blocker TEXT NOT NULL DEFAULT '';

-- The history of self-updates. The id is the request ID sent to the agent.
CREATE TABLE IF NOT EXISTS agent_updates (
    id             TEXT PRIMARY KEY,
    agent_id       TEXT NOT NULL,
    state          TEXT NOT NULL,
    from_version   TEXT NOT NULL,
    target_version TEXT NOT NULL,
    error          TEXT NOT NULL DEFAULT '',
    log            TEXT NOT NULL DEFAULT '',
    replacing_at   DATETIME,
    finished_at    DATETIME,
    created_at     DATETIME NOT NULL DEFAULT (datetime('now')),
    updated_at     DATETIME NOT NULL DEFAULT (datetime('now')),
    FOREIGN KEY (agent_id) REFERENCES agents(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_agent_updates_agent_created
    ON agent_updates(agent_id, created_at DESC);
-- An agent runs only one update at a time.
CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_updates_running
    ON agent_updates(agent_id) WHERE state IN ('pending', 'pulling', 'replacing');
