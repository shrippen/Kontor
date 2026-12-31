-- Record: why an inbox folder does not go on, by its kind (model.ProblemKind),
-- the file it is about and what the kind says more of. Until now one sentence
-- said all, and Kontor told the kind by its first words:
--
--   "a tag would be lost: 01.m4a/MOOD:2" -> unfit, 01.m4a, MOOD:2
--
-- File names are bytes: they need not be UTF-8, so they are cut as BLOB.
ALTER TABLE matches ADD COLUMN problem_kind TEXT NOT NULL DEFAULT '';
ALTER TABLE matches ADD COLUMN problem_file TEXT NOT NULL DEFAULT '';

UPDATE matches SET problem_kind = CASE problem
    WHEN 'import: these files stayed behind, the library has them already' THEN 'left'
    WHEN 'import: these files stayed behind, you left them out of the album' THEN 'leftout'
    WHEN 'import: these files stayed behind, you left them out or the library has them' THEN 'leftjoin'
    WHEN 'import: another album took this folder meanwhile; a new preview adds what tells them apart' THEN 'namesake'
    ELSE 'nameless' END, problem = ''
WHERE problem IN (
    'import: these files stayed behind, the library has them already',
    'import: these files stayed behind, you left them out of the album',
    'import: these files stayed behind, you left them out or the library has them',
    'import: another album took this folder meanwhile; a new preview adds what tells them apart',
    'the tags name no album or no artist');

-- The words before the file, then all the rest is the file.
UPDATE matches SET problem_kind = 'odd', problem_file = CAST(substr(CAST(problem AS BLOB), 19) AS TEXT), problem = ''
WHERE substr(problem, 1, 18) = 'no ordinary file: ';
UPDATE matches SET problem_kind = 'shut', problem_file = CAST(substr(CAST(problem AS BLOB), 23) AS TEXT), problem = ''
WHERE substr(problem, 1, 22) = 'no right to look into ';
UPDATE matches SET problem_kind = 'outdated', problem_file = CAST(substr(CAST(problem AS BLOB), 29) AS TEXT), problem = ''
WHERE substr(problem, 1, 28) = 'the preview is out of date: ';

-- File and tag, or format and file, with a slash between: neither the name of
-- a file nor a format holds one.
UPDATE matches SET problem_kind = 'unfit',
    problem_file = CAST(substr(CAST(problem AS BLOB), 22, instr(CAST(problem AS BLOB), x'2F') - 22) AS TEXT),
    problem = CAST(substr(CAST(problem AS BLOB), instr(CAST(problem AS BLOB), x'2F') + 1) AS TEXT)
WHERE substr(problem, 1, 21) = 'a tag would be lost: ' AND instr(CAST(problem AS BLOB), x'2F') > 0;
UPDATE matches SET problem_kind = 'ending',
    problem_file = CAST(substr(CAST(problem AS BLOB), instr(CAST(problem AS BLOB), x'2F') + 1) AS TEXT),
    problem = CAST(substr(CAST(problem AS BLOB), 19, instr(CAST(problem AS BLOB), x'2F') - 19) AS TEXT)
WHERE substr(problem, 1, 18) = 'keeps its ending: ' AND instr(CAST(problem AS BLOB), x'2F') > 0;

-- Work that failed, and why.
UPDATE matches SET problem_kind = substr(problem, 1, instr(problem, ':') - 1),
    problem = CAST(substr(CAST(problem AS BLOB), instr(CAST(problem AS BLOB), x'3A') + 2) AS TEXT)
WHERE problem_kind = '' AND substr(problem, 1, instr(problem, ': ')) IN ('import:', 'preview:', 'move:', 'delete:', 'split:');

UPDATE matches SET problem_kind = 'other' WHERE problem_kind = '' AND problem <> '';
