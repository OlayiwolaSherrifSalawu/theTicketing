-- Events found on other sites. They are listings that link out, never
-- bookable here, so they live apart from the events table.
CREATE TABLE discovered_events (
    url        TEXT PRIMARY KEY,
    source     VARCHAR(50)  NOT NULL,
    city       VARCHAR(50)  NOT NULL,
    title      TEXT         NOT NULL,
    venue      TEXT         NOT NULL DEFAULT '',
    address    TEXT         NOT NULL DEFAULT '',
    lat        DOUBLE PRECISION NOT NULL,
    lng        DOUBLE PRECISION NOT NULL,
    starts_at  TIMESTAMPTZ  NOT NULL,
    ends_at    TIMESTAMPTZ  NOT NULL,
    has_time   BOOLEAN      NOT NULL, -- false when the source gives only a date
    image_url  TEXT         NOT NULL DEFAULT '',
    category   VARCHAR(50)  NOT NULL DEFAULT '', -- empty when unknown
    is_free    BOOLEAN,                 -- NULL when unknown
    seen_at    TIMESTAMPTZ  NOT NULL DEFAULT now()
);
CREATE INDEX discovered_events_city_idx ON discovered_events (city, ends_at);

-- One row per city: when it was last fetched, so each city is refreshed
-- by one worker at a time and no more often than needed.
CREATE TABLE discovery_runs (
    city        VARCHAR(50) PRIMARY KEY,
    started_at  TIMESTAMPTZ NOT NULL,
    finished_at TIMESTAMPTZ,
    ok          BOOLEAN NOT NULL DEFAULT false
);
