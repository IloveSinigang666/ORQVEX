-- SOAR desktop — 0005 notification channels (SQLite port of
-- 0005_notification_channels.sql): outbound alert fan-out (Discord embeds,
-- Slack text, generic JSON).

CREATE TABLE notification_channels (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    kind         TEXT NOT NULL CHECK (kind IN ('discord','slack','generic')),
    target_url   TEXT NOT NULL,
    min_severity TEXT NOT NULL DEFAULT 'high' CHECK (min_severity IN ('info','low','medium','high','critical')),
    enabled      INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0,1)),
    created_at   TEXT NOT NULL
);

CREATE INDEX idx_channels_enabled ON notification_channels(enabled) WHERE enabled;
