#!/usr/bin/env bash
# Stage 5B local/test Postgres backup. Production storage, encryption, off-site copies
# and restore approval are open owner gates. The DSN is read from an environment
# variable (or a private libpq service entry) and is never echoed. When the owner sets
# INSTEADLY_BACKUP_MARKER_FILE, a UTC success marker (mode 0644, non-secret timestamp)
# is written only after a completed dump so monitoring/readiness can observe backup age.
# The marker's parent directory must be searchable by the service user.
set -euo pipefail

usage() {
  echo "usage: pg-backup.sh --file <dump-path> [--dsn-env <VAR>] [--service <pg-service>]" >&2
}

file=""
dsn_env="INSTEADLY_PG_BACKUP_DSN"
service=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --file) file="${2:-}"; shift 2 ;;
    --dsn-env) dsn_env="${2:-}"; shift 2 ;;
    --service) service="${2:-}"; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) echo "pg-backup: unknown argument" >&2; usage; exit 2 ;;
  esac
done

if [ -z "$file" ]; then
  echo "pg-backup: --file is required" >&2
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
  # Private libpq service entry supplied by the owner/ops; no credential in argv.
  dbname_args=(--dbname="service=$service")
else
  if [ -z "$dsn_env" ]; then
    echo "pg-backup: --dsn-env must name an environment variable" >&2
    exit 2
  fi
  if [ -z "${!dsn_env:-}" ]; then
    echo "pg-backup: environment variable $dsn_env is not set" >&2
    exit 2
  fi
  # Pass the parsed connection fields via libpq PG* environment variables so the DSN
  # never appears in argv or shell history.
  parse_dsn_env "$dsn_env"
  dbname_args=(--dbname="$PGDATABASE")
fi

if ! command -v pg_dump >/dev/null 2>&1; then
  echo "pg-backup: pg_dump is not installed" >&2
  exit 3
fi

umask 077
if ! pg_dump --format=custom --no-owner --no-privileges --file="$file" ${dbname_args[@]+"${dbname_args[@]}"}; then
  echo "pg-backup: dump failed" >&2
  exit 1
fi
write_marker() {
  local marker="$1"
  if [ -z "$marker" ]; then
    return 0
  fi
  local tmp="${marker}.tmp.$$"
  if ! (umask 077; printf '%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" > "$tmp"); then
    echo "pg-backup: could not write backup marker" >&2
    return 1
  fi
  # The marker is a non-secret UTC timestamp and must be readable by the service
  # user (for example insteadly) even when a root backup timer writes it.
  if ! chmod 0644 "$tmp"; then
    rm -f "$tmp"
    echo "pg-backup: could not make backup marker readable" >&2
    return 1
  fi
  if ! mv "$tmp" "$marker"; then
    rm -f "$tmp"
    echo "pg-backup: could not place backup marker" >&2
    return 1
  fi
}
if ! write_marker "${INSTEADLY_BACKUP_MARKER_FILE:-}"; then
  exit 1
fi
echo "pg-backup: backup complete"
