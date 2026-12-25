-- Who may use a server that holds the inboxes of several people. No text of a note is in here,
-- and no key: of everything that opens something, only the SHA-256 fingerprint is kept.
-- Times are unix seconds.

-- Where inboxes live. Each account has one of its own today. It is no part of the account, so that
-- several people can share one later without moving any data.
CREATE TABLE spaces (
  id         TEXT PRIMARY KEY,          -- random, and safe as the name of a folder
  created_at INTEGER NOT NULL
) STRICT;

CREATE TABLE accounts (
  id         TEXT PRIMARY KEY,          -- random
  space      TEXT NOT NULL REFERENCES spaces(id),
  created_at INTEGER NOT NULL,
  closing_at INTEGER                    -- set when the person deletes the account, until all is gone
) STRICT;

-- How a person signs in; an account can have more than one way. The subject is the number or address the service gives, which stays the
-- same when a name changes; the name is only shown.
CREATE TABLE identities (
  service TEXT NOT NULL,
  subject TEXT NOT NULL,
  account TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
  name    TEXT NOT NULL,
  PRIMARY KEY (service, subject)
) STRICT;
CREATE INDEX identities_account ON identities(account);

CREATE TABLE invitations (
  service    TEXT NOT NULL,
  name       TEXT NOT NULL,             -- in lower case
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  PRIMARY KEY (service, name)
) STRICT;

-- A key belongs to an account and opens a space. A key taken back is a row that is gone.
CREATE TABLE keys (
  id         TEXT PRIMARY KEY,
  sum        BLOB NOT NULL UNIQUE,
  account    TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
  space      TEXT NOT NULL REFERENCES spaces(id),
  kind       TEXT NOT NULL,             -- computer, cloud or app
  name       TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  used_at    INTEGER
) STRICT;
CREATE INDEX keys_account ON keys(account, created_at);

-- A browser in which a person is signed in.
CREATE TABLE browsers (
  sum        BLOB PRIMARY KEY,
  account    TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL
) STRICT;
CREATE INDEX browsers_account ON browsers(account, created_at);

-- A person's yes to one computer, on its way from the browser to that computer.
CREATE TABLE codes (
  sum        BLOB PRIMARY KEY,
  account    TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
  name       TEXT NOT NULL,
  challenge  TEXT NOT NULL,
  expires_at INTEGER NOT NULL
) STRICT;
CREATE INDEX codes_account ON codes(account);
