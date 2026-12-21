-- Release 2, before version 3 rolls out. Every row has full_name now; make the database enforce it.
SET lock_timeout = '3s';
-- NOT VALID takes a brief lock and checks only new rows; VALIDATE scans without blocking writes.
ALTER TABLE accounts ADD CONSTRAINT accounts_full_name_present CHECK (full_name IS NOT NULL) NOT VALID;
ALTER TABLE accounts VALIDATE CONSTRAINT accounts_full_name_present;
-- With a validated CHECK in place, SET NOT NULL skips its own full-table scan (Postgres 12+).
ALTER TABLE accounts ALTER COLUMN full_name SET NOT NULL;
ALTER TABLE accounts DROP CONSTRAINT accounts_full_name_present;
