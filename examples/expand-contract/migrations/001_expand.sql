-- Release 1, before version 2 rolls out. Additive only, so version 1 keeps working.
-- Fail fast instead of queueing behind a long transaction while every query queues behind us.
SET lock_timeout = '3s';
-- Nullable with no default: a catalog change, no table rewrite.
ALTER TABLE accounts ADD COLUMN full_name text;
-- Version 3 will stop writing `name`; relaxing the constraint now keeps that release migration-free.
ALTER TABLE accounts ALTER COLUMN name DROP NOT NULL;
