-- Record: who made a token of the HTTP API, as in sessions: it holds only while
-- kontor.yaml still lets that person in (A-13). "" is the password or the
-- command line, also for those made before.
ALTER TABLE api_tokens ADD COLUMN person TEXT NOT NULL DEFAULT '';
