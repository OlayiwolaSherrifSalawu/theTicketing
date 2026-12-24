-- Reports about links members shared. They refer to the link by address, not
-- by row, so deleting and re-adding a link doesn't clear its reports.
CREATE TABLE link_reports (
    url         TEXT NOT NULL,
    reporter    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    reason      VARCHAR(50) NOT NULL,
    reported_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (url, reporter)
);

-- Links a moderator removed. They can't be shared again.
CREATE TABLE blocked_links (
    url        TEXT PRIMARY KEY,
    blocked_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Set when a moderator decides to keep a link: later reports are still
-- listed, but no longer hide it by themselves.
ALTER TABLE discovered_events ADD COLUMN reviewed_at TIMESTAMPTZ;
