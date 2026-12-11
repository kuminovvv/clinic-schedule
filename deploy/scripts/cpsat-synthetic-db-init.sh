#!/bin/sh
# Disposable synthetic staging database ONLY; no real records.
set -eu
if [ "${POSTGRES_DB:-}" != "clinic_cpsat_synthetic" ] ||
   [ "${POSTGRES_USER:-}" != "synthetic_fixture_owner" ]; then
    echo "REFUSING non-synthetic database initialization" >&2
    exit 78
fi
for f in /synthetic-migrations/[0-9][0-9][0-9]_*.sql; do
    [ -f "$f" ] || { echo "Missing synthetic migrations" >&2; exit 78; }
    psql -X -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -f "$f" > /dev/null
done
psql -X -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" > /dev/null <<'SQL'
CREATE ROLE cpsat_synthetic_reader LOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION PASSWORD 'synthetic-only-disposable-reader';
REVOKE ALL ON DATABASE clinic_cpsat_synthetic FROM PUBLIC;
GRANT CONNECT ON DATABASE clinic_cpsat_synthetic TO cpsat_synthetic_reader;
GRANT USAGE ON SCHEMA public TO cpsat_synthetic_reader;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO cpsat_synthetic_reader;
SQL
echo 'SYNTHETIC_SCHEMA_AND_SELECT_ONLY_ROLE_READY'
