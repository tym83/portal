-- Which state of the CRM's records the last complete reconciliation left
-- here. The CRM recognizes its own marks; one it does not know tells it that
-- it came back from a backup.
ALTER TABLE reconciliations ADD COLUMN mark     TEXT    NOT NULL DEFAULT '';
ALTER TABLE reconciliations ADD COLUMN revision INTEGER NOT NULL DEFAULT 0;

-- The first sign-in under a membership, reported to the CRM.
CREATE TABLE joins (
  membership TEXT    PRIMARY KEY REFERENCES memberships (id) ON DELETE CASCADE,
  joined_at  INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

-- Invitations to send by mail. The row goes with its membership, so nobody
-- is invited to what was closed meanwhile.
CREATE TABLE invitations (
  membership TEXT    PRIMARY KEY REFERENCES memberships (id) ON DELETE CASCADE,
  tries      INTEGER NOT NULL DEFAULT 0,
  next_at    INTEGER NOT NULL,
  sent_at    INTEGER
) STRICT, WITHOUT ROWID;

-- The sign-in code a browser asked for: one at a time, as an HMAC under a
-- key that lives only in the process. There is a row for every address
-- somebody typed, a guest's or not, for ten minutes at most.
CREATE TABLE challenges (
  browser    TEXT    PRIMARY KEY,
  email      TEXT    NOT NULL,
  code       BLOB    NOT NULL,
  expires_at INTEGER NOT NULL,
  tries      INTEGER NOT NULL DEFAULT 0
) STRICT, WITHOUT ROWID;

-- A signed-in browser. The id is a hash of the cookie, so the file opens no
-- session.
CREATE TABLE sessions (
  id           TEXT    PRIMARY KEY,
  guest        TEXT    NOT NULL REFERENCES guests (id) ON DELETE CASCADE,
  signed_in_at INTEGER NOT NULL,
  expires_at   INTEGER NOT NULL
) STRICT, WITHOUT ROWID;
CREATE INDEX sessions_by_guest ON sessions (guest);

-- Browsers from which a guest signed in before: they have a reserve of
-- codes that strangers cannot use up.
CREATE TABLE known_browsers (
  browser TEXT    NOT NULL,
  guest   TEXT    NOT NULL REFERENCES guests (id) ON DELETE CASCADE,
  seen_at INTEGER NOT NULL,
  PRIMARY KEY (browser, guest)
) STRICT, WITHOUT ROWID;
