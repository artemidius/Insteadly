#!/usr/bin/env bash
# Stage 5B local/test Postgres restore. Restoring is destructive: a non-empty target is
# refused unless --confirm is passed explicitly; --require-empty refuses it even then.
# Production restore remains an owner gate. The DSN is read from an environment variable
# (or a private libpq service entry) and is never echoed.
set -euo pipefail

usage() {
  echo "usage: pg-restore.sh --file <dump-path> --confirm [--require-empty] [--dsn-env <VAR>] [--service <pg-service>]" >&2
}

file=""
dsn_env="INSTEADLY_PG_RESTORE_DSN"
service=""
confirm=""
require_empty=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --file) file="${2:-}"; shift 2 ;;
    --dsn-env) dsn_env="${2:-}"; shift 2 ;;
    --service) service="${2:-}"; shift 2 ;;
    --confirm) confirm="yes"; shift 1 ;;
    --require-empty) require_empty="yes"; shift 1 ;;
    -h|--help) usage; exit 0 ;;
    *) echo "pg-restore: unknown argument" >&2; usage; exit 2 ;;
  esac
done

if [ -z "$file" ] || [ ! -r "$file" ]; then
  echo "pg-restore: --file must name a readable dump" >&2
  exit 2
fi
if [ -z "$confirm" ]; then
  echo "pg-restore: refusing to restore without --confirm" >&2
  exit 2
fi


# parse_dsn_env turns the DSN in the named environment variable into libpq PG* variables
# so the connection string never appears in process arguments. A URL or key=value DSN
# is supported; values with reserved characters should use a private service entry.
parse_dsn_env() {
  local name="$1"
  local dsn="${!name}"
  case "$dsn" in
    postgres://*|postgresql://*)
      local rest="${dsn#*://}"
      local authority="${rest%%/*}"
      local dbpart="${rest#*/}"
      local creds="" hostport="$authority"
      if [[ "$authority" == *@* ]]; then
        creds="${authority%@*}"
        hostport="${authority##*@}"
      fi
      local user="$creds" pass=""
      if [[ "$creds" == *:* ]]; then
        user="${creds%%:*}"
        pass="${creds#*:}"
      fi
      local host="${hostport%%:*}" port=""
      if [[ "$hostport" == *:* ]]; then
        port="${hostport##*:}"
      fi
      local db="${dbpart%%\?*}" query=""
      if [[ "$dbpart" == *\?* ]]; then
        query="${dbpart#*\?}"
      fi
      export PGHOST="$host" PGUSER="$user" PGPASSWORD="$pass" PGDATABASE="$db"
      if [ -n "$port" ]; then export PGPORT="$port"; fi
      if [[ "$query" == *sslmode=* ]]; then
        local ssl="${query#*sslmode=}"
        ssl="${ssl%%&*}"
        export PGSSLMODE="$ssl"
      fi
      ;;
    *)
      for part in $dsn; do
        case "$part" in
          host=*) export PGHOST="${part#host=}" ;;
          port=*) export PGPORT="${part#port=}" ;;
          user=*) export PGUSER="${part#user=}" ;;
          password=*) export PGPASSWORD="${part#password=}" ;;
          dbname=*) export PGDATABASE="${part#dbname=}" ;;
          database=*) export PGDATABASE="${part#database=}" ;;
          sslmode=*) export PGSSLMODE="${part#sslmode=}" ;;
        esac
      done
      ;;
  esac
}

dbname_args=()
if [ -n "$service" ]; then
  dbname_args=(--dbname="service=$service")
else
  if [ -z "$dsn_env" ]; then
    echo "pg-restore: --dsn-env must name an environment variable" >&2
    exit 2
  fi
  if [ -z "${!dsn_env:-}" ]; then
    echo "pg-restore: environment variable $dsn_env is not set" >&2
    exit 2
  fi
  parse_dsn_env "$dsn_env"
  dbname_args=(--dbname="$PGDATABASE")
fi

if ! command -v pg_restore >/dev/null 2>&1 || ! command -v psql >/dev/null 2>&1; then
  echo "pg-restore: pg_restore and psql are required" >&2
  exit 3
fi

# Refuse a non-empty target unless it was explicitly confirmed. --confirm above is that
# explicit confirmation; this check still documents and reports the destructive case.
tables="$(psql -X -t -A -c "SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_type = 'BASE TABLE'" ${dbname_args[@]+"${dbname_args[@]}"})" || {
  echo "pg-restore: could not inspect target" >&2
  exit 1
}
extra=()
if [ "${tables:-0}" -gt 0 ]; then
  if [ -n "$require_empty" ]; then
    echo "pg-restore: target is non-empty; refusing with --require-empty" >&2
    exit 2
  fi
  echo "pg-restore: target is non-empty; --confirm accepted the destructive restore" >&2
  extra=(--clean --if-exists)
fi

if ! pg_restore --no-owner --no-privileges --exit-on-error ${extra[@]+"${extra[@]}"} ${dbname_args[@]+"${dbname_args[@]}"} "$file"; then
  echo "pg-restore: restore failed" >&2
  exit 1
fi
echo "pg-restore: restore complete"
