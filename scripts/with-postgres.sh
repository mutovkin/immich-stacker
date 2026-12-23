#!/bin/sh
# Runs a command with TEST_DATABASE_URL set to a temporary PostgreSQL server, which is removed
# afterwards. Needs the PostgreSQL programs, but no running server.
set -eu

for folder in "${POSTGRES_BIN:-}" "$(dirname "$(command -v initdb || true)")" \
  /opt/homebrew/opt/postgresql@*/bin /usr/local/opt/postgresql@*/bin /usr/lib/postgresql/*/bin; do
  if [ -x "$folder/initdb" ]; then bin=$folder; fi
done
if [ -z "${bin:-}" ]; then
  echo "PostgreSQL is not installed; set POSTGRES_BIN to the folder with initdb" >&2
  exit 1
fi

data=$(mktemp -d)
trap '"$bin/pg_ctl" -D "$data/db" -m immediate stop >/dev/null 2>&1 || true; rm -rf "$data"' EXIT
trap 'exit 1' INT TERM
"$bin/initdb" -D "$data/db" -U postgres -A trust --no-sync >"$data/log" 2>&1 || { cat "$data/log" >&2; exit 1; }
"$bin/pg_ctl" -D "$data/db" -l "$data/log" -w \
  -o "-c listen_addresses='' -c unix_socket_directories='$data' -c fsync=off" start >/dev/null \
  || { cat "$data/log" >&2; exit 1; }

TEST_DATABASE_URL="host=$data user=postgres dbname=postgres" "$@"
