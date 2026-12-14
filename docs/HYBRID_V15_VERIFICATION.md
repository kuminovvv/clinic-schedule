# v1.5.0 hybrid scheduling candidate — local verification

Date: 2026-12-14. Branch: `feat/hybrid-scheduler-api`; base: `e79221e` (v1.4.0).

## Scope

- Reuse the existing adaptive Go + CP-SAT solver in the writable scheduling API; keep the read-only shadow service separate.
- Generation and supplementation confirm the exact validated preview. A changed snapshot, expired/evicted ticket, restart or replay requires a new preview. Tickets are process-local, expire after 10 minutes and are bounded to 16 entries / 16 MiB.
- Supplementation preserves existing appointments; full replacement retains explicit manual selection and final validation. No new migrations, SCHED-04 drafts or layout changes.
- Production image includes Python 3.11 and OR-Tools 9.15.6755. Explicit `fast` mode remains available; a failed CP-SAT invocation is not silently replaced by Fast Go. Hybrid responses identify both optimizer mode and outcome.

## Evidence

All database tests used disposable synthetic PostgreSQL instances, not the working database.

| Check | Local result |
| --- | --- |
| Complete Go suite and `go vet` | PASS (Go suite 74.311 s) |
| Python solver and comparator | 137 + 6 tests PASS in production image |
| Frozen references | 7 CP-SAT certificates and 50 bounded cases PASS; certificate verification, not fresh optimization of every case |
| Real writable API, linked/protected synthetic case 6 | 609/617 scheduled vs 604 initial Go incumbent; 4 solver calls, 3 responses; independent audit PASS; incomplete apply rejected, database fingerprint unchanged |
| Complex-case preview latency / peak memory | 16.15 s / 282402816 bytes (269.3 MiB), 4 CPU / 1 GiB cap, zero OOM events |
| Production image HTTP smoke | Actual startup, migrations, exact generate and supplement confirmation, UUID/time equality, existing rows unchanged, replay rejected |
| Explicit Fast Go switch | PASS after recreating only the disposable backend with a deliberately unavailable solver executable; existing appointments unchanged |
| Frontend | TypeScript, ESLint, 35 API message cases, regression scripts, production build and browser scenarios PASS |
| Production image builds | Backend and frontend Docker builds PASS |
| Frontend dependency audit | No known vulnerabilities reported by `pnpm audit --prod` and `pnpm audit` |
| Deployment checks | Compose validation, shell syntax and rollback/preflight regression checks PASS |

The complex result is a comparison against the initial Go incumbent inside the hybrid algorithm, not a claim of superiority over the complete standalone Fast Go search. Eight sessions remained unplaced; no incomplete schedule was saved. Timing and memory are local container measurements, not direct VPS measurements or a throughput guarantee.

## Final standalone comparison and packaged API gate

Both modes were run sequentially on identical existing synthetic fixtures, in separate containers with 4 CPUs, 1 GiB memory and no swap, without a network. Fast Go includes the full production `finishMandatoryCourseSearch` global search, not only the initial incumbent. Hybrid uses the actual production wrapper and its 20-second budget. All results passed the existing Go and independent joint validators. The table reports mandatory placements (including fixed placements), solver wall time, and mean daily inter-session gap of newly generated mandatory appointments (minutes). These are individual measurements, not latency percentiles or a guarantee of identical stochastic results.

| Existing case | Demand | Fast / hybrid placed | Fast / hybrid seconds | Fast / hybrid gap min |
| --- | ---: | ---: | ---: | ---: |
| Planted05 — absences | 108 | 108 / 108 | 0.005 / 0.523 | 17.44 / 0.00 |
| Planted06 — preparation | 96 | 96 / 96 | 0.004 / 0.426 | 27.75 / 0.00 |
| Planted11 — external occupancy | 304 | 304 / 304 | 0.019 / 2.334 | 77.85 / 0.00 |
| Planted14 — large linked course | 579 | 579 / 579 | 0.048 / 3.056 | 36.97 / 0.00 |
| Planted15 — peak constraints | 777 | 777 / 777 | 0.355 / 4.404 | 44.02 / 19.13 |
| Linked06 — protected pairs | 617 | 604 / 613 | 0.715 / 16.483 | 29.23 / 31.92 |
| Bounded50 overload12 (verified upper bound 787) | 789 | 782 / 787 | 0.998 / 10.870 | 62.52 / 40.02 |
| Total | 3270 | 3250 / 3264 | | |

