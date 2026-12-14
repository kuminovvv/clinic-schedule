#!/usr/bin/env bash
# Executed on the VPS from /opt/clinic-schedule/.releases/<tag>/deploy.sh.
# Needs Docker Compose v2, flock, and a deploy user with Docker access.
set -Eeuo pipefail

APP_DIR="/opt/clinic-schedule"
RELEASE_TAG="${1:-}"
GHCR_USER="${2:-}"

if [[ ! "$RELEASE_TAG" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
  echo "Expected a stable SemVer release such as v1.0.0." >&2
  exit 2
fi
if [[ -n "$GHCR_USER" && ! "$GHCR_USER" =~ ^[a-zA-Z0-9-]+$ ]]; then
  echo "Invalid GHCR account name." >&2
  exit 2
fi

RELEASE_DIR="$APP_DIR/.releases/$RELEASE_TAG"
ENV_FILE="$APP_DIR/.env"
COMPOSE_FILE="$APP_DIR/docker-compose.prod.yml"
CADDY_FILE="$APP_DIR/deploy/Caddyfile"

if [[ ! -f "$ENV_FILE" ]]; then
  echo "Missing $ENV_FILE; bootstrap the server configuration before deploying." >&2
  exit 1
fi
for file in docker-compose.prod.yml Caddyfile backup.sh deploy.sh; do
  if [[ ! -f "$RELEASE_DIR/$file" ]]; then
    echo "Release is incomplete: $RELEASE_DIR/$file" >&2
    exit 1
  fi
done
if ! command -v docker >/dev/null || ! docker compose version >/dev/null 2>&1; then
  echo "Docker Engine and Compose v2 are required." >&2
  exit 1
fi
if ! command -v flock >/dev/null; then
  echo "flock (util-linux) is required." >&2
  exit 1
fi

umask 077
mkdir -p "$APP_DIR/deploy"
exec 9>"$APP_DIR/.deploy.lock"
flock -w 300 9 || { echo "Another deployment is still running." >&2; exit 1; }

CADDY_USERS_FILE="$APP_DIR/deploy/basic-auth-users.caddy"
if [[ -L "$CADDY_USERS_FILE" || ( -e "$CADDY_USERS_FILE" && ! -f "$CADDY_USERS_FILE" ) ]]; then
  echo "The private Caddy users file must be a regular file, not a symlink or directory." >&2
  exit 1
fi
if [[ ! -e "$CADDY_USERS_FILE" ]]; then
  : > "$CADDY_USERS_FILE"
fi
chmod 600 "$CADDY_USERS_FILE"

backup_dir=""
docker_config_dir=""
next_env=""
changed=false
had_compose=false
had_caddy=false
had_backup_script=false

compose() {
  docker compose --project-directory "$APP_DIR" --env-file "$ENV_FILE" -f "$COMPOSE_FILE" "$@"
}

restore_previous_configuration() {
  cp -p -- "$backup_dir/.env" "$ENV_FILE"
  if [[ "$had_compose" == true ]]; then
    cp -p -- "$backup_dir/docker-compose.prod.yml" "$COMPOSE_FILE"
  fi
  if [[ "$had_caddy" == true ]]; then
    cp -p -- "$backup_dir/Caddyfile" "$CADDY_FILE"
  else
    rm -f -- "$CADDY_FILE"
  fi
  if [[ "$had_backup_script" == true ]]; then
    cp -p -- "$backup_dir/backup.sh" "$APP_DIR/deploy/backup.sh"
  else
    rm -f -- "$APP_DIR/deploy/backup.sh"
  fi
}

# This release does not implement SCHED-04. Never proceed when drafts exist,
# and fail closed when their presence/absence cannot be verified.
active_workspace_migration_ready() {
  local workspace_state
  if ! workspace_state="$(compose exec -T db psql -XAt -v ON_ERROR_STOP=1 -U clinic_schedule -d clinic_schedule -c "SELECT CASE WHEN count(*) <= 1 OR count(*) FILTER (WHERE COALESCE(to_jsonb(d)->>'is_active','false')='true') = 1 THEN 'safe' ELSE 'needs-selection' END FROM day_plans d")"; then
    return 1
  fi
  [[ "$workspace_state" == safe ]]
}

uuid_identity_rollback_safe() {
  local identity_state
  if ! identity_state="$(compose exec -T db psql -XAt -v ON_ERROR_STOP=1 -U clinic_schedule -d clinic_schedule -c "SELECT CASE WHEN to_regclass('public.schema_migrations') IS NULL THEN 'unknown' WHEN EXISTS (SELECT 1 FROM schema_migrations WHERE name='022_course_identity_primary_keys.sql') THEN 'blocked' ELSE 'safe' END")"; then
    return 1
  fi
  [[ "$identity_state" == safe ]]
}

schedule_drafts_empty_or_absent() {
  local draft_table empty_drafts
  if ! draft_table="$(compose exec -T db psql -XAt -v ON_ERROR_STOP=1 -U clinic_schedule -d clinic_schedule -c "SELECT to_regclass('public.schedule_drafts') IS NOT NULL")" || [[ "$draft_table" != t && "$draft_table" != f ]]; then
    return 1
  fi
  if [[ "$draft_table" == t ]]; then
    if ! empty_drafts="$(compose exec -T db psql -XAt -v ON_ERROR_STOP=1 -U clinic_schedule -d clinic_schedule -c "SELECT NOT EXISTS (SELECT 1 FROM schedule_drafts)")" || [[ "$empty_drafts" != t ]]; then
      return 1
    fi
  fi
  return 0
}

# Validate and pull with the staged configuration before replacing the active
# files. In particular, a disk-full or registry failure must not enter the
# rollback path (which can intentionally stop incompatible writers).
prepare_release_configuration() {
  next_env="$(mktemp "$APP_DIR/.env.next.XXXXXXXX")" || return 1
  awk -v tag="$RELEASE_TAG" '
    BEGIN { seen=0 }
    /^IMAGE_TAG=/ { if (!seen) { print "IMAGE_TAG=" tag; seen=1 }; next }
    { print }
    END { if (!seen) print "IMAGE_TAG=" tag }
  ' "$ENV_FILE" > "$next_env" || return 1
  chmod --reference="$ENV_FILE" "$next_env" || return 1
  docker compose --project-directory "$APP_DIR" --env-file "$next_env" -f "$RELEASE_DIR/docker-compose.prod.yml" config --quiet || return 1
  docker compose --project-directory "$APP_DIR" --env-file "$next_env" -f "$RELEASE_DIR/docker-compose.prod.yml" pull backend frontend || return 1

  changed=true
  mv -f -- "$next_env" "$ENV_FILE" || return 1
  next_env=""
  cp -p -- "$RELEASE_DIR/docker-compose.prod.yml" "$COMPOSE_FILE" || return 1
  cp -p -- "$RELEASE_DIR/Caddyfile" "$CADDY_FILE" || return 1
  cp -p -- "$RELEASE_DIR/backup.sh" "$APP_DIR/deploy/backup.sh" || return 1
}

finish() {
  local result="$1"
  trap - EXIT
  local rollback_blocked=false

  if [[ "$result" -ne 0 && "$changed" == true ]]; then
    echo "Release $RELEASE_TAG failed. Restoring the previous configuration..." >&2
    # Stop both application versions before restoring their shared API contract.
    if [[ "$had_compose" == true ]]; then
      compose stop frontend || rollback_blocked=true
      compose stop backend || rollback_blocked=true
      # Older backends ignore alternative prerequisites, optional sessions,
      # additional course sessions and saved schedule drafts. Fail closed if
      # any feature is used or cannot be checked.
      # to_jsonb also works against pre-018/019 tables.
      local safe_to_rollback
      if [[ "$rollback_blocked" == true ]] || ! safe_to_rollback="$(compose exec -T db psql -XAt -v ON_ERROR_STOP=1 -U clinic_schedule -d clinic_schedule -c "SELECT NOT EXISTS (SELECT 1 FROM day_plan_items i WHERE COALESCE(jsonb_array_length(to_jsonb(i)->'prerequisite_alternative_ids'),0)>0) AND NOT EXISTS (SELECT 1 FROM procedures p WHERE to_jsonb(p)->>'is_optional'='true') AND NOT EXISTS (SELECT 1 FROM appointments a WHERE to_jsonb(a)->>'is_optional'='true') AND NOT EXISTS (SELECT 1 FROM appointments a WHERE to_jsonb(a)->>'is_additional'='true')")" || [[ "$safe_to_rollback" != t ]]; then
        echo "Automatic rollback blocked: optional or additional sessions, alternative prerequisites, or an unverifiable database/writer state exist. Recover with a compatible release. Configuration backup: $backup_dir" >&2
        rollback_blocked=true
      fi
      if [[ "$rollback_blocked" == false ]] && ! uuid_identity_rollback_safe; then
        echo "Automatic rollback blocked: migration 022_course_identity_primary_keys has removed date-based keys required by the previous backend. Restore a matching pre-022 database backup or deploy a UUID-compatible backend. Configuration backup: $backup_dir" >&2
        rollback_blocked=true
      fi
      if [[ "$rollback_blocked" == false ]] && ! schedule_drafts_empty_or_absent; then
        echo "Automatic rollback blocked: schedule drafts exist or could not be checked. Recover with a compatible release. Configuration backup: $backup_dir" >&2
        rollback_blocked=true
      fi
    fi
  fi

  if [[ "$result" -ne 0 && "$changed" == true && "$rollback_blocked" == false ]]; then
    restore_previous_configuration

    if [[ "$had_compose" == true ]]; then
      if ! (compose pull backend frontend && compose up -d --no-build --wait --wait-timeout 240); then
        echo "Automatic rollback could not restore healthy services. Inspect docker compose logs." >&2
      else
        echo "Previous release restored." >&2
      fi
    else
      # First installation: leave persistent volumes intact, even if startup failed.
      if [[ -f "$COMPOSE_FILE" ]]; then
        compose down || true
      fi
      rm -f -- "$COMPOSE_FILE"
    fi
    if [[ "$had_caddy" == false ]]; then
      rm -f -- "$CADDY_FILE"
    fi
  fi

  if [[ -n "$backup_dir" && "$rollback_blocked" == false ]]; then
    rm -rf -- "$backup_dir"
  fi
  if [[ -n "$docker_config_dir" ]]; then
    rm -rf -- "$docker_config_dir"
  fi
  if [[ -n "${next_env:-}" ]]; then
    rm -f -- "$next_env"
  fi
  exit "$result"
}
trap 'finish $?' EXIT

for key in POSTGRES_PASSWORD APP_DOMAIN ACME_EMAIL BASIC_AUTH_USER BASIC_AUTH_HASH; do
  if ! grep -qE "^${key}=.+" "$ENV_FILE"; then
    echo "Required value $key is missing from the VPS .env." >&2
    exit 1
  fi
done

# GitHub Actions supplies a short-lived read-only GHCR credential via SSH stdin.
# Its Docker config is private and deleted on any exit. No PAT is stored on VPS.
if [[ -n "$GHCR_USER" ]]; then
  docker_config_dir="$(mktemp -d "$APP_DIR/.ghcr-auth.XXXXXXXX")"
  chmod 700 "$docker_config_dir"
  export DOCKER_CONFIG="$docker_config_dir"
  docker login ghcr.io --username "$GHCR_USER" --password-stdin >/dev/null
fi

backup_dir="$(mktemp -d "$APP_DIR/.rollback.XXXXXXXX")"
chmod 700 "$backup_dir"
cp -p -- "$ENV_FILE" "$backup_dir/.env"
if [[ -f "$COMPOSE_FILE" ]]; then
  cp -p -- "$COMPOSE_FILE" "$backup_dir/docker-compose.prod.yml"
  had_compose=true
fi
if [[ -f "$CADDY_FILE" ]]; then
  cp -p -- "$CADDY_FILE" "$backup_dir/Caddyfile"
  had_caddy=true
fi
if [[ -f "$APP_DIR/deploy/backup.sh" ]]; then
  cp -p -- "$APP_DIR/deploy/backup.sh" "$backup_dir/backup.sh"
  had_backup_script=true
fi

# Migration 025 cannot infer which historical plan should become the single
# active workspace. Require an explicit operator choice before changing config
# or pulling a release when an existing database contains multiple plans.
if [[ "$had_compose" == true ]] && ! active_workspace_migration_ready; then
  echo "Release blocked: select exactly one day_plans.plan_id as is_active before deployment. See docs/COURSE_IDENTITY_REDESIGN.md; no application configuration has been changed." >&2
  exit 1
fi

# Keep existing secret values and file permissions. Do not source .env.
# A failed validation/pull leaves the active release unchanged.
prepare_release_configuration

# Pull before downtime; stop writers together before the backup and migrations.
# Old and new frontend/backend API contracts must never serve concurrently.
if [[ "$had_compose" == true ]]; then
  compose stop frontend
  compose stop backend
  db_id="$(compose ps --all -q db)"
  if [[ -z "$db_id" || "$(docker inspect -f '{{.State.Running}}' "$db_id")" != "true" ]]; then
    echo "Database is missing or not running; refusing to deploy." >&2
    exit 1
  fi
  if ! schedule_drafts_empty_or_absent; then
    echo "Release blocked: saved schedule drafts exist or could not be checked. Restoring the previous release before any database backup or migration." >&2
    restore_previous_configuration
    changed=false
    if ! compose up -d --no-build --wait --wait-timeout 240; then
      echo "Previous configuration was restored, but its services did not become healthy. Recovery backup retained at: $backup_dir" >&2
      backup_dir=""
    else
      echo "Previous release restarted; no database backup or migration was performed." >&2
    fi
    exit 1
  fi
  sh "$RELEASE_DIR/backup.sh"
fi

compose up -d --no-build --wait --wait-timeout 240
echo "Release $RELEASE_TAG is running and Compose health checks passed."
