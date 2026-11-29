#!/usr/bin/env bash
set -euo pipefail

# Daily backup script for the blog database and uploaded media.
# Reads BLOG_DSN and DATA_DIR from .env (if present) or the environment.
# Usage: ./scripts/backup.sh [backup_dir]

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
if [[ -f "$ROOT_DIR/.env" ]]; then
  set -a
  # shellcheck disable=SC1091
  source "$ROOT_DIR/.env"
  set +a
fi

BACKUP_DIR="${1:-${BACKUP_DIR:-$ROOT_DIR/backups}}"
DATA_DIR="${DATA_DIR:-$ROOT_DIR/data}"
KEEP_DAYS="${KEEP_DAYS:-14}"
STAMP="$(date -u +%Y%m%d-%H%M%S)"
DEST="$BACKUP_DIR/$STAMP"

mkdir -p "$DEST"

if [[ -z "${BLOG_DSN:-}" ]]; then
  echo "BLOG_DSN is not set" >&2
  exit 1
fi

# Parse user:pass@tcp(host:port)/dbname?params or user:pass@/dbname?params
dsn_no_query="${BLOG_DSN%%\?*}"
creds_and_host="${dsn_no_query%%/*}"
dbname="${dsn_no_query#*/}"
creds="${creds_and_host%%@*}"
hostpart="${creds_and_host#*@}"

db_user="${creds%%:*}"
db_pass="${creds#*:}"
if [[ "$creds" != *:* ]]; then
  db_pass=""
fi

dump_args=(--single-transaction --quick --routines --triggers)
if [[ "$hostpart" == tcp\(*\) ]]; then
  addr="${hostpart#tcp(}"
  addr="${addr%)}"
  db_host="${addr%%:*}"
  db_port="${addr#*:}"
  dump_args+=(-h "$db_host")
  if [[ "$addr" == *:* && -n "$db_port" ]]; then
    dump_args+=(-P "$db_port")
  fi
fi

MYSQL_PWD="$db_pass" mysqldump -u "$db_user" "${dump_args[@]}" "$dbname" | gzip > "$DEST/db.sql.gz"

if [[ -d "$DATA_DIR" ]]; then
  tar -czf "$DEST/data.tar.gz" -C "$(dirname "$DATA_DIR")" "$(basename "$DATA_DIR")"
fi

find "$BACKUP_DIR" -mindepth 1 -maxdepth 1 -type d -mtime +"$KEEP_DAYS" -exec rm -rf {} +

echo "Backup written to $DEST"
