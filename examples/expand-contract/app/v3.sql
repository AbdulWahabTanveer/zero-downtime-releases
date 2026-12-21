-- Version 3: full_name only.
INSERT INTO accounts (full_name) VALUES ('Alan Turing');
SELECT count(*) FROM accounts WHERE full_name IS NULL;
