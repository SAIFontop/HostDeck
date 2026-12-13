CREATE TABLE users (
  id             TEXT PRIMARY KEY,
  username       TEXT NOT NULL UNIQUE COLLATE NOCASE,
  password_hash  TEXT NOT NULL,
  role           TEXT NOT NULL CHECK (role IN ('owner','admin','user')),
  totp_secret    BLOB,
  totp_enabled   INTEGER NOT NULL DEFAULT 0,
  recovery_codes TEXT NOT NULL DEFAULT '[]',
  created_at     TEXT NOT NULL
);

CREATE TABLE sessions (
  id           TEXT PRIMARY KEY,
  user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  token_hash   TEXT NOT NULL UNIQUE,
  user_agent   TEXT NOT NULL DEFAULT '',
  ip           TEXT NOT NULL DEFAULT '',
  created_at   TEXT NOT NULL,
  last_seen_at TEXT NOT NULL,
  expires_at   TEXT NOT NULL
);
CREATE INDEX sessions_user ON sessions(user_id);

CREATE TABLE servers (
  id                   TEXT PRIMARY KEY,
  name                 TEXT NOT NULL,
  blueprint_id         TEXT NOT NULL,
  variables            TEXT NOT NULL DEFAULT '{}',
  agreements           TEXT NOT NULL DEFAULT '{}',
  memory_mb            INTEGER NOT NULL DEFAULT 0,
  cpu_percent          INTEGER NOT NULL DEFAULT 0,
  disk_mb              INTEGER NOT NULL DEFAULT 0,
  auto_start           INTEGER NOT NULL DEFAULT 0,
  auto_restart         INTEGER NOT NULL DEFAULT 1,
  sleep_when_empty_min INTEGER NOT NULL DEFAULT 0,
  install_state        TEXT NOT NULL DEFAULT 'installing',
  created_at           TEXT NOT NULL
);

CREATE TABLE allocations (
  server_id TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
  name      TEXT NOT NULL,
  port      INTEGER NOT NULL,
  protocol  TEXT NOT NULL,
  PRIMARY KEY (server_id, name),
  UNIQUE (port)
);

CREATE TABLE keys (
  id         TEXT PRIMARY KEY,
  value      BLOB NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE backups (
  id         TEXT PRIMARY KEY,
  server_id  TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
  name       TEXT NOT NULL,
  file       TEXT NOT NULL,
  size       INTEGER NOT NULL DEFAULT 0,
  status     TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE INDEX backups_server ON backups(server_id);

CREATE TABLE schedules (
  id          TEXT PRIMARY KEY,
  server_id   TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
  name        TEXT NOT NULL,
  cron        TEXT NOT NULL,
  actions     TEXT NOT NULL DEFAULT '[]',
  enabled     INTEGER NOT NULL DEFAULT 1,
  last_run_at TEXT,
  created_at  TEXT NOT NULL
);
CREATE INDEX schedules_server ON schedules(server_id);

CREATE TABLE audit_log (
  id       INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id  TEXT NOT NULL DEFAULT '',
  username TEXT NOT NULL DEFAULT '',
  action   TEXT NOT NULL,
  target   TEXT NOT NULL DEFAULT '',
  ip       TEXT NOT NULL DEFAULT '',
  at       TEXT NOT NULL
);

CREATE TABLE settings (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
