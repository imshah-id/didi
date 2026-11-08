-- Didi schema v1.
--
-- Money is stored as integer cents (two implied decimals), never REAL.
-- Dates are ISO-8601 text (YYYY-MM-DD) so they sort and range-scan correctly.

CREATE TABLE IF NOT EXISTS meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
INSERT OR IGNORE INTO meta(key, value) VALUES ('schema_version', '1');
INSERT OR IGNORE INTO meta(key, value) VALUES ('revision', '0');

-- One row per import attempt, successful or not (RF-03, RF-07).
CREATE TABLE IF NOT EXISTS imports (
    id            INTEGER PRIMARY KEY,
    file_name     TEXT    NOT NULL,            -- as given by the user (base name)
    source_path   TEXT    NOT NULL,            -- absolute path at import time
    stored_path   TEXT,                        -- copy kept under <data>/originals
    sha256        TEXT    NOT NULL,
    size_bytes    INTEGER NOT NULL,
    archive_name  TEXT,                        -- header NOMARQ, e.g. COTAHIST.2024
    generated_on  TEXT,                        -- header DATGER (file generation date)
    started_at    TEXT    NOT NULL,            -- RFC3339 UTC
    finished_at   TEXT,
    status        TEXT    NOT NULL CHECK (status IN ('completed', 'failed', 'noop')),
    revision      INTEGER,                     -- base revision after this import
    records_total INTEGER NOT NULL DEFAULT 0,  -- 01 records in the file
    accepted      INTEGER NOT NULL DEFAULT 0,
    duplicated    INTEGER NOT NULL DEFAULT 0,
    conflicted    INTEGER NOT NULL DEFAULT 0,
    out_of_scope  INTEGER NOT NULL DEFAULT 0,
    rejected      INTEGER NOT NULL DEFAULT 0,
    note          TEXT                         -- error message or noop explanation
);
CREATE INDEX IF NOT EXISTS imports_sha256 ON imports(sha256);

-- An instrument is the identity an observation belongs to (RF-04):
-- (codneg, tpmerc, prazot, codbdi). Descriptive columns are the latest seen.
CREATE TABLE IF NOT EXISTS instruments (
    id         INTEGER PRIMARY KEY,
    codneg     TEXT NOT NULL,
    tpmerc     TEXT NOT NULL,
    codbdi     TEXT NOT NULL,
    prazot     TEXT NOT NULL DEFAULT '',
    nomres     TEXT NOT NULL DEFAULT '',
    especi     TEXT NOT NULL DEFAULT '',
    codisi     TEXT NOT NULL DEFAULT '',
    first_date TEXT,
    last_date  TEXT,
    obs_count  INTEGER NOT NULL DEFAULT 0,
    UNIQUE (codneg, tpmerc, codbdi, prazot)
);
CREATE INDEX IF NOT EXISTS instruments_codisi ON instruments(codisi);
CREATE INDEX IF NOT EXISTS instruments_nomres ON instruments(nomres);

-- One row per instrument per trading day.
CREATE TABLE IF NOT EXISTS observations (
    instrument_id INTEGER NOT NULL REFERENCES instruments(id),
    trade_date    TEXT    NOT NULL,
    nomres        TEXT    NOT NULL,
    especi        TEXT    NOT NULL,
    modref        TEXT    NOT NULL,   -- currency, e.g. R$
    fatcot        INTEGER NOT NULL,   -- quotation factor (1, 1000, ...)
    codisi        TEXT    NOT NULL,
    dismes        TEXT    NOT NULL,
    preabe        INTEGER NOT NULL,
    premax        INTEGER NOT NULL,
    premin        INTEGER NOT NULL,
    premed        INTEGER NOT NULL,
    preult        INTEGER NOT NULL,
    preofc        INTEGER NOT NULL,
    preofv        INTEGER NOT NULL,
    totneg        INTEGER NOT NULL,
    quatot        INTEGER NOT NULL,
    voltot        INTEGER NOT NULL,
    import_id     INTEGER NOT NULL REFERENCES imports(id),
    line_no       INTEGER NOT NULL,
    PRIMARY KEY (instrument_id, trade_date)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS observations_date ON observations(trade_date);

-- Same identity, different values (RF-02). The existing observation is kept
-- until an explicit resolution.
CREATE TABLE IF NOT EXISTS conflicts (
    id                 INTEGER PRIMARY KEY,
    instrument_id      INTEGER NOT NULL REFERENCES instruments(id),
    trade_date         TEXT    NOT NULL,
    existing_import_id INTEGER NOT NULL,
    existing_line_no   INTEGER NOT NULL,
    import_id          INTEGER NOT NULL REFERENCES imports(id),
    line_no            INTEGER NOT NULL,
    existing_json      TEXT    NOT NULL,
    incoming_json      TEXT    NOT NULL,
    detected_at        TEXT    NOT NULL,
    resolved_at        TEXT,
    resolution         TEXT CHECK (resolution IN ('accept_incoming', 'keep_existing')),
    reason             TEXT,
    revision           INTEGER                 -- revision after resolution, if it changed data
);
CREATE INDEX IF NOT EXISTS conflicts_import ON conflicts(import_id);
CREATE INDEX IF NOT EXISTS conflicts_open ON conflicts(instrument_id, trade_date) WHERE resolved_at IS NULL;
