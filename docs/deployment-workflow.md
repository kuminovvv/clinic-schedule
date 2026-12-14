# GitHub tag release workflow

The production release workflow is in `.github/workflows/deploy.yml`.

1. Push a **stable SemVer tag** such as `v1.0.0` pointing to a commit on `main`. Only a tag push triggers a production release; branch pushes do not.
2. GitHub Actions validates the tag and its ancestry. The backend job applies every SQL migration to disposable PostgreSQL, runs the Go test suite, the real writable-API hybrid integration test with pinned OR-Tools, `go vet`, builds the API binary and checks the rollback guard. The frontend job installs from the frozen lockfile, runs `pnpm audit --prod`, Next type generation, TypeScript, ESLint, API error-message checks, the production build and Playwright browser regressions.
3. The production backend image includes Go, Python 3.11 and OR-Tools 9.15.6755; the release workflow tests its actual HTTP API against a disposable database before publication. A separate CP-SAT preview job builds `backend/Dockerfile.cpsat-preview`, checks OR-Tools imports and runs the Python CP-SAT suite plus Bounded50 comparator tests inside a read-only, network-isolated, resource-capped container. The shadow preview image is **not published or deployed** by the tag workflow.
4. If all checks pass, only the backend and frontend images are built for `linux/amd64` and published to `ghcr.io/kuminovvv/clinic-schedule-backend:v1.0.0` and `ghcr.io/kuminovvv/clinic-schedule-frontend:v1.0.0`. Jobs use `GITHUB_TOKEN` with `packages: write`. Already published tags are reused only when their `org.opencontainers.image.revision` OCI label matches the release commit. Only a confirmed registry `manifest not found` response permits a first push; authentication, network and other inspection errors fail closed. The workflow never knowingly overwrites an existing release image.
5. When configured, the deployment job SSHes to the VPS with its pinned host key, stages the Compose file, Caddyfile, backup script and deploy script under `/opt/clinic-schedule/.releases/v1.0.0/`, then invokes `deploy.sh v1.0.0`. The job passes its short-lived `GITHUB_TOKEN` through SSH stdin to the remote `docker login --password-stdin` and removes the temporary Docker login configuration after deployment. This permits GHCR packages to remain private.
6. The server validates the staged Compose file and pulls both GHCR images with a staged `.env` before changing the active configuration or stopping writers. A validation or image-pull failure leaves the existing release running; it does not enter the downgrade/rollback path. After a successful pull, the script installs the new configuration (preserving private `.env` values except `IMAGE_TAG`), stops frontend and backend, and creates a SQL backup with both writers stopped before the new backend runs migrations. It starts services using `docker compose up --wait`. Failures after the configuration switch enter the existing guarded rollback path; rollback can intentionally leave writers stopped if a safe downgrade cannot be established. No step removes Docker volumes.

## Configure GitHub

### Hybrid scheduling (v1.5 release candidate)

Production Compose selects `CLINIC_SCHEDULE_OPTIMIZER=adaptive-cp-sat` by default. The operator may explicitly set `CLINIC_SCHEDULE_OPTIMIZER=fast` in the private VPS `.env` and recreate only the backend using the same release image. Do not change the published v1.4.0 tag. Both modes keep the ordinary API, migration runner, validation and transactional writes. Shadow-only startup and access restrictions remain separate and unchanged.

The adaptive optimizer has a 20-second search budget and admits one optimization at a time per backend process. Startup fails if the required hybrid runtime cannot import; failed CP-SAT attempts with no accepted solver response are not silently substituted with Fast Go. Successful responses expose `optimizerMode` and `optimizerOutcome` (`go-incumbent` or `cp-sat-evaluated`); aggregate counts and timing are logged without patient identifiers. A valid Go incumbent is part of the hybrid algorithm, not an operator mode switch. Existing incomplete-result and protected-session conflict rules still prohibit unsafe writes.

