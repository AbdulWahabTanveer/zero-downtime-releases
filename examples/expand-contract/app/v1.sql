-- Version 1: writes and reads `name`.
INSERT INTO accounts (name) VALUES ('Alan Turing');
SELECT count(*) FROM accounts WHERE name IS NULL;
