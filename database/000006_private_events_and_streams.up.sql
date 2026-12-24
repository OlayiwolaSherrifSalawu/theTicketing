-- invite_token is the secret in a private event's share link. Every event
-- has one, so switching an event to private needs no extra step.
ALTER TABLE events
    ADD COLUMN visibility VARCHAR(10) NOT NULL DEFAULT 'public'
        CONSTRAINT events_visibility_known CHECK (visibility IN ('public', 'private')),
    ADD COLUMN invite_token TEXT NOT NULL DEFAULT replace(gen_random_uuid()::text, '-', ''),
    ADD COLUMN stream_url TEXT NOT NULL DEFAULT '';
