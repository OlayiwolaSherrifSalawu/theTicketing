-- Without the visibility column every event is public, so private ones are
-- removed rather than exposed.
DELETE FROM events WHERE visibility = 'private';
ALTER TABLE events
    DROP COLUMN IF EXISTS stream_url,
    DROP COLUMN IF EXISTS invite_token,
    DROP COLUMN IF EXISTS visibility;
