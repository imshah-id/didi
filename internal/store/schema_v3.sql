-- Didi schema v3: reference series (PRD-F9).
--
-- Daily/monthly rates and indexes from official open sources (Banco Central
-- SGS). Values are integers scaled by 1e8 (the source publishes six
-- decimals). Never overwritten: a different value for an existing date is a
-- conflict and the existing row stands.

CREATE TABLE IF NOT EXISTS reference_series (
    series    TEXT    NOT NULL,   -- CDI | SELIC | IPCA
    date      TEXT    NOT NULL,   -- YYYY-MM-DD
    value     INTEGER NOT NULL,   -- scaled 1e8, in the source's unit (percent per period)
    import_id INTEGER REFERENCES imports(id),
    PRIMARY KEY (series, date)
) WITHOUT ROWID;

UPDATE meta SET value = '3' WHERE key = 'schema_version';
