# CP-SAT shadow/preview release candidate — operational runbook

**Status (2026-12-10): staging candidate only; NOT approved for live patient data or automated schedule writes.**

### Latest technical verification (December 10, 2026)

- Shared validation/grid helpers now live in `cpsat_validation.py`; `cpsat_fairness.py` imports that module directly. The independent exact-grid solver in `cpsat_grid_exact.py` remains an offline diagnostic for explicit tests and is excluded from the Preview runtime image. The fairness path explicitly uses the Go scheduler's workday-relative grid.
- New regression tests cover global closures with and without room labels, roomless and room-bound procedures, off-grid occupancy, a workday beginning at 08:35 with a 10-minute step, and fairness hints on that grid.
- Prior local Python verification: **137/137 CP-SAT tests and 6/6 Bounded50 comparator tests PASS** (OR-Tools 9.15.6755), with no network, a read-only root filesystem, a temporary writable `/tmp`, and the workspace mounted read-only for tests. The nine-module Preview allowlist now contains `cpsat_validation.py` instead of the offline `cpsat_grid_exact.py`; the image also excludes migrations. CI must rebuild the image and rerun the allowlist and full test suite before release.
- Go suite: **PASS** (`go test ./... -count=1`, 71.663 s); `go vet ./...` PASS. `actionlint` v1.7.7 also PASS for `.github/workflows/ci.yml` and `.github/workflows/deploy.yml`. The frozen CP-SAT and Bounded50 reference-verification suites passed in the earlier release-gate run; they were not rerun in this follow-up.
- The previously built local image `clinic-schedule-cpsat-preview:rc-local` (`sha256:754c1d35a0bebd2e67d21caaba3c193bb7aa1bb30577773006c74291e4bc061d`) is **superseded**: it predates the extracted validation module and contains the offline exact-grid solver plus migrations. The current PR replaces the solver module with `cpsat_validation.py` and excludes migrations. Do not publish or deploy the old local image; a fresh CI build is required to verify the updated artifact. No replacement local image has been built.
- Ordinary backend image `clinic-schedule-backend:smoke-20261210`: build PASS, Docker image ID `sha256:1891b03a3ac5264d3706c858d8f7fad410d143566600580df59b6e7f461d101d`; image-content check PASS (Go binary and migrations only, no Python/OR-Tools or optimizer/test data). **DB-backed HTTP smoke PASS** against the existing local non-production `clinic-schedule-db-1/clinic_schedule`: health 204; catalog/settings reads; day-plan save; Fast Go generation 1/1; appointment/report read-back; simulated DB outage returned health 503 and generation 500; recovery returned health 204. Temporary smoke records were removed and database counts/revision returned exactly to their recorded baseline; backend and DB containers were restored to stopped state. No production database was used.
- **Fresh standalone synthetic PostgreSQL + real HTTP server test: PASS.** The harness used a disposable PostgreSQL 17 container on a Docker internal network and the current `rc-local` image's real entrypoint and `main()`. The authorized runner received HTTP 200 and a schedule of **617/617**; every appointment passed the independent clinical audit. Anonymous preview returned 401, auditor preview returned 403, non-preview generation was forbidden, write routes were absent, and four SQL write/DDL probes were denied by PostgreSQL with insufficient-privilege errors. The database fingerprint remained unchanged.
- Standalone resource measurements under a 512 MiB API cap: API peak **425,291,776 bytes**, disposable DB peak **119,463,936 bytes**, OOM/OOM-kill events **0**, group wall time **30.756 s**. The temporary test auth file, database container and internal network were removed. Sanitized evidence: `docs/evidence/cpsat-preview-standalone-rc-20261210.log`.
- Production Compose, synthetic lab Compose and production-plus-shadow overlay Compose validation: **PASS** using placeholder interpolation only; no services were started by those config checks. The standalone harness separately started only its disposable test database and candidate container.
- The tag workflow still publishes only the ordinary backend/frontend images; the preview image is not automatically published, promoted or deployed. The release-readiness work is prepared on a separate branch for review; no release tag, GHCR publication or live deployment is performed by this PR. Local image tags are test artifacts, not immutable release artifacts.
- `docs/CP_SAT_RC_SOURCE_HASHES_20261210.txt` records the 494 in-scope source/test inputs, including the sanitized evidence logs. It is unsigned; use the Git commit and CI provenance for the reviewed source snapshot, not the local image tag, as the release identity.

### Verified release evidence (December 6, 2026)

