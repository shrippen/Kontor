-- What a token of the HTTP API may do (#269). Those there are may only read, and
-- start a scan or a search, as before.
ALTER TABLE api_tokens ADD COLUMN may TEXT NOT NULL DEFAULT 'read'; -- 'read' or 'write'
