#!/usr/bin/env bash
# Stage 7E PR4 authenticated encrypted/off-site restore wrapper. It always fetches the
# encrypted artifact from the owner-supplied off-site command, authenticates it with the
# crypt command's "verify" mode (AEAD tag or MAC bound to the ciphertext), decrypts it
# into a private temporary directory and restores into a fresh empty target only. The
# owner supplies INSTEADLY_BACKUP_CRYPT_CMD / INSTEADLY_BACKUP_OFFSITE_CMD; method, key
# custody, destination and restore approval remain owner/ops gates. No DSN or key
# material is echoed or put in argv.
set -euo pipefail

usage() {
  echo "usage: pg-restore-encrypted.sh --offsite-label <label> --confirm [--dsn-env <VAR>] [--service <pg-service>]" >&2
}

label=""
dsn_env="INSTEADLY_PG_RESTORE_DSN"
service=""
confirm=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --offsite-label) label="${2:-}"; shift 2 ;;
    --dsn-env) dsn_env="${2:-}"; shift 2 ;;
    --service) service="${2:-}"; shift 2 ;;
    --confirm) confirm="yes"; shift 1 ;;
    -h|--help) usage; exit 0 ;;
    *) echo "pg-restore-encrypted: unknown argument" >&2; usage; exit 2 ;;
  esac
done

if [ -z "$label" ]; then
  echo "pg-restore-encrypted: --offsite-label is required" >&2
  exit 2
fi
if [ -z "$confirm" ]; then
  echo "pg-restore-encrypted: refusing to restore without --confirm" >&2
  exit 2
fi
crypt_cmd="${INSTEADLY_BACKUP_CRYPT_CMD:-}"
offsite_cmd="${INSTEADLY_BACKUP_OFFSITE_CMD:-}"
if [ -z "$crypt_cmd" ] || [ ! -x "$crypt_cmd" ]; then
  echo "pg-restore-encrypted: INSTEADLY_BACKUP_CRYPT_CMD must name an executable owner-supplied decryption command" >&2
  exit 2
fi
if [ -z "$offsite_cmd" ] || [ ! -x "$offsite_cmd" ]; then
  echo "pg-restore-encrypted: INSTEADLY_BACKUP_OFFSITE_CMD must name an executable owner-supplied off-site command" >&2
  exit 2
fi

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
umask 077
tmpdir="$(mktemp -d "${TMPDIR:-/tmp}/insteadly-restore.XXXXXX")"
trap 'rm -rf "$tmpdir"' EXIT

encrypted="$tmpdir/backup.dump.enc"
plain="$tmpdir/backup.dump"
if ! "$offsite_cmd" get "$label" "$encrypted"; then
  echo "pg-restore-encrypted: off-site fetch failed" >&2
  exit 1
fi
if [ ! -s "$encrypted" ]; then
  echo "pg-restore-encrypted: fetched artifact is missing or empty" >&2
  exit 1
fi
if ! "$crypt_cmd" verify "$encrypted"; then
  echo "pg-restore-encrypted: authenticated encryption verification failed; refusing to decrypt or restore" >&2
  exit 1
fi
if ! "$crypt_cmd" decrypt "$encrypted" "$plain"; then
  echo "pg-restore-encrypted: decryption failed" >&2
  exit 1
fi
if [ ! -s "$plain" ]; then
  echo "pg-restore-encrypted: decrypted backup is missing or empty" >&2
  exit 1
fi
restore_args=(--file "$plain" --confirm --require-empty)
if [ -n "$service" ]; then
  restore_args+=(--service "$service")
else
  restore_args+=(--dsn-env "$dsn_env")
fi
if ! bash "$script_dir/pg-restore.sh" "${restore_args[@]}"; then
  echo "pg-restore-encrypted: restore failed" >&2
  exit 1
fi
echo "pg-restore-encrypted: restore complete"
