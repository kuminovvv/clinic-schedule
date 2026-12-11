#!/bin/sh
# Fail closed even if image defaults are overridden by Compose or an operator.
# This binary must never start in a migration/seed/write-capable mode.
set -eu

if [ "${CLINIC_PREVIEW_ONLY_SERVER:-}" != "1" ] ||
   [ "${CLINIC_COURSE_PREVIEW_OPTIMIZER:-}" != "adaptive-cp-sat" ]; then
    echo "CP-SAT preview image refuses write-capable startup; configure preview-only mode." >&2
    exit 78
fi
if [ -z "${DATABASE_URL:-}" ]; then
    echo "CP-SAT preview image requires an independently provisioned SELECT-only DATABASE_URL." >&2
    exit 78
fi
if [ -z "${CLINIC_SHADOW_AUTH_FILE:-}" ] ||
   [ ! -f "$CLINIC_SHADOW_AUTH_FILE" ] ||
   [ ! -r "$CLINIC_SHADOW_AUTH_FILE" ] ||
   [ ! -s "$CLINIC_SHADOW_AUTH_FILE" ]; then
    echo "CP-SAT preview image requires an accessible nonempty shadow auth secret file." >&2
    exit 78
fi
if [ -n "${CLINIC_COURSE_OPTIMIZER:-}" ]; then
    echo "CLINIC_COURSE_OPTIMIZER is obsolete; scheduler selection is not supported." >&2
    exit 78
fi

exec /app/clinic-api
