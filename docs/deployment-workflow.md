# GitHub tag release workflow

The production release workflow is in `.github/workflows/deploy.yml`.

1. Push a **stable SemVer tag** such as `v1.0.0` pointing to a commit on `main`. Only a tag push triggers a production release; branch pushes do not.
2. GitHub Actions validates the tag and its ancestry. The backend job applies every SQL migration to disposable PostgreSQL, runs the Go test suite, `go vet`, builds the API binary and checks the rollback guard. The ordinary production backend uses the Fast Go scheduler unconditionally; there is no environment-variable scheduler selector. The frontend job installs from the frozen lockfile, runs `pnpm audit --prod`, Next type generation, TypeScript, ESLint, API error-message checks, the production build and Playwright browser regressions.
3. A separate CP-SAT preview job builds `backend/Dockerfile.cpsat-preview`, checks OR-Tools imports and runs the Python CP-SAT suite plus Bounded50 comparator tests inside a read-only, network-isolated, resource-capped container. This is a release test only: the preview image is **not published or deployed** by the tag workflow. It remains separate from the ordinary Fast Go production scheduler.
4. If all checks pass, only the backend and frontend images are built for `linux/amd64` and published to `ghcr.io/kuminovvv/clinic-schedule-backend:v1.0.0` and `ghcr.io/kuminovvv/clinic-schedule-frontend:v1.0.0`. Jobs use `GITHUB_TOKEN` with `packages: write`. Already published tags are reused only when their `org.opencontainers.image.revision` OCI label matches the release commit. Only a confirmed registry `manifest not found` response permits a first push; authentication, network and other inspection errors fail closed. The workflow never knowingly overwrites an existing release image.
5. When configured, the deployment job SSHes to the VPS with its pinned host key, stages the Compose file, Caddyfile, backup script and deploy script under `/opt/clinic-schedule/.releases/v1.0.0/`, then invokes `deploy.sh v1.0.0`. The job passes its short-lived `GITHUB_TOKEN` through SSH stdin to the remote `docker login --password-stdin` and removes the temporary Docker login configuration after deployment. This permits GHCR packages to remain private.
6. The server pulls both GHCR images before downtime, stops frontend and backend, and creates a SQL backup with both writers stopped before the new backend runs migrations. It keeps its existing private `/opt/clinic-schedule/.env`, updates only `IMAGE_TAG`, and starts services using `docker compose up --wait`. On an unsuccessful upgrade, the script stops both application services before restoring the previous configuration and restarting the previous release. No step removes Docker volumes.

## Configure GitHub

Set the following **GitHub Actions environment secrets** for environment `production` (repository-level secrets are also supported):

| Secret | Value |
| --- | --- |
| `DEPLOY_HOST` | VPS public DNS name or address |
| `DEPLOY_USER` | Unix user that owns `/opt/clinic-schedule` and can use Docker Compose |
| `DEPLOY_SSH_KEY` | Private SSH key paired with the VPS deploy user's authorized public key |
| `DEPLOY_KNOWN_HOSTS` | Verified server SSH host key line (obtain its fingerprint via a trusted channel before adding; hashed known_hosts lines are supported) |

The workflow does not read or transmit the VPS `.env` or its database password. Configure that file directly on the server. See `docs/DEPLOYMENT.md` for initial VPS setup, HTTPS, credentials, and DNS.

All four SSH secrets must be configured before a tag release if the VPS should be updated. If any are missing, the image publication job can complete, but the deployment job fails with an explicit configuration error; the application is **not deployed**. The deployment job may also be gated by environment protection rules. The deploy job uses its short-lived `GITHUB_TOKEN` with `packages: read` to pull private GHCR packages. Manual rollbacks require the images to remain cached locally, or temporary GHCR read credentials if they must be pulled again.

## Manual rollback

Releases remain staged on the VPS for later rollback. To restore a previous published tag:

```bash
bash /opt/clinic-schedule/.releases/v1.0.0/deploy.sh v1.0.0
```

Do not re-point an existing Git tag; make a new release tag for code changes. A deployment rollback only changes containers and configuration. Database migrations that already ran are **not** reversed. Keep external database backups before schema-changing releases.

### Compatibility boundary: migrations 018, 019, 022 and 026

