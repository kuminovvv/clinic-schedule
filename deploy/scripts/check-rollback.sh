#!/usr/bin/env bash
# Exercise the real EXIT handler with fake Compose and disposable config files.
# Never runs the deployment entry point or touches a real database.
set -Eeuo pipefail
cd "$(dirname "$0")"
bash -n deploy.sh
source <(awk '/^restore_previous_configuration\(\) \{/ { capture=1 } capture { print } capture && /^}/ { exit }' deploy.sh)
source <(awk '/^active_workspace_migration_ready\(\) \{/ { capture=1 } capture { print } capture && /^}/ { exit }' deploy.sh)
source <(awk '/^uuid_identity_rollback_safe\(\) \{/ { capture=1 } capture { print } capture && /^}/ { exit }' deploy.sh)
source <(awk '/^schedule_drafts_empty_or_absent\(\) \{/ { capture=1 } capture { print } capture && /^}/ { exit }' deploy.sh)
source <(awk '/^prepare_release_configuration\(\) \{/ { capture=1 } capture { print } capture && /^}/ { exit }' deploy.sh)
source <(awk '/^finish\(\) \{/ { capture=1 } capture && /^trap / { exit } capture { print }' deploy.sh)
declare -F finish >/dev/null
root="$(mktemp -d)"
trap 'rm -rf -- "$root"' EXIT

check_case() {
  local mode="$1" expected="$2" result=0
  local dir="$root/$mode"
  mkdir -p "$dir/backup" "$dir/deploy"
  printf 'old\n' > "$dir/backup/.env"
  printf 'old\n' > "$dir/backup/docker-compose.prod.yml"
  printf 'new\n' > "$dir/.env"
  printf 'new\n' > "$dir/docker-compose.prod.yml"
  (
    APP_DIR="$dir"
    ENV_FILE="$dir/.env"
    COMPOSE_FILE="$dir/docker-compose.prod.yml"
    CADDY_FILE="$dir/deploy/Caddyfile"
    backup_dir="$dir/backup"
    docker_config_dir=""
    RELEASE_TAG="test"
    changed=true
    had_compose=true
    had_caddy=false
    had_backup_script=false
    compose() {
      case "$1" in
        stop) [[ "$mode" != stop_failed ]] ;;
        exec)
          if [[ "${*: -1}" == *"022_course_identity_primary_keys.sql"* ]]; then
            case "$mode" in
              uuid_cutover) echo blocked ;;
              uuid_check_failed) return 1 ;;
              *) echo safe ;;
            esac
            return
          fi
          if [[ "${*: -1}" == *"to_regclass"* ]]; then
            case "$mode" in
              pre_drafts) echo f ;;
              draft_check_failed) return 1 ;;
              *) echo t ;;
            esac
            return
          fi
          if [[ "${*: -1}" == *"FROM schedule_drafts"* ]]; then
            case "$mode" in
              draft) echo f ;;
              draft_rows_failed) return 1 ;;
              *) echo t ;;
            esac
            return
          fi
          case "$mode" in
            safe|uuid_cutover|uuid_check_failed|pre_drafts|draft|draft_check_failed|draft_rows_failed) echo t ;;
            alternatives|optional|additional) echo f ;;
            db_failed) return 1 ;;
            *) return 1 ;;
          esac ;;
        pull|up) echo "$1" >> "$dir/restarted" ;;
        *) return 1 ;;
      esac
    }
    finish 1
  ) || result=$?
  [[ "$result" == 1 ]]
  if [[ "$expected" == restored ]]; then
    [[ "$(cat "$dir/.env")" == old && -f "$dir/restarted" && ! -d "$dir/backup" ]]
  else
    [[ "$(cat "$dir/.env")" == new && ! -e "$dir/restarted" && -d "$dir/backup" ]]
  fi
  echo "PASS: rollback $mode"
}

check_case safe restored
check_case uuid_cutover blocked
check_case uuid_check_failed blocked
check_case pre_drafts restored
check_case draft blocked
check_case draft_check_failed blocked
check_case draft_rows_failed blocked
check_case alternatives blocked
check_case optional blocked
check_case additional blocked
check_case db_failed blocked
check_case stop_failed blocked

