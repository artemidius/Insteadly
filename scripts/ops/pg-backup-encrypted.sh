#!/usr/bin/env bash
# Stage 7E PR4 authenticated encrypted/off-site backup wrapper. The owner supplies the
# encryption and off-site commands (see INSTEADLY_BACKUP_CRYPT_CMD /
# INSTEADLY_BACKUP_OFFSITE_CMD); method, key custody, destination and final retention
# remain owner/ops gates. The crypt command must provide authenticated encryption and a
# "verify" mode that authenticates the ciphertext (AEAD tag or MAC) without writing
# plaintext; the wrapper verifies before it moves or uploads the artifact. The plain
# pg-backup.sh output exists only in a private temporary directory and is removed on
# every exit path. The DSN and any key material are never echoed or put in argv. When
# INSTEADLY_BACKUP_MARKER_FILE is set, the wrapper writes the success marker (mode 0644,
# non-secret timestamp) only after the off-site put succeeds; the inner plain backup
# never writes it. The marker's parent directory must be searchable by the service user.
set -euo pipefail

usage() {
  echo "usage: pg-backup-encrypted.sh --file <encrypted-local-path> --offsite-label <label> [--dsn-env <VAR>] [--service <pg-service>]" >&2
}

file=""
label=""
dsn_env="INSTEADLY_PG_BACKUP_DSN"
service=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --file) file="${2:-}"; shift 2 ;;
    --offsite-label) label="${2:-}"; shift 2 ;;
    --dsn-env) dsn_env="${2:-}"; shift 2 ;;
    --service) service="${2:-}"; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) echo "pg-backup-encrypted: unknown argument" >&2; usage; exit 2 ;;
  esac
done

if [ -z "$file" ]; then
  echo "pg-backup-encrypted: --file is required" >&2
  exit 2
fi
if [ -z "$label" ]; then
  echo "pg-backup-encrypted: --offsite-label is required" >&2
  exit 2
fi
crypt_cmd="${INSTEADLY_BACKUP_CRYPT_CMD:-}"
offsite_cmd="${INSTEADLY_BACKUP_OFFSITE_CMD:-}"
if [ -z "$crypt_cmd" ] || [ ! -x "$crypt_cmd" ]; then
  echo "pg-backup-encrypted: INSTEADLY_BACKUP_CRYPT_CMD must name an executable owner-supplied encryption command" >&2
  exit 2
fi
if [ -z "$offsite_cmd" ] || [ ! -x "$offsite_cmd" ]; then
  echo "pg-backup-encrypted: INSTEADLY_BACKUP_OFFSITE_CMD must name an executable owner-supplied off-site command" >&2
  exit 2
fi

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
umask 077
tmpdir="$(mktemp -d "${TMPDIR:-/tmp}/insteadly-backup.XXXXXX")"
trap 'rm -rf "$tmpdir"' EXIT

plain="$tmpdir/backup.dump"
encrypted="$tmpdir/backup.dump.enc"
backup_args=(--file "$plain")
if [ -n "$service" ]; then
  backup_args+=(--service "$service")
else
  backup_args+=(--dsn-env "$dsn_env")
fi
if ! INSTEADLY_BACKUP_MARKER_FILE= bash "$script_dir/pg-backup.sh" "${backup_args[@]}"; then
  echo "pg-backup-encrypted: plain backup failed" >&2
  exit 1
fi
if [ ! -s "$plain" ]; then
  echo "pg-backup-encrypted: plain backup is missing or empty" >&2
  exit 1
fi
if ! "$crypt_cmd" encrypt "$plain" "$encrypted"; then
  echo "pg-backup-encrypted: encryption failed" >&2
  exit 1
fi
if [ ! -s "$encrypted" ]; then
  echo "pg-backup-encrypted: encrypted backup is missing or empty" >&2
  exit 1
fi
if ! "$crypt_cmd" verify "$encrypted"; then
  echo "pg-backup-encrypted: authenticated encryption verification failed" >&2
  exit 1
fi
if ! mv "$encrypted" "$file"; then
  echo "pg-backup-encrypted: could not place the encrypted backup" >&2
  exit 1
fi
if ! "$offsite_cmd" put "$file" "$label"; then
  echo "pg-backup-encrypted: off-site copy failed" >&2
  exit 1
fi
write_marker() {
  local marker="$1"
  if [ -z "$marker" ]; then
    return 0
  fi
  local tmp="${marker}.tmp.$$"
  if ! (umask 077; printf '%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" > "$tmp"); then
    echo "pg-backup-encrypted: could not write backup marker" >&2
    return 1
  fi
  # The marker is a non-secret UTC timestamp and must be readable by the service
  # user (for example insteadly) even when a root backup timer writes it.
  if ! chmod 0644 "$tmp"; then
    rm -f "$tmp"
    echo "pg-backup-encrypted: could not make backup marker readable" >&2
    return 1
  fi
  if ! mv "$tmp" "$marker"; then
    rm -f "$tmp"
    echo "pg-backup-encrypted: could not place backup marker" >&2
    return 1
  fi
}
if ! write_marker "${INSTEADLY_BACKUP_MARKER_FILE:-}"; then
  exit 1
fi
echo "pg-backup-encrypted: encrypted backup complete; off-site copy complete"
