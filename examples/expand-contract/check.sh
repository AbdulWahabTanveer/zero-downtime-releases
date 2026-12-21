#!/usr/bin/env bash
# Applies the migrations one phase at a time and, after each, runs what every app version does
# (app/v*.sql: one write, one read) in a transaction that is rolled back. A version "works" in a
# phase when its write succeeds and its read finds no blank names. The result must match the
# table in docs/database-migrations.md: during a canary two versions run at once, and a
# rollback runs the old version against the new schema, so both have to work.
# Needs psql and DATABASE_URL pointing at an empty, throwaway database.
set -euo pipefail
cd "$(dirname "$0")"
: "${DATABASE_URL:?set DATABASE_URL to a throwaway Postgres database}"

run() { psql "$DATABASE_URL" -X -q -A -t -v ON_ERROR_STOP=1 "$@"; }

phases=(000_initial 001_expand 002_backfill 003_enforce 004_contract)
# Which versions may run during each phase.       v1   v2   v3
declare -A want=(
  [000_initial]="ok fail fail"
  [001_expand]="ok ok fail"
  [002_backfill]="ok ok ok"
  [003_enforce]="fail ok ok"
  [004_contract]="fail fail ok"
)

run -c 'SET client_min_messages = warning' -c 'DROP TABLE IF EXISTS accounts'
printf '%-14s %-6s %-6s %-6s\n' phase v1 v2 v3
mismatch=0
for phase in "${phases[@]}"; do
  run -f "migrations/$phase.sql"
  [[ "$phase" == 000_initial ]] && run -f seed.sql
  read -r -a expected <<< "${want[$phase]}"
  row=()
  for i in 0 1 2; do
    v="v$((i + 1))"
    if blank="$({ echo 'BEGIN;'; cat "app/$v.sql"; echo 'ROLLBACK;'; } | run 2> /dev/null | tail -n 1)" && [[ "$blank" == 0 ]]; then
      got=ok
    else
      got=fail
    fi
    if [[ "$got" == "${expected[$i]}" ]]; then row+=("$got"); else row+=("$got!"); mismatch=1; fi
  done
  printf '%-14s %-6s %-6s %-6s\n' "$phase" "${row[@]}"
done

if ((mismatch)); then
  echo "results marked ! differ from the compatibility table"
  exit 1
fi
echo "every phase works with exactly the versions the table allows"