Fast / hybrid series cgroup peaks: 11,182,080 / 290,336,768 bytes (10.7 / 276.9 MiB); zero OOM events. Hybrid reached the verified overload upper bound and placed 14 more mandatory sessions in total, at higher time and memory cost. It did not attain the full feasible linked06 witness (four missing). Worst residual patient coverage on linked06 was 29/31 vs 23/24; on overload12 it remained 2/4. The increased mean gap on linked06 is not directly comparable at differing cardinalities. Partial mandatory results remain non-applicable. No universal optimality claim is made.

`TestReleaseOptimizerComparison` is opt-in (`CLINIC_RELEASE_COMPARE_MODE=fast` or `adaptive-cp-sat`). Compile with `CGO_ENABLED=0 go test -c ./cmd/api` from backend; run the resulting Linux test binary in the production backend image with `--network none --cpus=4 --memory=1g --memory-swap=1g`, one mode per container. It uses the existing fixture builders; no production records are read.

`TestProductionHybridBinaryHTTP` ran the actual `/app/clinic-api` binary inside the production image, on a disposable PostgreSQL schema. On planted05 it returned HTTP 200 with `cp-sat-evaluated`, placed 108/108 mandatory sessions, saved every appointment exactly as previewed (including UUID, times and other returned fields), and rejected replay with 409. After cancelling one appointment through the real API, supplement added one missing session, preserved 107 active sessions and the cancelled record without modifying their fields, and the final 108 active sessions passed independent validation. Peak 70,508,544 bytes (67.2 MiB); zero OOM events. The gate is now part of CI and release-image verification via `deploy/scripts/check-hybrid-packaged-api.sh`.

## Deployment-host review

The operator supplied current read-only VPS measurements on 2026-12-14. `nproc`: 4; `free -m`: total 1898 MiB, used 653 MiB, available 1244 MiB, swap 0; `df -h /`: 19 GiB total, 5.1 GiB used, 14 GiB available, 28% used; load averages 0.06/0.06/0.07. The running v1.4.0 backend, PostgreSQL and frontend were healthy and the Caddy container was up. Docker working-set readings were 4.949 / 46.55 / 63.42 / 21.35 MiB respectively. These supersede the old 4 GiB/50 GiB estimate. Public HTTPS with verified TLS returned 401 and a Basic Auth challenge for `/`, `/schedule` and `/api/backend/healthz`. The operator confirmed the actual endpoint; direct SSH authentication from the local environment remains unavailable. No SSH verification bypass, production mutation or new deployment was attempted. The host measurements are operator-provided, not direct remote measurements by this agent.

### Targeted small-VPS capacity exercise (2026-12-14)

Existing candidate backend/frontend images were used with the existing synthetic Bounded50 overload12 input (21 synthetic patients, 789 requested sessions, including external occupancy/absences). No solver certificate was supplied and no existing working DB or service was used. Four disposable containers on a new internal network were capped separately at 3 / 0.5 / 0.4 / 0.1 CPU and 768 / 192 / 192 / 64 MiB (4 CPU and 1216 MiB in total, no swap). This leaves 682 MiB of the measured host capacity outside the test container quotas, but is not a VM-level reproduction of the VPS or its CPU speed. The production profile changes only the backend default to 3 CPU / 768 MiB; the other test caps are not imposed in production.

| Measurement | Result |
| --- | ---: |
| Hybrid preview through Caddy → Next.js → Go | HTTP 200, 19.776 s, 787/789 placed, CP-SAT evaluated |
| Concurrent page/health requests | 102 successful, maximum 0.278 s |
| Backend cgroup peak | 341.8 MiB |
| PostgreSQL cgroup peak (including dump/gzip in test) | 110.5 MiB |
| Frontend cgroup peak | 152.5 MiB |
| Caddy cgroup peak | 21.3 MiB |
| Sum of individual cgroup peaks (not a simultaneous peak) | 626.2 MiB |
| Maximum sampled simultaneous Docker working-set total | about 417.0 MiB |
| OOM events / OOM-killed containers | 0 / 0 |
| Concurrent and stopped-writer backups | nonempty SQL 77,609 bytes, gzip 9,540 bytes, gzip integrity passed |
| Restore into separate test DB | 78 appointments and 21 plan patients in both source and restore |
| Recreate backend/frontend after backup | HTTP 204 through proxy, stack health passed |

