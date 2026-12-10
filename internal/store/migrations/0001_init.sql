-- Spudshell agent schema v1. Never edit a shipped migration; add a new one.

CREATE TABLE kv (
  key        TEXT PRIMARY KEY,
  value      TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);

-- Append-only audit log. Exempt from quota expiry (DIAG-002).
CREATE TABLE audit_log (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  ts         INTEGER NOT NULL,
  actor      TEXT NOT NULL,
  origin_hub TEXT NOT NULL DEFAULT '',
  action     TEXT NOT NULL,
  subject    TEXT NOT NULL DEFAULT '',
  outcome    TEXT NOT NULL,
  detail     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX audit_ts ON audit_log(ts);

-- Fleet-shared signed records (peers, owner credentials, ...). The envelope
-- has room for an owner signature so Phase 2 can add owner-signed membership
-- without migrating data.
CREATE TABLE records (
  kind       TEXT NOT NULL,
  key        TEXT NOT NULL,
  version    INTEGER NOT NULL,
  origin     TEXT NOT NULL,
  value      BLOB NOT NULL,
  sealed     INTEGER NOT NULL DEFAULT 0,
  signature  TEXT NOT NULL,
  owner_sig  TEXT NOT NULL DEFAULT '',
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (kind, key)
);

CREATE TABLE peer_state (
  device_id    TEXT PRIMARY KEY,
  last_seen    INTEGER NOT NULL DEFAULT 0,
  last_attempt INTEGER NOT NULL DEFAULT 0,
  last_error   TEXT NOT NULL DEFAULT '',
  path         TEXT NOT NULL DEFAULT 'unknown',
  heartbeat    TEXT NOT NULL DEFAULT '{}'
);

CREATE TABLE peer_outages (
  device_id TEXT NOT NULL,
  from_ts   INTEGER NOT NULL,
  to_ts     INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (device_id, from_ts)
);

CREATE TABLE pair_codes (
  id         TEXT PRIMARY KEY,
  code       TEXT NOT NULL,
  expires_at INTEGER NOT NULL,
  failed     INTEGER NOT NULL DEFAULT 0,
  used       INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE sessions (
  id_hash    TEXT PRIMARY KEY,
  csrf       TEXT NOT NULL,
  epoch      INTEGER NOT NULL,
  created_at INTEGER NOT NULL,
  last_seen  INTEGER NOT NULL,
  source     TEXT NOT NULL DEFAULT ''
);

CREATE TABLE login_attempts (
  id     INTEGER PRIMARY KEY AUTOINCREMENT,
  ts     INTEGER NOT NULL,
  source TEXT NOT NULL,
  ok     INTEGER NOT NULL
);
CREATE INDEX login_attempts_ts ON login_attempts(ts);

CREATE TABLE totp_used (
  step INTEGER PRIMARY KEY
);

-- Generic numeric time series (raw samples) plus rollups.
CREATE TABLE series (
  ts      INTEGER NOT NULL,
  name    TEXT NOT NULL,
  subject TEXT NOT NULL DEFAULT '',
  value   REAL NOT NULL
);
CREATE INDEX series_name_ts ON series(name, subject, ts);
CREATE INDEX series_ts ON series(ts);

CREATE TABLE series_rollup (
  bucket  INTEGER NOT NULL,
  res     INTEGER NOT NULL,
  name    TEXT NOT NULL,
  subject TEXT NOT NULL DEFAULT '',
  min     REAL NOT NULL,
  max     REAL NOT NULL,
  sum     REAL NOT NULL,
  n       INTEGER NOT NULL,
  PRIMARY KEY (res, name, subject, bucket)
);
CREATE INDEX rollup_bucket ON series_rollup(bucket);

-- Structured snapshots (docker, units, processes, ports, ...). One row per
-- collection; only the newest few are kept per kind.
CREATE TABLE snapshots (
  id   INTEGER PRIMARY KEY AUTOINCREMENT,
  ts   INTEGER NOT NULL,
  kind TEXT NOT NULL,
  data TEXT NOT NULL
);
CREATE INDEX snapshots_kind_ts ON snapshots(kind, ts);

CREATE TABLE logs (
  id      INTEGER PRIMARY KEY AUTOINCREMENT,
  ts      INTEGER NOT NULL,
  source  TEXT NOT NULL,
  unit    TEXT NOT NULL DEFAULT '',
  level   TEXT NOT NULL DEFAULT '',
  message TEXT NOT NULL
);
CREATE INDEX logs_ts ON logs(ts);
CREATE INDEX logs_source_ts ON logs(source, ts);

CREATE TABLE security_events (
  id      INTEGER PRIMARY KEY AUTOINCREMENT,
  ts      INTEGER NOT NULL,
  kind    TEXT NOT NULL,
  user    TEXT NOT NULL DEFAULT '',
  source  TEXT NOT NULL DEFAULT '',
  method  TEXT NOT NULL DEFAULT '',
  UNIQUE (ts, kind, user, source, method)
);
CREATE INDEX security_ts ON security_events(ts);

CREATE TABLE checks (
  id          TEXT PRIMARY KEY,
  name        TEXT NOT NULL,
  type        TEXT NOT NULL,
  target      TEXT NOT NULL,
  interval_s  INTEGER NOT NULL,
  timeout_s   INTEGER NOT NULL,
  expect      TEXT NOT NULL DEFAULT '',
  warn_days   INTEGER NOT NULL DEFAULT 21,
  fail_days   INTEGER NOT NULL DEFAULT 7,
  enabled     INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE check_results (
  check_id TEXT NOT NULL,
  ts       INTEGER NOT NULL,
  ok       INTEGER NOT NULL,
  latency_ms INTEGER NOT NULL DEFAULT 0,
  detail   TEXT NOT NULL DEFAULT '',
  value    REAL
);
CREATE INDEX check_results_ts ON check_results(check_id, ts);

CREATE TABLE watch_units (
  unit TEXT PRIMARY KEY
);

CREATE TABLE links (
  id     TEXT PRIMARY KEY,
  label  TEXT NOT NULL,
  scheme TEXT NOT NULL,
  port   INTEGER NOT NULL,
  path   TEXT NOT NULL DEFAULT '/'
);

CREATE TABLE layouts (
  scope      TEXT PRIMARY KEY,
  version    INTEGER NOT NULL,
  data       TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE incidents (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  rule        TEXT NOT NULL,
  subject     TEXT NOT NULL DEFAULT '',
  severity    TEXT NOT NULL,
  state       TEXT NOT NULL,
  message     TEXT NOT NULL,
  since       INTEGER NOT NULL,
  resolved_at INTEGER NOT NULL DEFAULT 0,
  last_value  REAL
);
CREATE INDEX incidents_state ON incidents(state, rule, subject);

CREATE TABLE boots (
  boot_time INTEGER PRIMARY KEY,
  seen_at   INTEGER NOT NULL
);

CREATE TABLE collector_status (
  name       TEXT PRIMARY KEY,
  state      TEXT NOT NULL,
  reason     TEXT NOT NULL DEFAULT '',
  last_run   INTEGER NOT NULL DEFAULT 0,
  duration_ms INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE update_status (
  id          INTEGER PRIMARY KEY CHECK (id = 1),
  checked_at  INTEGER NOT NULL DEFAULT 0,
  channel     TEXT NOT NULL DEFAULT 'stable',
  latest      TEXT NOT NULL DEFAULT '',
  url         TEXT NOT NULL DEFAULT '',
  published   TEXT NOT NULL DEFAULT '',
  error       TEXT NOT NULL DEFAULT ''
);
INSERT INTO update_status (id) VALUES (1);