check_workspace_preflight() {
  local mode="$1" expected="$2" result=0
  (
    compose() {
      [[ "$1" == exec ]] || return 1
      case "$mode" in
        single|selected) echo safe ;;
        multiple|multiple_active) echo needs-selection ;;
        query_failed) return 1 ;;
      esac
    }
    active_workspace_migration_ready
  ) >/dev/null 2>&1 || result=$?
  if [[ "$expected" == safe ]]; then
    [[ "$result" == 0 ]]
  else
    [[ "$result" -ne 0 ]]
  fi
  echo "PASS: active workspace preflight $mode"
}

check_workspace_preflight single safe
check_workspace_preflight selected safe
check_workspace_preflight multiple blocked
check_workspace_preflight multiple_active blocked
check_workspace_preflight query_failed blocked

# A registry/disk/config failure during staging must leave the running release
# untouched, including UUID-era installations where downgrade is prohibited.
check_staged_release() {
  local mode="$1" result=0 dir="$root/staged-$1"
  mkdir -p "$dir/release" "$dir/deploy" "$dir/backup"
  printf 'IMAGE_TAG=v1.4.0\nBASIC_AUTH_HASH=example\n' > "$dir/.env"
  printf 'old compose\n' > "$dir/docker-compose.prod.yml"
  printf 'old caddy\n' > "$dir/deploy/Caddyfile"
  printf 'old backup\n' > "$dir/deploy/backup.sh"
  printf 'new compose\n' > "$dir/release/docker-compose.prod.yml"
  printf 'new caddy\n' > "$dir/release/Caddyfile"
  printf 'new backup\n' > "$dir/release/backup.sh"
  (
    APP_DIR="$dir"
    RELEASE_DIR="$dir/release"
    ENV_FILE="$dir/.env"
    COMPOSE_FILE="$dir/docker-compose.prod.yml"
    CADDY_FILE="$dir/deploy/Caddyfile"
    RELEASE_TAG=v1.5.0
    backup_dir="$dir/backup"
    docker_config_dir=""
    next_env=""
    changed=false
    had_compose=true
    had_caddy=true
    had_backup_script=true
    docker() {
      [[ "$1" == compose && "$2" == --project-directory && "$3" == "$APP_DIR" && "$4" == --env-file && "$5" == "$next_env" && "$6" == -f && "$7" == "$RELEASE_DIR/docker-compose.prod.yml" ]] || return 1
      grep -qx 'IMAGE_TAG=v1.5.0' "$next_env" || return 1
      grep -qx 'IMAGE_TAG=v1.4.0' "$ENV_FILE" || return 1
      case "$8" in
        config) echo config >> "$dir/actions"; [[ "$mode" != config_failed ]] ;;
        pull) echo pull >> "$dir/actions"; [[ "$mode" != pull_failed ]] ;;
        *) return 1 ;;
      esac
    }
    compose() { echo "$*" >> "$dir/unexpected-live-action"; return 1; }
    prepare_release_configuration || finish 1
    [[ "$changed" == true ]]
    finish 0
  ) || result=$?
  [[ ! -e "$dir/unexpected-live-action" ]]
  [[ ! -d "$dir/backup" ]]
  [[ -z "$(find "$dir" -maxdepth 1 -name '.env.next.*' -print)" ]]
  if [[ "$mode" == success ]]; then
    [[ "$result" == 0 ]]
    grep -qx 'IMAGE_TAG=v1.5.0' "$dir/.env"
    grep -qx 'BASIC_AUTH_HASH=example' "$dir/.env"
    [[ "$(cat "$dir/docker-compose.prod.yml")" == 'new compose' ]]
    [[ "$(cat "$dir/deploy/Caddyfile")" == 'new caddy' ]]
    [[ "$(cat "$dir/deploy/backup.sh")" == 'new backup' ]]
  else
    [[ "$result" == 1 ]]
    grep -qx 'IMAGE_TAG=v1.4.0' "$dir/.env"
    [[ "$(cat "$dir/docker-compose.prod.yml")" == 'old compose' ]]
    [[ "$(cat "$dir/deploy/Caddyfile")" == 'old caddy' ]]
    [[ "$(cat "$dir/deploy/backup.sh")" == 'old backup' ]]
  fi
  if [[ "$mode" == config_failed ]]; then
    [[ "$(cat "$dir/actions")" == config ]]
  else
    [[ "$(cat "$dir/actions")" == $'config\npull' ]]
  fi
  echo "PASS: staged release $mode"
}

check_staged_release config_failed
check_staged_release pull_failed
check_staged_release success
