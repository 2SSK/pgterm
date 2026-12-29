#!/usr/bin/env bash
# Run one SQL file in many databases, and say what happened in each.
#
# In pgterm (space s, or ⏎ in this tab) every database becomes a row of the
# summary sheet (tab shows it); from :sh it runs the same, as text.
#
# pgterm has set PGHOST, PGPORT, PGUSER, PGDATABASE and the password,
# through the connection's SSH tunnel. In READ every session is read-only;
# mode=try needs WRITE, but keeps nothing.
set -uo pipefail

# --- edit these ---------------------------------------------------------------
targets='%'                 # a LIKE pattern ('app_%_42'), or a file: one name a line
sql="${BASH_SOURCE[0]%.sh}.sql"  # runs whole in each database: by default the .sql named as this script
mode=try                    # try: run it, then roll back · apply: commit in each
# ------------------------------------------------------------------------------

trap 'stopped=1' INT        # ctrl+c: finish reporting this database, then stop
stopped=0
: "${PGTERM_RESULT:=/dev/null}"
[[ -f $sql ]] || { echo "no such file: $sql" >&2; exit 1; }
[[ $mode == try || $mode == apply ]] || { echo "mode is try or apply" >&2; exit 1; }
now() { local t=${EPOCHREALTIME//[.,]/}; echo $((t / 1000)); }
log="$(basename "$0" .sh)-$(date +%Y%m%d-%H%M%S).log"   # status only, never values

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
echo "${#dbs[@]} databases match $targets, mode $mode:"
printf '  %s\n' "${dbs[@]}"
if [[ $mode == apply ]]; then
  printf 'Commit %s in each of %d databases? Type yes: ' "$sql" "${#dbs[@]}"
  read -r answer || answer=
  [[ $answer == yes ]] || { echo "Nothing ran."; exit 0; }
fi

printf 'database\tstatus\trows\tms\tnote\n' >> "$PGTERM_RESULT"
row() { printf '%s\t%s\t%s\t%s\t%s\n' "$@" | tee -a "$log" >> "$PGTERM_RESULT"; }
for db in "${dbs[@]}"; do
  start=$(now)
  if [[ $mode == try ]]; then
    out=$({ echo 'begin;'; cat "$sql"; echo; echo 'rollback;'; } | psql -X -v ON_ERROR_STOP=1 -d "$db" 2>&1)
  else
    out=$(psql -X -1 -v ON_ERROR_STOP=1 -d "$db" -f "$sql" 2>&1)
  fi
  rc=$? ms=$(( $(now) - start ))
  # rows written (INSERT/UPDATE/DELETE tags) or, when nothing writes, rows read
  rows=$(awk '/^(INSERT 0|UPDATE|DELETE) [0-9]+$/ {w += $NF; n++}
              /^\([0-9]+ rows?\)$/ {gsub(/[()]/, ""); r += $1}
              END {print (n ? w : r) + 0}' <<<"$out")
  writes=$(grep -cE '^(INSERT 0|UPDATE|DELETE) [0-9]+$' <<<"$out")
  if   (( stopped ));                  then st='ROLLED BACK' note='stopped with ctrl+c'
  elif (( rc != 0 ));                  then st=ERROR note=$(grep -m1 -o 'ERROR: .*' <<<"$out" || echo "exit $rc")
  elif (( writes > 0 && rows == 0 ));  then st=SKIPPED note='no row changed'
  else                                      st=OK note=$([[ $mode == try ]] && echo 'rolled back (try)')
  fi
  printf '── %s %s · %s rows · %s ms\n%s\n' "$db" "$st" "$rows" "$ms" "$out"
  row "$db" "$st" "$rows" "$ms" "${note//$'\t'/ }"
  (( stopped )) && { echo "stopped: ctrl+c"; exit 130; }
done
echo "Done. Log: $log"
