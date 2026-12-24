-- Links to events on other sites that members add by hand. Both columns are
-- NULL for listings the site found by itself.
ALTER TABLE discovered_events
    ADD COLUMN submitted_by UUID REFERENCES users(id) ON DELETE CASCADE,
    ADD COLUMN submitted_at TIMESTAMPTZ;
CREATE INDEX discovered_events_submitted_by_idx ON discovered_events (submitted_by, submitted_at)
    WHERE submitted_by IS NOT NULL;
