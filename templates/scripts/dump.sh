#!/usr/bin/env bash
# pg_dump each database (custom format) before a risky change, into
# dumps/<time>/<database>.dump. Restore one with pg_restore -d <db> <file>.
set -uo pipefail

# --- edit these ---------------------------------------------------------------
targets='%'                 # a LIKE pattern ('app_%_42'), or a file: one name a line
# ------------------------------------------------------------------------------

trap 'stopped=1' INT
stopped=0
: "${PGTERM_RESULT:=/dev/null}"
now() { local t=${EPOCHREALTIME//[.,]/}; echo $((t / 1000)); }
dir="dumps/$(date +%Y%m%d-%H%M%S)"
mkdir -p "$dir"

if [[ -f $targets ]]; then
  mapfile -t dbs < <(cut -d, -f1 "$targets" | tr -d '\r" ' | grep -v -e '^$' -e '^#' -e '^datname$')
else
  mapfile -t dbs < <(psql -X -At -v pattern="$targets" <<'SQL'
select datname from pg_database
 where not datistemplate and datallowconn and datname like :'pattern'
 order by 1;
SQL
)
fi
(( ${#dbs[@]} )) || { echo "no databases match $targets"; exit 0; }
echo "Dumping ${#dbs[@]} databases into $dir"

printf 'database\tstatus\tbytes\tms\tnote\n' >> "$PGTERM_RESULT"
for db in "${dbs[@]}"; do
  start=$(now)
  if out=$(pg_dump -Fc -f "$dir/$db.dump" "$db" 2>&1); then
    st=OK note=
  else
    st=ERROR note=$(head -n1 <<<"$out")
  fi
  bytes=$(wc -c < "$dir/$db.dump" 2>/dev/null || echo 0)
  ms=$(( $(now) - start ))
  printf '── %s %s · %s bytes · %s ms\n%s\n' "$db" "$st" "$bytes" "$ms" "$out"
  printf '%s\t%s\t%s\t%s\t%s\n' "$db" "$st" "$bytes" "$ms" "${note//$'\t'/ }" >> "$PGTERM_RESULT"
  (( stopped )) && { echo "stopped: ctrl+c"; exit 130; }
done
echo "Done: $dir"
