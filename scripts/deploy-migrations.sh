#!/usr/bin/env bash
set -euo pipefail

# Apply pending schema files (internal/schema/*.sql) to a remote database
# using a privileged MySQL user, mirroring internal/migrate. `make deploy`
# uses this because production servers keep the app's MySQL user
# least-privilege (no DDL), so the binary's -migrate cannot run there.
#
# Usage: ./scripts/deploy-migrations.sh [server] [dbname]

SERVER="${1:-uk2}"
DB="${2:-blog}"
ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"

ssh -o BatchMode=yes "$SERVER" \
  "sudo mysql -u root '$DB' -e \"CREATE TABLE IF NOT EXISTS schema_migrations (name VARCHAR(191) NOT NULL, applied DATETIME NOT NULL, PRIMARY KEY (name)) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4\""

for f in "$ROOT_DIR"/internal/schema/*.sql; do
  name="$(basename "$f")"
  applied="$(ssh -o BatchMode=yes "$SERVER" \
    "sudo mysql -N -u root '$DB' -e \"SELECT 1 FROM schema_migrations WHERE name='$name'\"" 2>/dev/null || true)"
  if [[ -n "$applied" ]]; then
    continue
  fi
  echo "applying $name to $SERVER:$DB"
  scp -q "$f" "$SERVER:/tmp/migrate-$name.sql"
  ssh -o BatchMode=yes "$SERVER" \
    "sudo mysql -u root '$DB' < /tmp/migrate-$name.sql && sudo mysql -u root '$DB' -e \"INSERT INTO schema_migrations (name, applied) VALUES ('$name', UTC_TIMESTAMP())\" && rm -f /tmp/migrate-$name.sql"
done
echo "migrations up to date"