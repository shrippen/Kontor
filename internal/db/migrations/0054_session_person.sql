-- Record: who a sign-in came from. "" is the password, also for those made
-- before; else the issuer and the entry of oidc.allowed that fit, and the
-- sign-in holds only while kontor.yaml still names both (A-08).
ALTER TABLE sessions ADD COLUMN person TEXT NOT NULL DEFAULT '';
