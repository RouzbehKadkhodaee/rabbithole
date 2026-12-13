#!/usr/bin/env bash
set -euo pipefail

# Companion to backup.sh for R2-configured installations: published media
# lives in the R2 bucket, not in DATA_DIR, so mysqldump + DATA_DIR archives
# alone would miss it. This script syncs the bucket into a timestamped
# backup directory using rclone.
#
# Requires: rclone (https://rclone.org) with the same S3 credentials as
# the blog's .env (R2_* variables). Reads them from .env if present.
#
# Usage: ./scripts/backup-r2.sh [backup_dir]
#
# Also recommended (Cloudflare dashboard → R2 → bucket → Settings):
# enable bucket versioning so deleted/overwritten objects stay recoverable.

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
if [[ -f "$ROOT_DIR/.env" ]]; then
  set -a
  # shellcheck disable=SC1091
  source "$ROOT_DIR/.env"
  set +a
fi

BACKUP_DIR="${1:-${BACKUP_DIR:-$ROOT_DIR/backups}}"
KEEP_DAYS="${KEEP_DAYS:-14}"
STAMP="$(date -u +%Y%m%d-%H%M%S)"
DEST="$BACKUP_DIR/$STAMP/r2"

if ! command -v rclone >/dev/null 2>&1; then
  echo "rclone is not installed — see https://rclone.org/install/" >&2
  exit 1
fi

: "${R2_BUCKET:?R2_BUCKET is not set — this script is only for R2 installations}"
: "${R2_ACCESS_KEY_ID:?R2_ACCESS_KEY_ID is not set}"
: "${R2_SECRET_ACCESS_KEY:?R2_SECRET_ACCESS_KEY is not set}"

ACCOUNT_ID="${R2_ACCOUNT_ID:?R2_ACCOUNT_ID is not set}"
ENDPOINT="${R2_ENDPOINT:-$ACCOUNT_ID.r2.cloudflarestorage.com}"

mkdir -p "$DEST"

rclone sync "r2:$R2_BUCKET" "$DEST" \
  --s3-provider Cloudflare \
  --s3-endpoint "$ENDPOINT" \
  --s3-access-key-id "$R2_ACCESS_KEY_ID" \
  --s3-secret-access-key "$R2_SECRET_ACCESS_KEY" \
  --s3-force-path-style \
  --fast-list \
  --progress

echo "R2 media backed up to $DEST"

# Prune old backups, same retention policy as backup.sh.
find "$BACKUP_DIR" -maxdepth 1 -type d -name '[0-9]*' -mtime "+$KEEP_DAYS" -exec rm -rf {} + 2>/dev/null || true