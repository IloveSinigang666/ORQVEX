-- 0001_control: Phase 0 service state. The full SOAR schema lands in
-- Phase 1 (mirroring backend/internal/db/migrations 0001..0005).
CREATE TABLE IF NOT EXISTS kv (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
