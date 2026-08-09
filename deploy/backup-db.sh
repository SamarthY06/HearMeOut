#!/usr/bin/env bash
# Daily Postgres backup for HearMeOut prod, with 14-day retention.
#
# Dumps the hearmeout DB from the running postgres container, gzips it into
# /root/backups, and prunes any dump older than RETENTION_DAYS. Meant to run
# from cron once a day (see the install note at the bottom).
#
# Restore a dump with:
#   gunzip -c /root/backups/hearmeout_2026-08-09_020000.sql.gz \
#     | docker exec -i hearmeout-postgres-1 psql -U hmo -d hearmeout
set -euo pipefail

BACKUP_DIR="${BACKUP_DIR:-/root/backups}"
RETENTION_DAYS="${RETENTION_DAYS:-14}"
CONTAINER="${PG_CONTAINER:-hearmeout-postgres-1}"
DB_USER="${PG_USER:-hmo}"
DB_NAME="${PG_DB:-hearmeout}"

mkdir -p "$BACKUP_DIR"
stamp="$(date +%F_%H%M%S)"
tmp="$BACKUP_DIR/.hearmeout_${stamp}.sql.gz.partial"
final="$BACKUP_DIR/hearmeout_${stamp}.sql.gz"

# Dump to a .partial file first so a crash mid-dump never leaves a truncated
# file that looks like a good backup. Rename only on full success.
if docker exec "$CONTAINER" pg_dump -U "$DB_USER" "$DB_NAME" | gzip > "$tmp"; then
  mv "$tmp" "$final"
  echo "$(date -Iseconds) backup ok: $final ($(du -h "$final" | cut -f1))"
else
  rm -f "$tmp"
  echo "$(date -Iseconds) backup FAILED" >&2
  exit 1
fi

# Retention: delete gzipped dumps older than RETENTION_DAYS. -mtime +N is
# "older than N days", so +13 keeps roughly 14 daily backups.
deleted="$(find "$BACKUP_DIR" -name 'hearmeout_*.sql.gz' -type f -mtime "+$((RETENTION_DAYS - 1))" -print -delete | wc -l | tr -d ' ')"
echo "$(date -Iseconds) pruned $deleted backup(s) older than ${RETENTION_DAYS}d; $(find "$BACKUP_DIR" -name 'hearmeout_*.sql.gz' | wc -l | tr -d ' ') remain"
