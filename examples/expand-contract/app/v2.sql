-- Version 2: writes both columns; reads full_name and falls back to name for rows version 1 wrote.
INSERT INTO accounts (name, full_name) VALUES ('Alan Turing', 'Alan Turing');
SELECT count(*) FROM accounts WHERE coalesce(full_name, name) IS NULL;
