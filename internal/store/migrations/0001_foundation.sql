-- Whose data this is. A volume of one face is refused by the other.
CREATE TABLE installation (
  id         INTEGER PRIMARY KEY CHECK (id = 1),
  face       TEXT    NOT NULL,
  created_at INTEGER NOT NULL
) STRICT;

-- The published copies of records. The body holds only the fields of the
-- approved list; organization is the key in the guest's address, not an
-- identifier of the owner application.
CREATE TABLE projections (
  kind         TEXT    NOT NULL,
  key          TEXT    NOT NULL,
  owner        TEXT    NOT NULL,
  organization TEXT    NOT NULL,
  hash         TEXT    NOT NULL,
  body         TEXT    NOT NULL CHECK (json_valid(body)),
  received_at  INTEGER NOT NULL,
  PRIMARY KEY (kind, key)
) STRICT, WITHOUT ROWID;
CREATE INDEX projections_by_organization ON projections (organization, kind);
CREATE INDEX projections_by_owner ON projections (owner, kind);

-- A guest is a person who signs in; the address is the one fixed by the
-- invitation.
CREATE TABLE guests (
  id         TEXT    PRIMARY KEY,
  email      TEXT    NOT NULL UNIQUE,
  created_at INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

-- A membership ties a guest to one organization. Its version grows with
-- every change the owner application makes.
CREATE TABLE memberships (
  id           TEXT    PRIMARY KEY,
  guest        TEXT    NOT NULL REFERENCES guests (id) ON DELETE CASCADE,
  organization TEXT    NOT NULL,
  role         TEXT    NOT NULL,
  expires_at   INTEGER NOT NULL,
  version      INTEGER NOT NULL,
  UNIQUE (guest, organization)
) STRICT, WITHOUT ROWID;

-- A revocation outlives the membership it closed. A membership of the same
-- or a lower version stays closed whatever arrives later, so a delayed
-- message or an old backup cannot open it again.
CREATE TABLE revocations (
  membership TEXT    PRIMARY KEY,
  version    INTEGER NOT NULL,
  revoked_at INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

-- When an owner application last compared a whole set (the memberships
-- first) with this database. Guests are let in only while it is recent.
CREATE TABLE reconciliations (
  scope        TEXT    PRIMARY KEY,
  completed_at INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

-- Counters of the request limits, kept over a restart. A row is one token
-- bucket: the limit's name and what it counts (an address, a network).
CREATE TABLE rate_counters (
  scope      TEXT    NOT NULL,
  key        TEXT    NOT NULL,
  tokens     REAL    NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (scope, key)
) STRICT, WITHOUT ROWID;
CREATE INDEX rate_counters_by_age ON rate_counters (updated_at);
