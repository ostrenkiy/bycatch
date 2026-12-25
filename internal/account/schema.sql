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
  sum        BLOB UNIQUE,               -- none for an app, which has tokens
  account    TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
  space      TEXT NOT NULL REFERENCES spaces(id),
  kind       TEXT NOT NULL,             -- computer, cloud or app
  client     TEXT NOT NULL DEFAULT '',  -- which app: the address that names it
  name       TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  used_at    INTEGER
) STRICT;
CREATE INDEX keys_account ON keys(account, created_at);

-- What an app carries in place of a key: one that opens the inbox for an hour, and one that fetches
-- the next two. They go with the key they belong to. A used one stays until it runs out, because
-- one that comes twice was copied.
CREATE TABLE tokens (
  sum        BLOB PRIMARY KEY,
  key        TEXT NOT NULL REFERENCES keys(id) ON DELETE CASCADE,
  kind       TEXT NOT NULL,             -- access or refresh
  expires_at INTEGER NOT NULL,
  used_at    INTEGER                    -- when a refresh was used
) STRICT;
CREATE INDEX tokens_key ON tokens(key);

-- A browser in which a person is signed in.
CREATE TABLE browsers (
  sum        BLOB PRIMARY KEY,
  account    TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL
) STRICT;
CREATE INDEX browsers_account ON browsers(account, created_at);

-- A person's yes to one computer or app, on its way from the browser to it. Client and redirect say
-- which app, and where the code was sent; both are empty for a computer.
CREATE TABLE codes (
  sum        BLOB PRIMARY KEY,
  account    TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
  name       TEXT NOT NULL,
  challenge  TEXT NOT NULL,
  client     TEXT NOT NULL,
  redirect   TEXT NOT NULL,
  expires_at INTEGER NOT NULL
) STRICT;
CREATE INDEX codes_account ON codes(account);
