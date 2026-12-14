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

The production infrastructure documentation specifies 4 vCPU, 4 GiB RAM and 50 GiB disk. These are documented specifications, not freshly measured host resources. The Compose backend is capped at 4 CPU and 1024 MiB with `memswap_limit` equal to `mem_limit`, matching the no-swap test envelope. The adaptive search budget is 20 seconds, backend HTTP write timeout 30 seconds, read timeout 10 seconds; the Next.js route and Caddy configuration add no shorter response timeout. The backend health check has a 3-second request timeout, separate from schedule requests. The measured complex preview maximum was 16.483 seconds; this is not proof of all live requests finishing under 30 seconds. Before activation check actual free resources and peak concurrent load, including PostgreSQL and frontend.

The v1.4.0 deployment workflow was rechecked: all jobs and the VPS deployment step were successful. Direct current host measurements and independent live HTTPS/API confirmation remain unverified: the locally documented example host did not have a trusted SSH key, and the actual deployment endpoint/verified access was not available locally. No SSH verification bypass, secret extraction, production mutation or new deployment was attempted. Use the authorized operator's verified SSH connection for the read-only checks in `deployment-workflow.md`.

## Release gates

The v1.4.0 GitHub deployment workflow reported success, including its VPS deployment job. Its tag is untouched. No v1.5.0 production deployment or tag was created.

The candidate is prepared for review; branch CI and actual deployment-host capacity verification remain required. The existing clinical, privacy and operational approval worksheet is not signed. Synthetic correctness is not authorization to use real patient records or enable live hybrid writes. Before releasing, obtain the applicable approvals, confirm actual VPS capacity and follow the backup and rollback procedure in `deployment-workflow.md`. Production deployment requires separate operator confirmation.
