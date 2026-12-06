#!/usr/bin/env bash
# Runs the whole test suite against each supported PostgreSQL major
# version, each in a throwaway container on a free local port.
# Usage: scripts/test-matrix.sh [versions...]   (default: 15 16 17 18 19)
set -euo pipefail

versions=("${@:-15 16 17 18 19}")
read -r -a versions <<<"${versions[*]}"
failed=()
password=matrix-secret # unlike the user name, so tests can tell them apart

for v in "${versions[@]}"; do
	name="pgterm-test-pg$v"
	docker rm -f "$name" >/dev/null 2>&1 || true
	docker run -d --rm --name "$name" \
		-e POSTGRES_USER=pgterm -e POSTGRES_PASSWORD="$password" -e POSTGRES_DB=pgterm_test \
		-p 127.0.0.1::5432 "postgres:$v-alpine" >/dev/null
	trap 'docker rm -f "$name" >/dev/null 2>&1 || true' EXIT
	port=$(docker port "$name" 5432/tcp | head -1 | sed 's/.*://')
	for _ in $(seq 1 60); do
		docker exec "$name" pg_isready -U pgterm -d pgterm_test -h 127.0.0.1 >/dev/null 2>&1 && break
		sleep 1
	done
	out=$(mktemp)
	# The password is also in PGPASSWORD: pgterm's own connections ignore one
	# written in a URL, as they do in real use.
	if PGPASSWORD="$password" PGTERM_DSN="postgres://pgterm:$password@127.0.0.1:$port/pgterm_test?sslmode=disable" \
		go test -count=1 -race ./... >"$out" 2>&1; then
		echo "PostgreSQL $v: ok"
	else
		echo "PostgreSQL $v: FAILED"
		grep -E "^(--- FAIL|FAIL|panic)|_test\.go:[0-9]+" "$out" | head -40
		failed+=("$v")
	fi
	rm -f "$out"
	docker rm -f "$name" >/dev/null 2>&1 || true
done

if [ ${#failed[@]} -gt 0 ]; then
	echo "FAILED on PostgreSQL: ${failed[*]}"
	exit 1
fi
echo "All passed on PostgreSQL: ${versions[*]}"
