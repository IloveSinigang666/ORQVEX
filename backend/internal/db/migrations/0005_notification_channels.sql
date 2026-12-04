-- Notification channels: outbound alert fan-out (Discord embeds, Slack text,
-- generic JSON). Every non-deduped ingested alert at/above the channel's
-- minimum severity is pushed to the target URL.

CREATE TABLE notification_channels (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name         TEXT NOT NULL,
    kind         TEXT NOT NULL CHECK (kind IN ('discord','slack','generic')),
    target_url   TEXT NOT NULL,
    min_severity TEXT NOT NULL DEFAULT 'high' CHECK (min_severity IN ('info','low','medium','high','critical')),
    enabled      BOOLEAN NOT NULL DEFAULT true,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_channels_enabled ON notification_channels(enabled) WHERE enabled;
