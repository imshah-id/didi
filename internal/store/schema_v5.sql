-- Didi schema v5: manual asset-class overrides (PRD-F11 §10.1, F11.3).
--
-- The class of an instrument (acao, fii, etf, ...) is derived from the
-- especi/codbdi history of its ISIN by a rule table in code. Since the B3
-- moved FIIs, Fiagros and ETFs side by side into BDI 14 (2025-10-28), new
-- quotas cannot be told apart from the base: the person fixes the class
-- here. This is a declared fact, not a derived value, so it is persisted.

CREATE TABLE IF NOT EXISTS asset_classes (
    isin       TEXT    PRIMARY KEY,
    class      TEXT    NOT NULL CHECK (class IN ('acao', 'unit', 'bdr', 'fii', 'fiagro', 'etf', 'cota', 'direito', 'recibo', 'bonus', 'desconhecida')),
    note       TEXT    NOT NULL DEFAULT '',
    created_at TEXT    NOT NULL,
    revision   INTEGER NOT NULL
);

UPDATE meta SET value = '5' WHERE key = 'schema_version';
