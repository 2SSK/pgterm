#!/usr/bin/env bash
# A script for pgterm. It runs in ~/.config/pgterm/scripts with:
#
#   PGHOST PGPORT PGUSER PGDATABASE   the session's connection (through its SSH tunnel)
#   PGPASSFILE                        its password, in a private file removed afterwards
#   PGOPTIONS                         read-only sessions while pgterm is in READ
#   PGTERM_MODE                       READ or WRITE
#   PGTERM_RESULT                     a file: tab-separated lines here, a header first,
#                                     become the summary sheet (tab shows it)
#
# Output is shown as text; there is no terminal, so ask with
#   printf 'Go on? ' ; read -r answer
# and answer with i in the output pane.
set -euo pipefail

psql -X -c 'select current_database(), current_user'
