-- Didi schema v4: portfolio (PRD-F11, ADR-0002).
--
-- The only source of truth is the movements the person records. Positions,
-- average cost, cash and returns are derived on demand and never persisted.
-- Movements are never edited: a correction cancels (with a reason) and
-- records a new one. Money is integer cents; quantities are whole units.

CREATE TABLE IF NOT EXISTS portfolios (
    id          INTEGER PRIMARY KEY,
    name        TEXT    NOT NULL UNIQUE,
    description TEXT    NOT NULL DEFAULT '',
    currency    TEXT    NOT NULL DEFAULT 'R$',
    created_at  TEXT    NOT NULL
);

CREATE TABLE IF NOT EXISTS movements (
    id           INTEGER PRIMARY KEY,
    portfolio_id INTEGER NOT NULL REFERENCES portfolios(id),
    type         TEXT    NOT NULL CHECK (type IN ('compra', 'venda', 'subscricao', 'transferencia_entrada', 'transferencia_saida',
                                                 'venda_fracao', 'provento_recebido', 'aporte', 'retirada')),
    trade_date   TEXT    NOT NULL,              -- trade date, not settlement
    isin         TEXT,                          -- NULL for aporte / retirada
    codneg       TEXT,                          -- ticker as traded (informative; the position is by ISIN)
    quantity     INTEGER,                       -- whole units
    price        INTEGER,                       -- cents per unit
    fees         INTEGER NOT NULL DEFAULT 0,    -- cents, as informed; never estimated
    value        INTEGER,                       -- cents: cash amount (aporte, retirada, provento_recebido, venda_fracao) or cost (transferencia_entrada)
    event_id     INTEGER REFERENCES events(id), -- venda_fracao: the stock event that produced the fraction
    account      TEXT    NOT NULL DEFAULT '',   -- broker / account, free text
    note         TEXT    NOT NULL DEFAULT '',
    source       TEXT    NOT NULL,              -- manual | csv | b3_extrato
    import_id    INTEGER REFERENCES imports(id),
    line_no      INTEGER,
    status       TEXT    NOT NULL CHECK (status IN ('ativo', 'cancelado')),
    reason       TEXT,                          -- cancellation reason
    created_at   TEXT    NOT NULL,
    cancelled_at TEXT,
    revision     INTEGER                        -- base revision when this row last changed data
);
CREATE INDEX IF NOT EXISTS movements_portfolio_date ON movements(portfolio_id, trade_date, id);
CREATE INDEX IF NOT EXISTS movements_isin ON movements(isin);

-- Audit trail of every creation and cancellation.
CREATE TABLE IF NOT EXISTS movement_changes (
    id          INTEGER PRIMARY KEY,
    movement_id INTEGER NOT NULL REFERENCES movements(id),
    action      TEXT    NOT NULL,               -- created | cancelled
    before_json TEXT,
    after_json  TEXT,
    reason      TEXT,
    changed_at  TEXT    NOT NULL,
    revision    INTEGER
);
CREATE INDEX IF NOT EXISTS movement_changes_movement ON movement_changes(movement_id);

UPDATE meta SET value = '4' WHERE key = 'schema_version';