Migration 018 adds optional procedures and appointment classification; migration 019 adds alternative prerequisites without changing existing single prerequisites. Migration 026 adds explicitly classified additional course sessions outside treatment dates. Older backends cannot preserve these semantics. Once optional flags, alternatives, or additional sessions are used, do **not** run an older release script or start a backend without support for these features. Roll forward with a compatible build instead. The new deploy script refuses automatic rollback whenever optional flags, alternatives, or `is_additional=true` appointments exist (or the database/writer check fails), does not restart the old writers and retains the configuration backup. This is intentionally conservative even when the previous version might support some of these features.

Migration 022 replaces date-based plan/course keys with UUID keys and removes
date uniqueness so multiple plans can share a date. The previous backend still
uses `ON CONFLICT(schedule_date)` and `ON CONFLICT(schedule_date, patient_number)`;
it cannot safely write to the post-022 schema. The deploy script therefore
blocks automatic rollback as soon as migration 022 is recorded. Recovery requires
a full database backup from before 022 together with its matching application,
or a forward deployment of a UUID-compatible backend. Reverting only the image
is not a safe rollback.

Migration 025 introduces a single active workspace. Before changing deployment
configuration, `deploy.sh` checks that the existing database has at most one
plan or exactly one preselected `is_active` plan. If several plans exist without
one explicit active selection, deployment stops before pulling images or
changing `.env`. See `docs/COURSE_IDENTITY_REDESIGN.md` for the read-only review
query and the operator's explicit SQL selection procedure.

Before any manual downgrade, stop frontend and backend and check the database using the active Compose configuration:

```sql
SELECT NOT EXISTS (
  SELECT 1 FROM day_plan_items i
  WHERE COALESCE(jsonb_array_length(to_jsonb(i)->'prerequisite_alternative_ids'),0)>0
) AND NOT EXISTS (
  SELECT 1 FROM procedures p WHERE to_jsonb(p)->>'is_optional'='true'
) AND NOT EXISTS (
  SELECT 1 FROM appointments a WHERE to_jsonb(a)->>'is_optional'='true'
) AND NOT EXISTS (
  SELECT 1 FROM appointments a WHERE to_jsonb(a)->>'is_additional'='true'
);
```

Only a successful `t` result permits consideration of a backend predating these features. A false result or a failed check prohibits that downgrade. A database restore is a separate, explicitly authorized recovery operation and can discard subsequent writes. Do not drop columns, convert alternatives to single prerequisites, or restore over a live database automatically.

### Migration 020 — SCHED-04 manual-placement drafts (separate branch)

Migration 020 belongs to the separate `feat/manual-session-placement` branch and the SCHED-04 manual-placement feature. That feature has not been merged into `main`; the current Fast Go/CP-SAT release deliberately does not include migration 020 or its draft API. Do not copy the migration into this release or merge the SCHED-04 feature as part of this work.

The existing local `clinic_schedule` database already has `020_schedule_drafts.sql` recorded as applied. Its `schedule_drafts` table currently contains zero rows. The current release branch deliberately omits migration 020 and all draft API/UI, but includes migrations 021–026. The backend migration runner applies migration files present in the release and leaves unknown, already-applied migration records and their schema objects untouched. Consequently, this database can retain the empty table, while a fresh database created from this release receives migrations 001–019 and 021–026. Migration 022 conditionally migrates `schedule_drafts` to `plan_id` only if the table already exists; it does not create the table. Do not drop the table or delete its migration record to make the two schemas look identical.

The table has `ON DELETE CASCADE` to `day_plans`. A database with saved draft rows is not compatible with this release: the current backend cannot resume or publish those drafts, and course deletion can cascade-delete them. Preserve the drafts and use a compatible SCHED-04 build or resolve them only with explicit approval. Before making a backup or running migrations, the deployment script stops both writers and refuses the upgrade if the table contains rows or its state cannot be checked; it restores the previous configuration and restarts the previous release. The automatic rollback guard applies the same empty-or-absent check and preserves the configuration backup if drafts exist or the check fails.

### Migration 026 — additional course sessions

Migration 026 adds `appointments.is_additional`. Such a booking remains linked to its original plan and course but is not part of the course's planned procedure counts or treatment-date range. A backend predating migration 026 does not understand this marker and may reject the schedule or treat the additional booking as an ordinary planned session. The automatic rollback guard therefore blocks restarting an older backend whenever any appointment has `is_additional=true`; use a compatible forward release instead.

GHCR tags are treated as write-once by this pipeline. They are not inherently content-addressed or protected against changes made outside this workflow. For stronger guarantees, configure GitHub tag rulesets and GHCR package access restrictions.