- December 6 protected local RC image `clinic-schedule-cpsat-preview:rc-local` at that time: Docker local image ID `sha256:320b6468b33b8b60343d53fe039df7241baa9295ea1412ed0d12bf8a65c31a80`; Go build and OR-Tools `pip check` PASS. This image is **superseded** by the December 10 image recorded above. Neither ID is a verified registry digest; neither image was pushed.
- Docker import smoke from the built image, with no network and read-only root filesystem: **PASS**. The four entrypoint fail-closed variants and nonroot user were separately verified before this run.
- `docs/evidence/cpsat-standalone-rc-20261206-02.log`: **PASS**. Synthetic isolated PostgreSQL with a limited SELECT-only role; real image entrypoint and `main()`, HTTP 200 preview, HTTP 403 write rejection, missing write route, independent clinical audit and unchanged DB fingerprint. **Ordinary image configuration scheduled 609/617**, not a proven optimum. No cgroup OOM; peak 318,844,928 bytes at 512 MiB test cap. The same harness's test-only solver configuration yielded 617/617. The previous `..._01` run intentionally failed because the gate incorrectly required 617/617 from the ordinary image; it led to a gate correction, **not** a solver change.
- `go test ./... -count=1`, `go vet ./...`, Compose `config --quiet`, PowerShell syntax parsing, `git diff --check`, frozen reference hashes: **PASS**.
- Python solver test suites **re-run this pass: 132 CP-SAT tests and 6 comparator tests PASS** (isolated 4 CPU, 512 MiB, no network). The prior RAM guard interruption was resolved before these runs.
- New shadow-specific authentication/admission/audit unit tests: **PASS**. They cover missing/malformed credentials, 401, 403, separate auditor role, authorized runner, 503 overload, admission release and absence of secrets/dates in logs.
- The first protected-image standalone attempt was correctly refused by the Windows host's RAM guard (3,095,544 KiB < 3,500,000 KiB). After free memory recovered, the protected-image standalone test was executed and passed as described below.
- **Subsequently completed:** `docs/evidence/cpsat-shadow-rc-20261206-06.log`: protected RC entrypoint and real `main()` PASS; in-process SELECT-only result **617/617**, actual protected image **609/617**, both with independent clinical audit PASS. Anonymous 401, auditor-forbidden preview 403, authorized preview HTTP 200, unauthorized write 403, no exposed write route, DB fingerprint unchanged; no DSN, password or bearer token leakage. Cgroup peak **315,813,888 bytes**, OOM=0 (512 MiB test cap). Ordinary image count remains **partial**, not proven optimal.
- Independent synthetic Compose lab: disposable PostgreSQL 17 and preview API **healthy**. Read-only database role probe: `cpsat_synthetic_reader|SELECT=true|INSERT=false|CREATE=false`. Both containers and its internal network were removed afterward without touching production.
- `go test ./... -count=1` and `go vet ./...` **PASS** on the protected release changes (Go suite `clinic-schedule/backend/cmd/api`: 68.156s).
- Build inputs and their SHA256 values recorded in `docs/CP_SAT_RC_SOURCE_HASHES_20261206.txt` (62 files, **unsigned**; local image ID recorded). The repo currently contains pre-existing dirty and untracked files, so HEAD alone is **not** a reproducible signed source release. No tag, commit, GHCR push or live deploy has been performed.

## Scope and boundaries

For v1.4.0, the ordinary tagged GitHub deployment used Fast Go unconditionally. The v1.5 release candidate integrates the existing hybrid optimizer into the ordinary writable API with a separate operator-controlled `CLINIC_SCHEDULE_OPTIMIZER` setting; see `deployment-workflow.md` for its independent release gates. This document continues to describe the isolated shadow/preview image, separately packaged by `backend/Dockerfile.cpsat-preview`. There is no automatic promotion of the shadow image in `.github/workflows/deploy.yml`, and its read-only and authentication requirements are unchanged.

The preview image is **fail-closed** at its entrypoint: `CLINIC_PREVIEW_ONLY_SERVER=1`, `CLINIC_COURSE_PREVIEW_OPTIMIZER=adaptive-cp-sat`, a nonempty database URL, a readable nonempty `CLINIC_SHADOW_AUTH_FILE` secret and no legacy `CLINIC_COURSE_OPTIMIZER` variable. Go `main()` skips migrations and seeding in preview-only mode. The server registers only `GET /healthz` and `POST /v1/schedules/generate`; `GET /v1/shadow/status` is served by the shadow-only authorization wrapper. Only `preview=true` requests are accepted. Preview uses a read-only serializable DB transaction. The process runs as nonroot user `app` in a read-only filesystem when launched through the hardened overlay.

