-- Release 1, after version 2 is fully promoted (no version 1 pod is left to write name-only rows).
-- In batches, each in its own transaction, so no long lock and no long-running transaction.
DO $$
DECLARE
  done bigint;
BEGIN
  LOOP
    UPDATE accounts SET full_name = name
    WHERE id IN (SELECT id FROM accounts WHERE full_name IS NULL LIMIT 1000 FOR UPDATE SKIP LOCKED);
    GET DIAGNOSTICS done = ROW_COUNT;
    EXIT WHEN done = 0;
    COMMIT;
  END LOOP;
END $$;