Both generation and supplement keep `snapshotToken` as an opaque API field. The server retains the exact validated preview in process memory (10 minutes, at most 16 tickets and 16 MiB combined); the ticket binds the input snapshot, operation and manual selection. Apply rechecks the current snapshot and final constraints inside the existing transaction without rerunning the optimizer, and consumes a successful ticket. Expiry, eviction, restart or changed data require a fresh preview. No draft table or new migration is needed. Do not run multiple backend replicas behind a load balancer without a shared confirmation-ticket design.

Production Compose defaults to a 3 CPU / 768 MiB backend limit with no additional swap allowance (`memswap_limit` equals `mem_limit`). These defaults supersede the earlier 4 CPU / 1024 MiB profile for the measured small VPS: 4 vCPU, 1898 MiB RAM, no swap, root filesystem 19 GiB (14 GiB available), 1244 MiB available RAM on 2026-12-14 with v1.4.0 running. Existing `.env` overrides take precedence; on this host they must not exceed the tested backend defaults without a new assessment. The isolated capacity exercise used all four application services, the production API through Caddy/Next.js, concurrent read requests and backup, and a stop/backup/restore/recreate sequence; see `HYBRID_V15_VERIFICATION.md`. The other services' test quotas are not new production caps. The optimizer budget remains 20 seconds and HTTP write timeout 30 seconds (read timeout 10 seconds); Next.js forwarding and Caddy impose no shorter response deadline in the checked configuration. Validate actual API response times through the deployed stack and do not lengthen the search budget without reviewing the end-to-end timeout.

Before an authorized release, refresh the existing resource checks. Allow for both old and new image layers, Docker extraction overhead, retained backups, the database and an uncompressed SQL dump **plus** its compressed copy during backup. Local candidate image sizes were about 562 MB backend and 323 MB frontend; those are not a registry pull-size guarantee. The 14 GiB free-space snapshot is encouraging but does not measure the actual database/dump size or future image extraction needs. Schedule the maintenance window outside the daily backup, verify the current backup size and off-host retention, and stop on insufficient headroom; do not delete volumes or automatically prune rollback images. The staged image-pull failure guard prevents unnecessary downtime if the registry or disk rejects the pull.

**Release scope must be chosen explicitly.** A synthetic-only demonstration/test instance may use the hybrid mode after operator confirmation that it contains no real patient data, that access and retention are controlled, and that the capacity/rollback checks are accepted. This does not authorize clinical use. For any real patient data or treatment decisions, the privacy, access-control, clinical and operational gates in `CP_SAT_APPROVAL_CHECKLIST.md` remain pending; shared Basic Auth is not individual clinical authorization. Keep `CLINIC_SCHEDULE_OPTIMIZER=fast` if hybrid activation has not been approved, but do not treat Fast Go as a bypass of patient-data requirements. No merge, release tag or production deployment is authorized by a passing test alone.

For an explicitly authorized Fast Go recovery in the same release, edit the operator setting above, then from `/opt/clinic-schedule` run `docker compose --env-file .env -f docker-compose.prod.yml up -d --no-deps --force-recreate backend`. Verify health and the startup mode log. Open a fresh preview; previous tickets expire on restart. This does not roll back database schema or restore old images.

Before release, use an already verified SSH host and authorized account (never disable host-key checking) to check resources and the current release without changing data:

```sh
cd /opt/clinic-schedule
nproc
free -m
df -h /
docker compose --env-file .env -f docker-compose.prod.yml ps
docker stats --no-stream --format '{{.Name}} {{.CPUPerc}} {{.MemUsage}}' $(docker compose --env-file .env -f docker-compose.prod.yml ps -q)
```

Check the current backend's read-only `/healthz` endpoint from its own container, frontend `/schedule` and HTTPS authentication at the verified public domain. Do not output `.env`, credentials or patient records. Confirm resource headroom during normal usage, a recoverable backup and approved rollback procedure. No new migrations are introduced by v1.5; the same-image `fast` switch is the preferred first recovery action, not a schema downgrade. Automatic rollback remains conservatively guarded by the existing UUID/optional/additional/drafts checks. Any restoration of data or older image requires explicit operator approval and compatibility verification; no automatic tag rewriting or database restore is allowed.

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