The shadow-specific guard requires individual Bearer tokens (SHA256 hashes loaded from a mounted JSON file, not plaintext environment variables), permits only `preview_runner` to POST previews, permits `auditor` to GET aggregate `/v1/shadow/status`, rejects anonymous requests, and admits at most **one active preview per running instance** (others receive 503 with `Retry-After: 1`). Its structured audit logs contain **only** validated actor ID, role, fixed action, HTTP status and duration. They never log request body, dates, tokens or DSN. `/healthz` remains unauthenticated for isolated Docker health checks and returns no patient data.

**This is scoped shadow authorization, not complete clinic-wide RBAC.** No TLS gateway, token issuing identity provider, per-user durable audit store, cluster-wide rate limit or legal privacy compliance is implemented by the preview image alone. Never expose it to an untrusted network, even though there are no published ports.

## Rebuild and identify the reviewed artifact (Windows PowerShell 5.1)

Run only in a workspace where the host resource guard passes, without any real database connection:

```powershell
cd backend
$ram=(Get-CimInstance Win32_OperatingSystem).FreePhysicalMemory
if ($ram -lt 3500000) { throw 'RAM_GUARD_BLOCK' }
docker build --progress=plain -f Dockerfile.cpsat-preview -t clinic-schedule-cpsat-preview:rc-local .
if ($LASTEXITCODE -ne 0) { throw 'RC_BUILD_FAILED' }
docker image inspect clinic-schedule-cpsat-preview:rc-local --format '{{.Id}}'
```

The image ID represents only the currently built **local** artifact. Do not equate a mutable `rc-local` tag with a published or verified immutable digest. For any separately approved staging publication, pin the registry image by its reviewed `@sha256:<digest>`, verify its provenance, and keep production's tag workflow separate. No publish, tag, commit or rollout is performed as part of these instructions.

## Isolated synthetic release gates

Start with no other Docker containers and with at least 3,500,000 KiB free RAM. The test harness provisions a disposable PostgreSQL 17 container, an internal network, synthetic fixtures and an independently restricted SELECT-only login. It rejects non-disposable schemas, checks SQLSTATE `42501` on writes, and tears down its containers/network afterward. Standalone also checks a separately generated test auth file, anonymous 401, wrong-role 403 and authorized preview. The standalone test is opt-in, not part of the ordinary production pipeline:

```powershell
cd backend
docker run --rm --network none --read-only --cap-drop ALL -e PYTHONPATH=/app/optimizer --entrypoint python3 clinic-schedule-cpsat-preview:rc-local -c 'import ortools; from ortools.sat.python import cp_model; import cpsat_compact'
if ($LASTEXITCODE -ne 0) { throw 'IMPORT_SMOKE_FAILED' }
./optimizer/benchmark_candidate_http.ps1 -SelectOnly -StandaloneRC -RunName rc_standalone_release_01
if ($LASTEXITCODE -ne 0) { throw 'STANDALONE_GATE_FAILED' }
```

The `-StandaloneRC` mode mounts a Go test binary only for the *test harness*, uses the actual rebuilt RC image and separately starts its real entrypoint/`main()`. It checks a failed database connection, `/healthz`, role authorization 401/403, missing write routes, synthetic HTTP preview, independent clinical audit and unchanged DB fingerprint. Store only sanitized gate logs. **A new PASS is required after changing the image.**

Further release gates: `go test ./... -count=1`, `go vet ./...`, Python `test_cpsat*.py` and `test_compare_bounded50_runs`, Docker fail-closed tests, Docker Compose `config --quiet`, shell/PowerShell parsing, `git diff --check`, checked frozen test hashes, and `docker ps` cleanup. Independent audit and repeated synthetic clinical validation remain mandatory; frozen reference certificates are not evidence of reliable fresh optimality.

## Shadow staging configuration (separate from production)

### Synthetic local lab — no production infrastructure

Windows PowerShell 5.1; prepare credentials in a new private path **outside**
the repository. The script prints a success marker only, never raw tokens:

```powershell
./deploy/scripts/new-cpsat-shadow-auth.ps1 -Directory 'C:\PRIVATE\cpsat-shadow-credentials'
$env:CPSAT_SHADOW_AUTH_FILE='C:\PRIVATE\cpsat-shadow-credentials\shadow-auth.json'
docker compose -f deploy/docker-compose.cpsat-synthetic.yml --profile synthetic config --quiet
docker compose -f deploy/docker-compose.cpsat-synthetic.yml --profile synthetic up -d --wait
docker compose -f deploy/docker-compose.cpsat-synthetic.yml --profile synthetic ps
# Stop only the dedicated synthetic lab; it has disposable tmpfs DB storage.
docker compose -f deploy/docker-compose.cpsat-synthetic.yml --profile synthetic down
```

