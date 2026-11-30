#!/bin/sh
# Nightly SQLite backup. Usage: backup.sh /path/to/wobin.db /path/to/backups [keep]
# Cron (as root, the docker-compose layout): 
#   30 2 * * * /opt/wobin/deploy/backup.sh /opt/wobin/data/wobin.db /opt/wobin/backups 14
set -eu

DB="${1:?usage: backup.sh <db-file> <backup-dir> [keep-days]}"
DIR="${2:?usage: backup.sh <db-file> <backup-dir> [keep-days]}"
KEEP="${3:-14}"

mkdir -p "$DIR"
STAMP="$(date +%F-%H%M%S)"
sqlite3 "$DB" ".backup '$DIR/wobin-$STAMP.db'"
chmod 600 "$DIR/wobin-$STAMP.db"
find "$DIR" -name 'wobin-*.db' -mtime "+$KEEP" -delete
echo "backup written: $DIR/wobin-$STAMP.db"
