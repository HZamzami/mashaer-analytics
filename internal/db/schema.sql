-- Kidana Mashaer operational dashboard schema (SQLite, modernc.org/sqlite).
-- Applied idempotently on every start.

CREATE TABLE IF NOT EXISTS tickets (
    sr_id                 INTEGER PRIMARY KEY,
    site                  TEXT    NOT NULL DEFAULT '',
    source                TEXT    NOT NULL DEFAULT '',
    status                TEXT    NOT NULL DEFAULT '',
    status_desc           TEXT    NOT NULL DEFAULT '',
    status_date           TEXT,
    class1_ar             TEXT    NOT NULL DEFAULT '',
    class1_en             TEXT    NOT NULL DEFAULT '',
    class2_ar             TEXT    NOT NULL DEFAULT '',
    class2_en             TEXT    NOT NULL DEFAULT '',
    class3_ar             TEXT    NOT NULL DEFAULT '',
    class3_en             TEXT    NOT NULL DEFAULT '',
    class4_ar             TEXT    NOT NULL DEFAULT '',
    class4_en             TEXT    NOT NULL DEFAULT '',
    work_zone             TEXT    NOT NULL DEFAULT '',
    location_code         TEXT    NOT NULL DEFAULT '',
    block_name            TEXT    NOT NULL DEFAULT '',
    zone_name             TEXT    NOT NULL DEFAULT '',
    asset_id              TEXT    NOT NULL DEFAULT '',
    requestor_phone       TEXT    NOT NULL DEFAULT '',
    contract_code         TEXT    NOT NULL DEFAULT '',
    contractor            TEXT    NOT NULL DEFAULT '',
    reported_name         TEXT    NOT NULL DEFAULT '',
    reported_by           TEXT    NOT NULL DEFAULT '',
    response_seconds      INTEGER,
    response_escalation   TEXT    NOT NULL DEFAULT '',
    resolution_seconds    INTEGER,
    resolution_escalation TEXT    NOT NULL DEFAULT '',
    reporting_entity      TEXT    NOT NULL DEFAULT '',
    details_ar            TEXT    NOT NULL DEFAULT '',
    lat                   REAL    NOT NULL,
    lon                   REAL    NOT NULL,
    geo_valid             INTEGER NOT NULL DEFAULT 1,
    priority              INTEGER NOT NULL DEFAULT 3,
    external_ticket_id    TEXT    NOT NULL DEFAULT '',
    handling_party_ar     TEXT    NOT NULL DEFAULT '',
    treat                 TEXT    NOT NULL DEFAULT '',
    opened_at             TEXT    NOT NULL,
    dispatched_at         TEXT,
    resolved_at           TEXT,
    lifespan_seconds      INTEGER,
    period                TEXT    NOT NULL DEFAULT '',
    csat_score            INTEGER CHECK (csat_score  BETWEEN 1 AND 5),
    ces_score             INTEGER CHECK (ces_score   BETWEEN 1 AND 5),
    speed_score           INTEGER CHECK (speed_score BETWEEN 1 AND 5),
    survey_at             TEXT,
    imported_at           TEXT    NOT NULL DEFAULT (datetime('now')),
    -- models.NormalizeSearch of the searchable fields; NULL = recompute
    -- (db.RefreshSearch). Never includes names or phone numbers.
    search_norm           TEXT,
    -- Location correction (ingest.RefreshLocations, rules in internal/geo/locate.go).
    -- rep_lat/rep_lon: the coordinate as reported in the workbook (NULL =
    -- unparseable). lat/lon/geo_valid above are the map position derived from
    -- it; geo_precision (geo.Prec*) says how: confirmed | moved | placed |
    -- conflict | area | unverified | missing; '' = not derived yet.
    -- geo_offset_m: metres from the reported point to the location's
    -- consensus point (moved and conflict only).
    rep_lat               REAL,
    rep_lon               REAL,
    geo_precision         TEXT    NOT NULL DEFAULT '',
    geo_offset_m          REAL
);

CREATE INDEX IF NOT EXISTS idx_tickets_opened     ON tickets(opened_at);
CREATE INDEX IF NOT EXISTS idx_tickets_period     ON tickets(period);
CREATE INDEX IF NOT EXISTS idx_tickets_site       ON tickets(site);
CREATE INDEX IF NOT EXISTS idx_tickets_treat      ON tickets(treat);
CREATE INDEX IF NOT EXISTS idx_tickets_class1     ON tickets(class1_en);
CREATE INDEX IF NOT EXISTS idx_tickets_contractor ON tickets(contractor);
CREATE INDEX IF NOT EXISTS idx_tickets_priority   ON tickets(priority);
CREATE INDEX IF NOT EXISTS idx_tickets_block      ON tickets(site, block_name);
CREATE INDEX IF NOT EXISTS idx_tickets_phone      ON tickets(requestor_phone);

-- Raw per-ticket survey responses (CSAT/CES/Speed on 1–5), kept for audit and
-- unmatched counts. matched_sr_id is NULL when no ticket matched.
CREATE TABLE IF NOT EXISTS survey_responses (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    sr_id           INTEGER,
    requestor_phone TEXT NOT NULL DEFAULT '',
    csat_score      INTEGER,
    ces_score       INTEGER,
    speed_score     INTEGER,
    survey_at       TEXT,
    matched_sr_id   INTEGER REFERENCES tickets(sr_id) ON DELETE SET NULL,
    match_method    TEXT NOT NULL DEFAULT '',
    source_file     TEXT NOT NULL DEFAULT '',
    imported_at     TEXT NOT NULL DEFAULT (datetime('now'))
);

-- Workbook benchmarks: Sheet12 (satisfaction), Sheet4 / "ovar all KPI" (phase averages).
-- key e.g. 'csat', 'avg_response_min'; period '' | 'Readiness' | 'Operation'; party '' | 'Kidana' | 'External' | 'Charity'.
CREATE TABLE IF NOT EXISTS benchmarks (
    key    TEXT NOT NULL,
    period TEXT NOT NULL DEFAULT '',
    party  TEXT NOT NULL DEFAULT '',
    value  REAL NOT NULL,
    PRIMARY KEY (key, period, party)
);

-- Consensus position per location (site + location code), derived from the
-- tickets' reported coordinates by ingest.RefreshLocations and rebuilt on
-- every import. kind: point (reports agree on one spot) | area (spread out:
-- a zone or network code) | sparse (too few reports). Official GIS locations
-- can replace this table later.
CREATE TABLE IF NOT EXISTS locations (
    site          TEXT    NOT NULL,
    location_code TEXT    NOT NULL,
    lat           REAL,
    lon           REAL,
    reports       INTEGER NOT NULL,
    support       INTEGER NOT NULL,
    spread_m      REAL,
    kind          TEXT    NOT NULL,
    PRIMARY KEY (site, location_code)
);

CREATE TABLE IF NOT EXISTS meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
