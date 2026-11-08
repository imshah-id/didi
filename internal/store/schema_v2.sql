-- Didi schema v2: corporate events (PRD-F6).
--
-- Applied once on top of v1 by store.migrate; not idempotent (ALTER TABLE).

-- Imports now cover more than COTAHIST files.
ALTER TABLE imports ADD COLUMN kind TEXT NOT NULL DEFAULT 'cotahist';  -- cotahist | cvm_ipe | cvm_fre

-- One row per source document (CVM "Relatório Proventos" PDF, FRE table...).
-- Identity: (source, protocol, version). A reapresentação is a new row with
-- a higher version; the older one becomes 'superseded'.
CREATE TABLE IF NOT EXISTS event_documents (
    id              INTEGER PRIMARY KEY,
    source          TEXT    NOT NULL,            -- cvm_ipe | cvm_fre
    protocol        TEXT    NOT NULL,            -- numProtocolo
    version         INTEGER NOT NULL,            -- numVersao
    sequence        TEXT,                        -- numSequencia (download parameter)
    cnpj            TEXT    NOT NULL,
    company         TEXT    NOT NULL,
    cvm_code        TEXT,
    category        TEXT    NOT NULL,            -- e.g. Relatório Proventos
    reference_date  TEXT,
    delivery_date   TEXT,
    presentation    TEXT,                        -- AP / RE
    link            TEXT    NOT NULL,
    sha256          TEXT,
    stored_path     TEXT,
    size_bytes      INTEGER,
    status          TEXT    NOT NULL CHECK (status IN ('listed', 'imported', 'pending', 'superseded', 'unavailable')),
    note            TEXT,                        -- why pending/unavailable
    parsed_json     TEXT,                        -- the parsed report, for provenance and re-processing
    index_import_id INTEGER REFERENCES imports(id),
    fetched_at      TEXT,
    imported_at     TEXT,
    UNIQUE (source, protocol, version)
);
CREATE INDEX IF NOT EXISTS event_documents_status ON event_documents(status);
CREATE INDEX IF NOT EXISTS event_documents_cnpj   ON event_documents(cnpj);

-- Corporate events, keyed by ISIN (PRD-F6 RF-10).
CREATE TABLE IF NOT EXISTS events (
    id              INTEGER PRIMARY KEY,
    isin            TEXT    NOT NULL,
    type            TEXT    NOT NULL CHECK (type IN ('provento_dinheiro', 'dividendo', 'jcp', 'rendimento',
                                                   'desdobramento', 'grupamento', 'bonificacao')),
    approval_date   TEXT,
    com_date        TEXT,                        -- last day with rights
    ex_date         TEXT,                        -- first session without rights
    ex_date_derived INTEGER NOT NULL DEFAULT 0,  -- 1 when ex_date came from the base's trading calendar
    payment_date    TEXT,
    value           INTEGER,                     -- gross per unit, scaled 1e11 (cash events)
    currency        TEXT    NOT NULL DEFAULT 'R$',
    factor_num      INTEGER,                     -- stock events: new quantity = old * num / den
    factor_den      INTEGER,
    status          TEXT    NOT NULL CHECK (status IN ('proposto', 'confirmado', 'rejeitado', 'cancelado')),
    source          TEXT    NOT NULL,            -- cvm_ipe | cvm_fre | detector | manual
    document_id     INTEGER REFERENCES event_documents(id),
    line_no         INTEGER,                     -- row within the source document
    supersedes_id   INTEGER REFERENCES events(id),
    superseded_by   INTEGER REFERENCES events(id),
    detail_json     TEXT,                        -- base period, fiscal year, payment form, installments, evidence
    reason          TEXT,                        -- for manual / detector / cancellation
    created_at      TEXT    NOT NULL,
    revision        INTEGER                      -- base revision when this row last changed data
);
CREATE INDEX IF NOT EXISTS events_isin_com ON events(isin, com_date);
CREATE INDEX IF NOT EXISTS events_status   ON events(status);
CREATE INDEX IF NOT EXISTS events_document ON events(document_id);
-- Natural identity of a source event (PRD-F6 RF-10).
CREATE UNIQUE INDEX IF NOT EXISTS events_source_identity
    ON events(document_id, isin, line_no) WHERE document_id IS NOT NULL;

-- Audit trail of every manual or automatic state change.
CREATE TABLE IF NOT EXISTS event_changes (
    id          INTEGER PRIMARY KEY,
    event_id    INTEGER NOT NULL REFERENCES events(id),
    action      TEXT    NOT NULL,                -- created | confirmed | rejected | cancelled | superseded | edited
    before_json TEXT,
    after_json  TEXT,
    reason      TEXT,
    changed_at  TEXT    NOT NULL,
    revision    INTEGER
);
CREATE INDEX IF NOT EXISTS event_changes_event ON event_changes(event_id);

UPDATE meta SET value = '2' WHERE key = 'schema_version';
