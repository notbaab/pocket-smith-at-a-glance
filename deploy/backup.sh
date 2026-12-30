#!/bin/sh
set -eu

root=${1:-/opt/psdash}
keep_days=30
database="$root/data/psdash.db"
backup="$root/backups/psdash-$(date +%F).db"
partial="$backup.partial"

if [ ! -s "$database" ]; then
	echo "no database at $database" >&2
	exit 1
fi

rm -f "$partial" "$partial-wal" "$partial-shm"
sqlite3 -cmd ".timeout 10000" "$database" ".backup '$partial'"
sqlite3 "$partial" 'PRAGMA journal_mode = DELETE' >/dev/null

if [ "$(sqlite3 "$partial" 'PRAGMA integrity_check')" != ok ]; then
	echo "backup failed its integrity check: $partial" >&2
	exit 1
fi

mv "$partial" "$backup"
rm -f "$partial-wal" "$partial-shm"
find "$root/backups" -name 'psdash-*.db' -mtime "+$keep_days" -delete
echo "backed up to $backup"
