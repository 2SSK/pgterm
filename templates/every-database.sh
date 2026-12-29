#!/usr/bin/env bash
# Run one SQL file in every database whose name matches a pattern, and log
# what happened in each.
#
#   ./every-database.sh 'runtime_%_42' check.sql
#
# pgterm's :sh has already set PGHOST, PGPORT, PGUSER, PGDATABASE and the
# password (through the SSH tunnel, if the connection has one). In a READ
# session every database is read-only, so a check can never write.
#
# Each database runs the whole file in one transaction (psql -1): it is all
# kept, or nothing is. A database the file fails in is logged as ERROR and
# the run goes on with the next.
set -euo pipefail

pattern=${1:?usage: every-database.sh <LIKE pattern> <file.sql>}
sql=${2:?usage: every-database.sh <LIKE pattern> <file.sql>}
[[ -f $sql ]] || { echo "no such file: $sql" >&2; exit 1; }
log="every-database-$(date +%Y%m%d-%H%M%S).log"

mapfile -t dbs < <(psql -X -At -d postgres -v pattern="$pattern" <<'SQL'
select datname
  from pg_database
 where not datistemplate and datallowconn and datname like :'pattern'
 order by 1;
SQL
)

echo "${#dbs[@]} databases match $pattern:"
printf '  %s\n' "${dbs[@]}"
read -r -p "Run $sql in each? (yes/no) " answer
[[ $answer == yes ]] || exit 0

ok=0 failed=0
for db in "${dbs[@]}"; do
  if out=$(psql -X -1 -v ON_ERROR_STOP=1 -d "$db" -f "$sql" 2>&1); then
    ok=$((ok + 1))
    printf '=== %s: OK\n%s\n' "$db" "$out" | tee -a "$log"
  else
    failed=$((failed + 1))
    printf '=== %s: ERROR\n%s\n' "$db" "$out" | tee -a "$log"
  fi
done
echo "Done: $ok OK, $failed failed. Log: $log"