The final harness was rerun after adding explicit demand, OOM, restore-row-count and health assertions. It passed again (787/789; HTTP 200 in 13.454 s; 72 concurrent requests, maximum 0.282 s; backend peak 242.7 MiB; no OOM; exact restored counts 78/21; HTTP 204 after recreation). The table above retains the more conservative first-run memory and preview-time measurements. Both runs used local disposable resources only.

Reproduce locally only with `bash deploy/scripts/check-vps-capacity.sh <local-backend-image> <local-frontend-image>`. The test uses a local HTTP proxy with the real Caddy config and synthetic Basic Auth (not a public TLS test); the actual VPS TLS check was separate. It exercises the same dump→gzip→integrity sequence, with dump/gzip charged to the DB test container, not the hard-coded production backup script. Recreating from cached candidate images is not an actual GHCR download/upgrade. It is a capacity/maintenance exercise, not a new comparative or clinical trial; the previous comparison and exact-confirmation integration tests remain valid. The incomplete overloaded preview was not applied. The 19.776-second observed end-to-end request has about 10.2 seconds of margin against the configured 30-second HTTP write timeout; actual VPS timing can differ.

The sum of individual peaks is well below the 1244 MiB available-RAM snapshot (roughly 618 MiB difference, conservatively counting the whole test stack in addition to the existing snapshot; this is an estimate, not a measured live reserve). On a host without swap, the earlier 1024 MiB backend cap and 4 CPU could consume too much reserve at their limits. The tested 768 MiB / 3 CPU defaults reduce that exposure; they are not a bound on other production services. With the observed low baseline, controlled synthetic use is technically reasonable without immediately resizing the VPS. Real workload growth, concurrent sessions, the real dump size, Docker extraction space and actual host performance remain operational variables. Candidate local image sizes were 562 MB backend and 323 MB frontend; 14 GiB was free at the operator snapshot. Verify current disk headroom and actual backup sizes at release; do not promise that the synthetic 9 KiB backup represents live data.

The staged deployment path was also tightened: validation and both image pulls now complete using staged files before replacing the active config. Previously a pull failure after marking the release changed could stop v1.4.0 writers and encounter the intentionally conservative rollback guard. All 20 targeted deployment-helper cases passed, including staged-config failure, failed pull and success; the existing rollback and active-workspace checks remain unchanged in behavior. Real Compose rendering with a staged file and temporary example environment confirmed 3 CPU / 805306368 bytes memory / equal swap limit, correct project-relative Caddy mount resolution, and explicit 2 CPU / 640 MiB overrides. No application integration or optimizer algorithm changes were needed.

## Release gates

The v1.4.0 GitHub deployment workflow reported success, including its VPS deployment job. Its tag is untouched. No v1.5.0 production deployment or tag was created.

The original integrated candidate (`3c6d59d`) passed branch CI (run 49255114619); the capacity-profile and staged-deployment changes require their own targeted checks and branch CI. The measured VPS snapshot and isolated capacity exercise close the independent technical resource assessment for controlled synthetic use, not live clinical acceptance or guaranteed production throughput. The existing clinical/privacy/operational worksheet is not signed. For synthetic-only use, the operator must explicitly confirm that no real patient data is present, accept the tested profile and maintenance/monitoring plan, and authorize the release. For real patient data or treatment decisions, accountable clinical/privacy/security/operations signoffs and appropriate individual access controls/audit are mandatory; this test does not approve them. For either scope, refresh resource/backup readiness in the authorized maintenance window, monitor service health, OOM and response latency after activation, use explicit same-image Fast Go recovery if needed, and obtain separate permission for merge, release tag and deployment. No production authorization is implied.
