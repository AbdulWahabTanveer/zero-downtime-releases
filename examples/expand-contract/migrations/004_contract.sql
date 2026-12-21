-- Release 3, once version 3 has been stable long enough that rolling back to version 2 is off the table.
SET lock_timeout = '3s';
ALTER TABLE accounts DROP COLUMN name;
