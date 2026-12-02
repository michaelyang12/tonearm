-- A station is a spec Claude wrote: brief, seed tracks, refill rules.
-- At most one is active (stopped_at IS NULL) at a time.
CREATE TABLE stations (
    id          INTEGER PRIMARY KEY,
    name        TEXT    NOT NULL,
    spec        TEXT    NOT NULL,          -- the station JSON as given
    started_at  INTEGER NOT NULL,          -- unix ms
    ends_at     INTEGER NOT NULL,          -- unix ms; auto-stop after this
    budget_usd  REAL    NOT NULL,          -- refill spend cap for this station
    stopped_at  INTEGER,                   -- unix ms; NULL while active
    stop_reason TEXT    NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX stations_one_active ON stations ((1)) WHERE stopped_at IS NULL;

-- One row per track Soloist played, written from its events.
CREATE TABLE plays (
    id           INTEGER PRIMARY KEY,
    uri          TEXT    NOT NULL,
    name         TEXT    NOT NULL DEFAULT '',
    artist       TEXT    NOT NULL DEFAULT '',  -- first credited artist
    artist_uri   TEXT    NOT NULL DEFAULT '',
    album        TEXT    NOT NULL DEFAULT '',
    duration_ms  INTEGER NOT NULL DEFAULT 0,
    started_at   INTEGER NOT NULL,             -- unix ms
    ended_at     INTEGER,                      -- unix ms; NULL while playing
    played_ms    INTEGER NOT NULL DEFAULT 0,   -- furthest position reached
    outcome      TEXT    NOT NULL DEFAULT 'playing'
                 CHECK (outcome IN ('playing', 'completed', 'skipped', 'stopped')),
    station_id   INTEGER REFERENCES stations(id) ON DELETE SET NULL
);
CREATE INDEX plays_started ON plays (started_at);
CREATE INDEX plays_artist ON plays (artist_uri, started_at);

-- What tonearm put in Soloist's queue, so refills do not repeat themselves.
CREATE TABLE queued (
    id          INTEGER PRIMARY KEY,
    uri         TEXT    NOT NULL,
    artist_uri  TEXT    NOT NULL DEFAULT '',
    station_id  INTEGER REFERENCES stations(id) ON DELETE SET NULL,
    reason      TEXT    NOT NULL DEFAULT '',   -- seed, refill, play, queue add
    queued_at   INTEGER NOT NULL               -- unix ms
);
CREATE INDEX queued_station ON queued (station_id, queued_at);

-- One row per headless `claude -p` refill, for budgets and debugging.
CREATE TABLE refills (
    id          INTEGER PRIMARY KEY,
    station_id  INTEGER NOT NULL REFERENCES stations(id) ON DELETE CASCADE,
    started_at  INTEGER NOT NULL,              -- unix ms
    ended_at    INTEGER,                       -- unix ms; NULL while running
    cost_usd    REAL    NOT NULL DEFAULT 0,
    queued      INTEGER NOT NULL DEFAULT 0,    -- tracks it added to the queue
    error       TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX refills_started ON refills (started_at);