The lab creates a **new** PostgreSQL 17 database named
`clinic_cpsat_synthetic` using public, disposable credentials, runs the
existing migrations and provisions an independently restricted
`cpsat_synthetic_reader` role with SELECT only. It contains **no real or
imported patient records**, has no published ports, lives on a separate
Docker internal network, and keeps DB data only in tmpfs. It does not
substitute for a clinician-approved representative data snapshot.

The JSON contains hashes and role identifiers only; the accompanying
`shadow-tokens.private.txt` contains the bearer secrets, which should be
transmitted only through a separately approved secure channel and kept out
of Git/CI logs. Use restrictive ACLs (in Linux, reader permissions for UID
999 inside the container; separate protected source directory and file,
never world-readable). Rotate on personnel changes or suspected exposure.

`deploy/docker-compose.cpsat-shadow.yml` is an **optional** overlay with the `cpsat-shadow` profile, and is not deployed by release tags. It deliberately attaches only to `cpsat-shadow-isolated`, a distinct internal network from production's `internal`. It publishes no ports, limits CPU and memory, drops capabilities, sets `no-new-privileges`, uses a read-only root filesystem and a small tmpfs. This design intentionally **cannot** reach the live production PostgreSQL service. The approved synthetic database or read-only replica must be provisioned and attached to the *shadow network* by a separate, reviewed staging procedure, with explicit host/network aliases and a SELECT-only credential. Do not attach the writable production database to the shadow network as a shortcut.

Only after separate authorization, approved data handling and security review, set `CPSAT_SHADOW_IMAGE` to a **verified immutable image digest**, `CPSAT_SHADOW_DATABASE_URL` to the approved limited credential and `CPSAT_SHADOW_AUTH_FILE` to the private hash-only JSON. The source host must be the reviewed replica/snapshot on the isolated shadow network. Never echo these environment variables or run `docker compose config` without `--quiet` in shared logs. Example **configuration validation only**, not a start:

```powershell
# Required prod Compose variables must be supplied separately as test-only placeholders.
docker compose -f docker-compose.prod.yml -f deploy/docker-compose.cpsat-shadow.yml --profile cpsat-shadow config --quiet
```

When starting only the shadow service, always name the service explicitly:
`docker compose --env-file .env -f docker-compose.prod.yml -f deploy/docker-compose.cpsat-shadow.yml --profile cpsat-shadow up -d cpsat-shadow`.
Do not run a broad `up` with both files and the profile: that would also start the unprofiled production services.

Starting an isolated candidate in an approved staging environment is a separate operational action; it must be explicitly authorized. A healthy image on a private network is not authorization for real patient data. `restart: "no"` and the profile ensure it does not start automatically under normal deployment. The shadow guard enforces one request at a time **per container**, not a fleet-wide limit. Review network ACL, TLS gateway, authorization source, audit retention, cancellation and overload monitoring before any clinical use.

## Monitors and acceptance

Record request counts, scheduled/unscheduled counts, minimum-per-patient fairness, duration distributions (p50/p95/max), 4 CPU pressure, RSS/cgroup peak/OOM, errors/503/403, cancellations, concurrency, child-process exits and leaked resources. Audit constraints independently on each candidate schedule. Do not publish raw schedules, DSNs, patient identifiers or request payloads to general logs. Compare with the existing fast scheduler on approved de-identified data before considering any real-world use.

**Quality limitation:** repeated fresh Bounded50 at 20 seconds / 4 CPU does **not** consistently attain 50/50 mathematical maxima; examples `error-11` and `error-24` missed their known upper bounds in some seeds. The clinical audit of prior synthetic results passed, but this does not establish clinical acceptance or optimality. No further solver tuning is part of this release effort.

## Stop, rollback and emergency posture

For an explicitly authorized *staging* shadow instance, stop and remove **only** the `cpsat-shadow` service within the corresponding reviewed Compose project and profile; do not run `down -v`, change production database grants, or alter production backend/DB/Caddy containers. Revoke its SELECT-only database role, rotate exposed staging credentials if necessary, and verify there are no remaining shadow containers, networks or mounts. Check that the ordinary `backend` remains in its separately configured mode and production HTTP health remains intact. The normal production rollback process is intentionally unrelated to this experimental image.

**Blocking requirements before use with real records or automated writes:** signed clinical/privacy authorization from accountable human reviewers (see [approval checklist](CP_SAT_APPROVAL_CHECKLIST.md)); clinic-wide RBAC and controlled TLS access path; approved independently restricted replica/snapshot and network ACL; fleet-wide admission quotas where applicable; successful new standalone RC tests; clinical signoff for imperfect 20-second optimality; reviewed immutable published artifact and its provenance; approved rollout/rollback plan. **Automated writes using CP-SAT are not release-ready.**
