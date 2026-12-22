-- Catalogue: what other services answered, so they are not asked again
-- before it expires (A-14). answer is the JSON of a model type, '' for
-- "nothing there". It may be lost: the services are asked again.
CREATE TABLE answers (
    service TEXT NOT NULL,
    request TEXT NOT NULL,
    answer  TEXT NOT NULL,
    asked   INTEGER NOT NULL,
    PRIMARY KEY (service, request)
);
