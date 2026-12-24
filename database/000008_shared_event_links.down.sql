DROP INDEX IF EXISTS discovered_events_submitted_by_idx;
ALTER TABLE discovered_events
    DROP COLUMN IF EXISTS submitted_at,
    DROP COLUMN IF EXISTS submitted_by;
