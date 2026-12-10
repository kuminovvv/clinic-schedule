# Compact CP-SAT experiment (2026-12-01)

Isolated worktree `experiment/cpsat-scheduler`, based on `52eeb82`. No deployment or production database changes. The existing Go mandatory optimizer remains the default. CP-SAT mode does not run the Go mandatory search; the independent Go validator is still required.

## Resource-limited benchmarks

Local Docker, CPU quota 4, no extra swap, no network, 2 CP-SAT workers, GOMAXPROCS=4. One case per container, sequential. Timings include process startup, model construction, solution and Go validation; memory is cgroup peak for the test container. These are not measurements of the actual VPS.

Initial 2 GiB limit and 10 s solver budget:

| Demand | Go placed | Go wall time | Go peak MiB | CP-SAT placed | CP-SAT wall time | CP-SAT peak MiB |
|---:|---:|---:|---:|---:|---:|---:|
| 112 | 112 | 1.62 ms | 5.57 | 112 | 0.458 s | 56.76 |
| 336 | 336 | 3.04 ms | 5.80 | 336 | 0.487 s | 64.86 |
| 618 | 618 | 0.367 s | 9.67 | 610 | 10.554 s | 112.71 |
| 653 | 653 | 0.344 s | 9.49 | 652 | 10.455 s | 108.30 |

All outputs passed the Go validator. Partial results were search exhaustion, not proof of infeasibility.

Strengthened the daily capacity bound and tried feasibility search with exact demands. With a 512 MiB limit, standalone feasibility search returned 618/618 in 0.765 s (84.00 MiB) and 653/653 in 0.675 s (83.30 MiB).

The current experimental model tries exact demands first for courses over 80 sessions, using up to 60% of the solver budget, then maximizes the number of sessions if no full schedule was found, using the remaining budget. No Go-generated hints. Smaller courses retain the dispersion objective. Follow-up run with 512 MiB:

| Demand | Placed | Wall time | Peak MiB | cgroup CPU seconds |
|---:|---:|---:|---:|---:|
| 112 | 112 | 0.472 | 55.89 | 0.482 |
| 336 | 336 | 0.534 | 63.52 | 0.548 |
| 618 | 618 | 0.683 | 86.46 | 0.720 |
| 653 | 653 | 0.678 | 85.71 | 0.701 |

All outputs passed independent Go validation. No CPU throttling was reported in these four runs. The 12 Python tests (6 compact test methods, including five reused rule assertions, and 6 legacy tests) passed.

## Constrained 653-session case

Added a synthetic external occupancy blocking the bath room for four full weekdays, with the original 653 prescribed sessions unchanged. At most 57 of the 60 baths can fit, so at least 3 sessions must be omitted in this fixture. Under the 512 MiB limit:

| Optimizer | Placed | Missing | Wall time | Peak MiB | CPU seconds |
|---|---:|---:|---:|---:|---:|
| Go | 649 | 4 | 3.815 | 9.87 | 3.956 |
| CP-SAT | 643 | 10 | 10.570 | 112.70 | 20.426 |

Both passed validation and returned `search_exhausted`. Neither established optimality; the original capacity proof in the application does not account for these external blocks. This trial also favors the existing Go optimizer. The full-first strategy can consume time before partial optimization on hard infeasible instances.

Final `go test ./... -count=1` passed (5.462 s, no test database configured), `go vet ./...` and `git diff --check` succeeded, and the isolated image rebuilt successfully.

## Reproduction

From `backend`, build `docker build -f Dockerfile.cpsat-experiment -t clinic-schedule-cpsat-experiment:local .`.

Run a single case (substitute 112, 336, 618, 653 or 653-blocked; use mode `go` or `cp-sat`):

```sh
docker run --rm --cpus=4 --memory=512m --memory-swap=512m --network=none -e CLINIC_CP_BENCH_CASE=653 -e CLINIC_CP_BENCH_MODE=cp-sat -e CLINIC_CP_SECONDS=10 clinic-schedule-cpsat-experiment:local sh -c './cpsat-benchmark -test.v -test.run ^TestCPCompactBenchmark$; r=$?; cat /sys/fs/cgroup/memory.peak; cat /sys/fs/cgroup/cpu.stat; exit $r'
```

Python tests: `docker run --rm --cpus=4 --memory=512m --memory-swap=512m --network=none clinic-schedule-cpsat-experiment:local python -m unittest discover -s optimizer -v`.

## Limits and decision

### Local database snapshot comparison

On 2026-12-01, restored a read-only dump of the current local working database into a disposable PostgreSQL container on a separate internal Docker network. Ran the actual generation handler with `Preview: true` using the same snapshot for each optimizer, 4 CPU quota, 512 MiB limit, two CP-SAT workers, 10 s solver budget. The independent final validator passed in every case; appointment fingerprints on the snapshot were unchanged. No working calendar writes or production changes.

| Course | Mandatory | Go placed / wall time / peak MiB | CP-SAT placed / wall time / peak MiB |
|---|---:|---|---|
| 2026-11-30 | 606 | 599 / 3.522 s / 12.32 | 591 / 10.837 s / 202.93 |
| 2026-11-29 | 595 | 517 / 4.746 s / 10.45 | 528 / 10.734 s / 104.62 |

Both modes report `infeasible` on November 30 using the existing independent capacity proof, and `search_exhausted` on November 29. Neither establishes the best possible partial count. Optional calculation was skipped in all four previews because mandatory demand remained incomplete. CP-SAT improves the November 29 result by 11 sessions but loses on November 30; this is evidence for further testing as an independent alternative, not a universal replacement. The earlier recommendation below predates these real-snapshot results.

The memory and time results justify further isolated comparison, not replacing Go. The tested full courses are also completed by Go, faster. A benefit on difficult feasible courses where Go misses sessions is not yet demonstrated. Large-course comparisons measure mandatory counts, not dispersion, gaps or overall patient convenience. The grid-only start model excludes some valid contiguous off-grid chains; generated-only preparation matching is conservative and the legacy validation path may reject otherwise valid modern prerequisite arrangements. More occupied/fixed/alternative integration tests are required before production. A partial solution or a narrower-model infeasibility result is not proof of original-model infeasibility.

Actual VPS available RAM, CPU speed and concurrent service usage remain unknown. Any trial must use isolated input/no calendar writes, bounded solver memory and concurrency, and separate approval. The existing 12 s Go subprocess timeout is retained. The test image is not the production backend.

## Five additional fixture-based courses

The local database still contains only the two previously tested course dates. Five new synthetic variants of the existing clinical fixtures were added to `TestCPCompactBenchmark`, without changing either solver. Identical inputs, sequential containers, 4 CPU quota, 512 MiB memory, two CP-SAT workers, 10 s CP-SAT solver budget; no network or database access during calculation.

| Case | Demand | Go placed / wall time / peak MiB | CP-SAT placed / wall time / peak MiB | Status (both) |
|---|---:|---|---|---|
| five-patients | 535 | 535 / 0.220 s / 9.30 | 535 / 0.658 s / 80.01 | complete |
| staggered | 618 | 618 / 0.270 s / 9.50 | 618 / 0.614 s / 86.14 | complete |
| absences-busy | 653 | 651 / 3.629 s / 9.66 | 647 / 10.457 s / 111.09 | search_exhausted |
| seven-patients | 771 | 767 / 4.512 s / 10.13 | 763 / 10.509 s / 119.54 | infeasible |
| alternative-preps | 618 | 614 / 3.481 s / 9.77 | 611 / 10.489 s / 115.89 | infeasible |

All ten runs passed independent Go validation and exited successfully, with no CPU throttling. Go placed 3185 of 3195 sessions versus CP-SAT's 3174, winning three cases by placement count and tying two; Go was faster in every case. The reported `infeasible` status derives from the existing capacity proof and does not prove the partial placement count optimal. The `search_exhausted` case does not prove infeasibility. No real appointments were changed, and these five cases are not five independent clinical database snapshots. No new evidence supports replacing Go; the earlier real-snapshot result with 11 additional placements remains a reason to consider a separately bounded alternative search.

## Ten additional courses with 7–12 patients

Deterministic synthetic variants `large-01` through `large-10` in `course_cpsat_large_fixtures_test.go`. Existing clinical fixtures and procedure rules, stays of 31–42 days, staggered or simultaneous arrivals, linked procedures, absences and external room occupancy. Neither optimizer changed. Identical inputs, sequential Docker containers, 4 CPU quota, 512 MiB memory, two CP-SAT workers and 10 s CP-SAT solver budget.

| Case | Patients | Demand | Go placed / wall time | CP-SAT placed / wall time | Go / CP-SAT status |
|---|---:|---:|---|---|---|
| large-01 | 7 | 771 | 770 / 4.864 s | 771 / 0.694 s | search_exhausted / complete |
| large-02 | 7 | 726 | 710 / 3.639 s | 701 / 10.542 s | infeasible / infeasible |
| large-03 | 8 | 864 | 857 / 5.342 s | 842 / 10.581 s | search_exhausted / search_exhausted |
| large-04 | 8 | 819 | 803 / 4.465 s | 785 / 10.554 s | infeasible / infeasible |
| large-05 | 9 | 972 | 970 / 5.445 s | 972 / 0.806 s | search_exhausted / complete |
| large-06 | 9 | 937 | 931 / 5.343 s | 937 / 0.742 s | search_exhausted / complete |
| large-07 | 10 | 1080 | 1049 / 5.600 s | 1007 / 10.573 s | infeasible / infeasible |
| large-08 | 10 | 1015 | 1004 / 5.370 s | 971 / 10.660 s | search_exhausted / search_exhausted |
| large-09 | 11 | 1188 | 1151 / 5.568 s | 1154 / 10.679 s | infeasible / infeasible |
| large-10 | 12 | 1236 | 1222 / 5.473 s | 845 / 10.751 s | search_exhausted / search_exhausted |

All 20 calculations passed independent validation. Go placed 9467/9608 (141 missing), CP-SAT 8985/9608 (623 missing). Go won six cases on count, CP-SAT four. CP-SAT found three complete schedules where Go did not (large-01, large-05, large-06), each in less than one second; it also placed three more sessions in large-09. Conversely CP-SAT missed 391 of 1236 sessions in large-10. Peak test-container RAM was approximately 11.33 MiB for Go and 193.05 MiB for CP-SAT. The incomplete results are not established optimal solutions. These results strengthen the case for evaluating CP-SAT as an independent bounded fallback while preserving the best validated Go result, rather than replacing Go. Synthetic benchmark results are not clinical production measurements.

## Hybrid and independent room-capacity experiment (2026-12-02)

The same isolated branch and synthetic fixtures were used. The benchmark-only hybrid first runs and validates the existing Go mandatory optimizer; if incomplete, it sends that result as an advisory hint to CP-SAT and retains the validated candidate with the larger mandatory count (Go on ties or solver/validation failure). Hints never become fixed bookings or hard lower bounds. Grid-incompatible starts are omitted from the hints. The standard handler continues to use its existing optimizer selection and 12 s subprocess deadline. Only the opt-in benchmark changes the subprocess deadline to solver budget + 5 s. No real calendar writes, database access, API charges, or production changes.

Sequential local Docker runs, 4 CPU quota, 512 MiB RAM and no extra swap, two CP-SAT workers, no network. Wall time includes Go (for hybrid), subprocess and validation. Single observations, not timing distributions.

| Case | Mode | CP budget | Placed | Wall time | Solver status / bound |
|---|---|---:|---:|---:|---|
| large-03 | original CP-SAT | 10 s | 842/864 | 10.751 s | FEASIBLE / 864 |
| large-03 | CP direct maximize | 10 s | 858/864 | 10.812 s | FEASIBLE / 864 |
| large-03 | hybrid | 5 s | 859/864 | 11.073 s | FEASIBLE / 864 |
| large-03 | hybrid | 10 s | 859/864 | 15.911 s | FEASIBLE / 864 |
| large-03 | original CP-SAT | 30 s | 858/864 | 30.588 s | FEASIBLE / 864 |
| large-03 | hybrid | 30 s | 859/864 | 35.879 s | FEASIBLE / 864 |
| large-10 | hybrid | 10 s | 1227/1236 | 16.172 s | FEASIBLE / 1236 |
| large-01 | hybrid | 5 s | 771/771 | 8.432 s | OPTIMAL / 771 |
| large-03 | CP direct with room bounds | 5 s | 849/864 | 5.638 s | FEASIBLE / 859 |
| large-03 | hybrid with room bounds | 5 s | 859/864 | 9.242 s | OPTIMAL / 859 |
| large-10 | hybrid with room bounds | 10 s | 1227/1236 | 16.420 s | FEASIBLE / 1230 |

All schedule runs passed independent Go validation. The 857-session and 1222-session Go incumbents were preserved unless improved. The old complete-first phase returned UNKNOWN on large-03; it was not an infeasibility proof.

The separate `cpsat_room_bound.py` relaxation keeps stay dates, absences, minimum interval, rolling weekly limits, work windows and immutable room/global blocks, but deliberately ignores patient competition, ordering, linked prerequisites, exact minute placement and grid restrictions. It only treats OPTIMAL room results as established bounds; no proof is claimed on timeout. Each duration-threshold capacity is the sum of the integer slot capacities of the remaining contiguous windows, not capacity based only on total free minutes. For these synthetic fixtures, any valid full schedule must project to a feasible room-date assignment. Disjoint room shortages can be summed to bound the whole course.

| Case | Bath demand | Room-date maximum | Proven shortage | Course upper bound | Best validated |
|---|---:|---:|---:|---:|---:|
| large-01 | 70 | 70 | 0 | 771 | 771 |
| large-03 | 80 | 75 | 5 | 859 | 859 |
| large-10 | 130 | 124 | 6 | 1230 | 1227 |
| 653-blocked | 60 | 57 | 3 | 650 | 649 (earlier Go) |

All other room relaxations reached demand in these four cases. Standalone diagnostic wall times were 0.50, 0.43, 0.57 and 0.41 s respectively. The large-03 validated result meets the independent upper bound, proving maximum mandatory coverage for the original synthetic constraints, not merely the grid-only CP model. No proof that 1230 or 650 is attainable for the other cases. Secondary goals (waiting, fairness, dispersion, stability) have not been optimized or compared. The optional room-bound integration tightens per-room and total counts and skips impossible full-demand search. It is explicitly experimental and is not yet generalized/validated against arbitrary clinical inputs or used to set the API's infeasibility status.

Reproduce from backend:

```powershell
docker build -f Dockerfile.cpsat-experiment -t clinic-schedule-cpsat-hybrid:local .
docker run --rm --cpus=4 --memory=512m --memory-swap=512m --network=none -e CLINIC_CP_BENCH_CASE=large-03 -e CLINIC_CP_BENCH_MODE=room-bound clinic-schedule-cpsat-hybrid:local
docker run --rm --cpus=4 --memory=512m --memory-swap=512m --network=none -e CLINIC_CP_BENCH_CASE=large-03 -e CLINIC_CP_BENCH_MODE=hybrid -e CLINIC_CP_SECONDS=5 -e CLINIC_CP_BENCH_ROOM_BOUNDS=1 clinic-schedule-cpsat-hybrid:local
```

Set `CLINIC_CP_BENCH_MAX_ONLY=1` with mode cp-sat to test direct maximization without hints or room bounds. Final full Go suite, vet, diff check, isolated image build and all 16 Python unittest methods passed. The actual VPS, clinical snapshot hybrid comparison, neighborhood optimization, off-grid and prerequisite parity and production integration remain untested. Recommended next iteration: inexpensive exact-feasibility search for likely feasible courses, Go incumbent for hard cases, proven room bounds, then bounded hinted improvement only when needed. Keep the best independently validated result throughout.

## Adaptive portfolio experiment

The new opt-in benchmark mode `adaptive` computes the independent room bounds first. If the upper bound equals total demand, CP-SAT gets a 2 s exact-feasibility budget. If it finds and validates a full schedule, stop immediately. If a shortage is proven, skip exact feasibility; otherwise continue after a failed short search. Run and validate the existing Go mandatory optimizer, then, unless the proven upper bound has been reached, give CP-SAT 5 s for hinted maximization (with room bounds). The best validated candidate is retained; ties, worse solutions and solver errors do not replace it. A validated result above the diagnostic bound aborts the experiment as a contradiction. Unknown bounds do not prove a shortage. The diagnostics are benchmark-only: the API searchStatus is not changed to reflect these new proofs.

The ten deterministic large fixtures were run sequentially in local Docker, 4 CPU quota, 512 MiB RAM without extra swap, two CP-SAT workers, no network. Wall time includes diagnostics, Python process startup, Go and independent validation. The prior Go and standalone CP-SAT columns are historical runs of the same inputs, not simultaneous paired timing observations.

| Case | Demand | Go | Standalone CP-SAT | Adaptive | Proven upper bound | Adaptive wall s |
|---|---:|---:|---:|---:|---:|---:|
| large-01 | 771 | 770 | 771 | 771 | 771 | 1.474 |
| large-02 | 726 | 710 | 701 | 712 | 719 | 10.599 |
| large-03 | 864 | 857 | 842 | 859 | 859 | 11.154 |
| large-04 | 819 | 803 | 785 | 803 | 803 | 4.924 |
| large-05 | 972 | 970 | 972 | 972 | 972 | 1.346 |
| large-06 | 937 | 931 | 937 | 937 | 937 | 1.235 |
| large-07 | 1080 | 1049 | 1007 | 1050 | 1055 | 11.900 |
| large-08 | 1015 | 1004 | 971 | 1005 | 1013 | 12.234 |
| large-09 | 1188 | 1151 | 1154 | 1151 | 1156 | 12.257 |
| large-10 | 1236 | 1222 | 845 | 1222 | 1230 | 12.486 |
| Total | 9608 | 9467 | 8985 | 9482 | 9515 | 79.609 |

All ten adaptive runs passed independent Go validation. Mandatory coverage is 98.69% of demand and 99.65% of the summed upper bound (not a proven attainable total). Of 126 omissions, at least 93 are unavoidable in the given inputs and at most 33 remain unexplained by the room relaxation. Five results match their upper bound, including three full schedules. Against historical Go, adaptive wins seven and ties three; against historical CP-SAT, wins six, ties three and loses one (large-09). The short 5 s improvement budget on large-10 did not match the earlier 10 s hinted result of 1227, so no claim of dominance over longer searches. Mean adaptive wall time 7.961 s, range 1.235–12.486 s, highest test-container peak 170.53 MiB. Earlier means were 5.111 s for Go and 7.658 s for standalone CP-SAT, but single observations do not establish latency distributions.

New unit tests cover early completion, proven-shortage skip, incumbent retention on failure or worse candidates, failure of all solvers, contradictory upper bound, and unknown/duplicate room diagnostics. Full Go tests and vet passed. This remains an experiment; no UI integration, actual VPS test, real snapshot comparison, optional appointments, or secondary objective comparison was performed. Recommended next step is a controlled extended search only for unresolved cases (large-02, 07, 08, 09, 10), with targeted room neighborhoods and a common overall deadline, plus eventual quality/parity validation before any production change.

## Targeted neighborhood search

Opt-in benchmark mode `neighborhood` runs the adaptive portfolio and, only if the validated count is below the independent upper bound, attempts three increasingly broad CP-SAT neighborhoods. The full original model remains enforced. Room-fixed releases series in deficient rooms and freezes other dates and starts; room-times releases other starts while preserving their dates; patient-dates also releases the date choices of patients with missing sessions. Each stage recomputes deficits from the latest validated incumbent. It accepts only strictly improved validated counts and stops at the independent upper bound. Restricted-model OPTIMAL is not a global proof. The search refuses an incumbent not fully representable on the model's grid. Solver budgets are 2, 3 and 4 seconds; the entire additional stage has a 20 s context deadline. No change to default application behavior.

Five unresolved synthetic cases rerun under the same local Docker limits (4 CPU, 512 MiB, two solver workers, no network). Paired initial and final counts from each new run:

| Case | Demand | Initial adaptive | Room-fixed | Room-times | Patient-dates | Upper bound | Additional wall s | Total wall s |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| large-02 | 726 | 712 | 712 | 712 | 712 | 719 | 10.515 | 20.779 |
| large-07 | 1080 | 1050 | 1052 | 1053 | 1055 | 1055 | 10.635 | 22.372 |
| large-08 | 1015 | 1008 | 1009 | 1012 | 1012 | 1013 | 10.974 | 23.493 |
| large-09 | 1188 | 1151 | 1155 | 1155 | 1155 | 1156 | 10.809 | 22.730 |
| large-10 | 1236 | 1226 | 1226 | 1229 | 1229 | 1230 | 10.962 | 23.601 |

16 additional sessions were obtained in paired comparisons. All five final schedules passed the independent Go validator. Combining these results with the five earlier adaptive results already at their upper bounds gives 9505/9608 placed, 93 proven unavoidable omissions and 10 remaining relative to the summed upper bound of 9515. This is a composite comparison across runs, not one fresh ten-case batch. Six courses reach their proven maximum; large-02 accounts for seven of the ten unresolved sessions. The five extended runs take 20.8–23.6 seconds total, so keep the longer search opt-in rather than adding it indiscriminately to fast scheduling. Peak cgroup memory in this batch was 179171328 bytes (170.87 MiB). These are single observations, not a latency distribution. Full Go tests, vet, diff check, isolated Docker build and all 17 Python tests passed, including preservation of frozen assignments and rejection of off-grid incumbents. No production integration, actual VPS measurement, or secondary quality comparison.

Reproduce with image built using `Dockerfile.cpsat-experiment`, set `CLINIC_CP_BENCH_CASE=large-10` and `CLINIC_CP_BENCH_MODE=neighborhood` under the same resource limits.

## Real local snapshot: coverage and schedule quality

On 2026-12-02, a fresh read-only pg_dump of the local working database was streamed directly into an ephemeral PostgreSQL container (private internal Docker network, tmpfs data directory, no published ports). The snapshot contained two course dates and 675 existing appointments. No dump was saved to a host file. These are real local database inputs, not anonymized synthetic fixtures; only aggregate metrics are reported, and no clinical data was sent to an external service. The snapshot container and dedicated network were removed after the comparison; the working database and backend remained healthy. All six preview calls passed final validation and verified the unchanged appointment fingerprint on the snapshot.

The comparison uses an in-process preview-only optimizer injection on the test server, never set by the application main function or request parameters. Go mode uses the default Go scheduler and mandatory global improvement; adaptive and neighborhood use the experimental portfolio with the same prepared inputs from the actual handler. Tests exercise the actual final validation and optional gate. Standard handler behavior and persistence are unchanged by the hook. Local Docker 4 CPU quota, 512 MiB RAM, two CP-SAT workers. Single observations.

| Course | Mode | Mandatory placed | Upper bound from room relaxation | New optional / requested | Wall s | Peak MiB |
|---|---|---:|---:|---:|---:|---:|
| 2026-11-29 (6 patients) | Go | 517/595 | 528 | 0/126 | 3.805 | 11.30 |
| 2026-11-29 | Adaptive | 528/595 | 528 | 0/126 | 8.708 | 100.75 |
| 2026-11-29 | Neighborhood | 528/595 | 528 | 0/126 | 9.067 | 100.22 |
| 2026-11-30 (7 patients) | Go | 599/606 | 602 | 0/132 | 3.661 | 10.29 |
| 2026-11-30 | Adaptive | 601/606 | 602 | 0/132 | 9.412 | 123.33 |
| 2026-11-30 | Neighborhood | 602/606 | 602 | 0/132 | 13.388 | 120.58 |

| Course | Mode | Patient-days | Total gap min | Mean daily gap min | P90 daily gap min | Mean daily span min | Active room-days | Mean generated min/active room-day | Peak generated occupancy |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|
| 11-29 | Go | 138 | 25350 | 183.70 | 270 | 330.22 | 206 | 98.16 | 83.33% |
| 11-29 | Adaptive | 138 | 22580 | 163.62 | 260 | 314.35 | 200 | 104.00 | 83.33% |
| 11-29 | Neighborhood | 138 | 22580 | 163.62 | 260 | 314.35 | 200 | 104.00 | 83.33% |
| 11-30 | Go | 153 | 8310 | 54.31 | 120 | 236.27 | 231 | 120.52 | 75.00% |
| 11-30 | Adaptive | 153 | 10990 | 71.83 | 170 | 254.97 | 227 | 123.44 | 83.33% |
| 11-30 | Neighborhood | 153 | 11110 | 72.61 | 170 | 256.34 | 228 | 123.29 | 83.33% |

Quality metrics include generated mandatory appointments only, zero protected sessions in both previews, elapsed gaps including lunch, patient-days with at least one appointment, and room-days with generated occupancy. Room occupancy divides generated minutes by configured opening minutes excluding breaks, not remaining free capacity; external bookings are not included in these descriptive metrics. P90 uses nearest rank of total daily gap. They are not direct measures of actual physical waiting or staff workload. Optional placements were skipped by the existing mandatory-completion gate on all six runs; this does not test optional scheduling.

The room-date relaxation returned deficits of 31 AFK and 36 bath sessions on 11-29, and 4 bath sessions on 11-30; the best validated schedules meet the corresponding computed upper bounds. These bounds are experimental and have not been certified for arbitrary clinical inputs; the API status remains unchanged. The extended mode gains 14 mandatory placements across these two courses compared with Go (1130 vs 1116 of 1201), but the second course has materially longer patient gaps (+18.30 minutes per active patient-day). Therefore mandatory coverage alone is not adequate for selecting a production solution. Next test: a separate fixed-cardinality quality pass minimizing daily gaps and visit spans without sacrificing mandatory coverage or violating clinic rules, including optional/fixed-appointment parity tests. Full Go tests, vet, build and diff check passed, including the new quality metric unit test. No VPS performance or production acceptance claim.

## Fixed-date patient comfort optimization

Opt-in benchmark mode `quality` first runs the adaptive portfolio and extends the placement search if needed. Then `quality-times` fixes the exact patient/procedure/date selection from the validated incumbent, including absent entries, and changes start times only. The full compact clinical model remains enforced. For each patient-day with multiple sessions, the objective uses last end minus first start minus total session duration; its upper bound is the incumbent daily gap. Thus no generated patient-day may worsen. The objective minimizes the sum of these daily gaps. The Go acceptance check independently verifies the exact patient/procedure/date/duration multiset, per-day non-increase, and strict total improvement after existing course validation. The earlier result is retained on timeout, invalid result or no improvement. The quality search receives 5 solver seconds and a 10 s subprocess timeout. For now it conservatively skips potential same-course fixed patient appointments and nonrepresentable grid incumbents; it does not optimize optional sessions.

Fresh local snapshot (same two course dates, 675 appointments), isolated tmpfs database and internal Docker network as above. Paired comparisons use the incumbent in each new run, not an earlier run with different start times.

| Course | Mandatory preserved | Gap before min | Gap after min | Mean gap before/after min per patient-day | Additional wall s | Total wall s | Quality solver |
|---|---:|---:|---:|---:|---:|---:|---|
| 2026-11-29 | 528/595 | 22580 | 5980 | 163.62 / 43.33 | 5.477 | 14.277 | OPTIMAL |
| 2026-11-30 | 602/606 | 11080 | 4240 | 72.42 / 27.71 | 5.452 | 18.833 | FEASIBLE |

Both accepted solutions retain the computed room-count upper bound. The combined paired gap reduction is 23440 minutes (390 h 40 min), about 69.64%. Patient-day counts remain 138 and 153. After optimization, mean visit spans are 194.06 and 211.44 minutes, and daily-gap P90 is 100 and 70 minutes respectively. These metrics include lunch and measure generated appointment gaps rather than actual patient waiting. Room-day minutes and occupancy are unchanged by the fixed-date stage; no fairness, staff workload, or preferred-time optimization claim. The second quality result is not proven optimal even within the fixed-date model. Both previews passed final validation with unchanged snapshot appointment fingerprints. Full Go tests, vet, diff check, isolated image build and all 18 Python tests passed. The temporary snapshot container and dedicated network were removed; the working calendar and running services were not changed. No production integration, optional scheduling parity or actual VPS test yet.

Reproduce using the same isolated snapshot setup and `CLINIC_CP_BENCH_MODE=quality` with `TestCPRealSnapshotPreview`. The synthetic benchmark also accepts the quality mode. No commit or deployment.

## Joint mandatory scheduling across two admissions cohorts

Opt-in `TestCPJointSnapshot` reads the same two local course dates from an isolated PostgreSQL snapshot using a read-only repeatable-read transaction. It remaps (course date, patient number) to unique internal admission IDs and retains original treatment dates, absences and procedure counts. It excludes 674 replaceable generated appointments from the in-memory occupancy only. One protected optional appointment remains an immutable occupied interval; no SQL calendar writes occur. The test refuses unattributed patient bookings or protected mandatory appointments requiring additional accounting. This is a test-only joint input assembler, not a new production generation endpoint.

| Stage | Mandatory placed | Time |
|---|---:|---:|
| Independent room diagnostic | upper bound 1157/1201 | 0.523 s |
| Joint Go incumbent | 1154/1201 | 5.245 s |
| Hinted CP-SAT | 1156/1201 | 5.772 s |
| Room-fixed neighborhood | 1157/1201 | 2.603 s |
| Entire joint experiment | 1157/1201 | 14.659 s |

All other room relaxations allow their entire demand; baths require 114 sessions and the relaxed room model proves at most 70. The valid joint result meets the calculated upper bound, so no unresolved mandatory gap remains under this experiment's immutable occupancy and rules. The final CP-SAT neighborhood reports FEASIBLE, not global OPTIMAL; the separate upper bound and valid incumbent establish the matching cardinality.

The two courses place 581/595 and 576/606, respectively, compared with earlier separate-preview counts of 528 and 602. Total gain is 27 over the arithmetic sum of the earlier separate previews (not an independently validated merged calendar). The joint objective maximizes total count, not per-course or per-patient fairness. One cohort therefore loses 26 relative to its separate preview. A future comparison should add fairness objectives without sacrificing the maximum mandatory count.

Combined Go validation, validation in each original admission namespace with the other cohort's appointments as external occupancy, and a separate direct audit of generated counts, date windows, durations, overlaps, minimum intervals, rolling weekly limits and relaxing-first ordering all pass. The standard Go validator checks prerequisite matching. The comfort stage conservatively skips because an immutable same-course patient booking exists. Generated-only mean daily gap 106.80 min, P90 220 min, mean visit span 280.03 min. Optional placement and the protected optional booking's final gap eligibility were not tested; its interval was preserved and checked for overlap. No full optional schedule, production integration, or universal proof for arbitrary inputs is claimed.

The first live joint run failed on null absence maps; absent entries are now omitted. Final Go suite, vet, diff check and image build passed; final joint run passed with 166936576 bytes peak memory. The isolated copy still contained all 675 original appointments after the experiment, and its dedicated container and internal network were removed. The working application and database were not modified.

## Four frozen feasible reference courses

Four synthetic inputs are fixed in `course_cpsat_reference_benchmark_test.go`. Two are previously known feasible fixtures (large-01 and large-06); two are new variants with unchanged original procedure counts: a 42-day linked six-patient course with preparation alternatives and absences, and a 49-day twelve-patient staggered course with linked prerequisites, absences and external room occupancy. These synthetic stays are experimental input choices, not medical recommendations. All four witnesses were generated separately using CP-SAT exact feasibility, with a 60-second solver budget, and independently validated by the application validator and direct joint audit. This is a concrete feasibility certificate, not a second independent solver. Witnesses are frozen in `optimizer/reference_cases/reference-01.json` through `reference-04.json`, each with the SHA-256 of its input. The generator refuses to overwrite an existing certificate. Verification checks the exact input fingerprint, full counts, dates, durations, working windows, room and patient conflicts, absences, spacing, rolling weekly limits and medical ordering/prerequisite matching.

Blind tests do not read the saved witness until after the scheduler has returned; neither its dates/times nor its placement hints enter the solver. All inputs use the unchanged test implementation of the scheduler. Test container: 4 CPU quota, 512 MiB memory, two CP-SAT workers, no network/database. Times include diagnostics and validation for the selected solver stages, but exclude container startup and certificate verification. Single runs, not latency distributions.

| Reference | Patients | Known feasible demand | Go placed / s | Adaptive placed / s | Quality placed / s |
|---|---:|---:|---:|---:|---:|
| reference-01 | 6 | 618 | 618 / 0.166 | 618 / 0.993 | 618 / 6.524 |
| reference-02 | 7 | 771 | 770 / 4.870 | 771 / 1.051 | 771 / 6.629 |
| reference-03 | 9 | 937 | 931 / 5.326 | 937 / 1.171 | 937 / 6.744 |
| reference-04 | 12 | 1236 | 1230 / 5.350 | 1236 / 1.676 | 1236 / 7.325 |
| Total | 34 | 3562 | 3549 | 3562 | 3562 |

| Reference | Go mean gap min | Adaptive mean gap min | Quality mean gap min | Quality P90 min |
|---|---:|---:|---:|---:|
| reference-01 | 32.92 | 129.21 | 14.35 | 60 |
| reference-02 | 71.09 | 136.11 | 46.40 | 110 |
| reference-03 | 68.36 | 138.11 | 43.21 | 100 |
| reference-04 | 129.75 | 117.53 | 24.21 | 80 |

All four saved certificates and all twelve blind results passed independent validation. Adaptive exact phase (2-second budget) alone reached full coverage, with no hints, in all four cases. Quality preserves every patient/procedure/date/duration tuple of its own incumbent and accepts only verified reductions in daily waiting; all four quality results were FEASIBLE rather than proven optimal for waiting. Go found full coverage in one course; its 13 omissions on the remaining three are now demonstrably search misses rather than unavoidable deficits. The same exact solver is used for generating certificates and adaptive testing, so this establishes feasibility and blind recovery on fixed inputs but not generalization to unseen clinical instances. The two older inputs are not new holdouts. Optional placement, protected mandatory bookings, off-grid cases and actual VPS performance are not covered by this reference suite.

### Three additional dense constructive references

The synthetic generator in `course_cpsat_dense_reference_test.go` constructs a valid calendar first, using deterministic seeded rotations, direct slot placement, weekly/interval checks and relaxing-first ordering. Requested counts are derived from this calendar, not from the result of the tested Go scheduler or CP-SAT. All generated witnesses pass the standard validator and independent joint audit. Input construction is deterministic; the reference calendar is not supplied as a hint to the tested solver. The three additional certificates are frozen in `optimizer/reference_cases/reference-05.json` through `reference-07.json`. The 13-patient case uses a one-day arrival stride, reduced from two days before any blind trial because the initial constructive witness had only 114/134 nominal bath slots filled and failed the preselected 90% density criterion. Cases 06/07 include absences, external occupancy and prerequisites. Counts are synthetic, not medical recommendations.

| Reference | Patients | Demand | Stay days | Bath sessions / nominal available slots | Go placed / s | Adaptive placed / s | Quality placed / s |
|---|---:|---:|---:|---:|---:|---:|---:|
| reference-05 | 7 | 872 | 35 | 75/75 | 863 / 5.031 | 865 / 14.444 | 872 / 8.169 |
| reference-06 | 10 | 1362 | 42 | 94/103 | 1343 / 5.321 | 1343 / 14.411 | 1345 / 31.110 |
| reference-07 | 13 | 1817 | 42 | 100/109 | 1784 / 5.402 | 1784 / 14.961 | 1785 / 32.341 |
| Total | 30 | 4051 | | | 3990 | 3992 | 4002 |

All seven certificates and all nine new blind results passed validation. Local Docker, 4 CPU quota, 512 MiB RAM, no extra swap, two solver workers, no network. Nominal bath slots count three per open weekday less the blocked Wednesday morning slot in cases 06/07, not a claim of exact achievable capacity for the whole problem. The original 2-second exact phase timed out (UNKNOWN) in all three adaptive runs. The independent quality run of case 05 reached the full result during that same exact phase, so this is timing/search variability, not evidence that comfort optimization added the missing sessions. Cases 06/07 remained 17/32 short after neighborhood optimization; their explicit full certificates establish that these are search misses, not a mathematically unavoidable shortage. Quality preserved placement counts, with mean daily gaps of 69.83, 56.89 and 68.84 minutes respectively (Go: 88.57, 74.27 and 84.06). No proof of comfort optimality. Across the seven reference cases, combining historical first-four trials with the three new trials, Go places 7539/7613, adaptive 7554/7613 and quality 7564/7613; full-course success 1/7, 4/7 and 5/7 respectively. These are single observations, not reliability estimates. No production changes. Next experiment should use a bounded exact-feasibility portfolio and more effective date/time search for cases 06/07, with repeated fixed-budget trials and no access to the reference solutions.

### Exact feasibility budget and date/time decomposition

All seven reference inputs and saved witnesses are unchanged. Added opt-in blind modes `exact` (full-demand feasibility, no hints, no partial maximization) and `date-time` (experimental decomposition). Both use the same application validator and direct joint audit on successful output, then load and validate the frozen reference. No witness is supplied to either solver. Same local Docker limits as above (4 CPU quota, 512 MiB RAM, no extra swap, 2 CP-SAT workers, no network).

| Reference | Exact solver budget | Result | Wall time s |
|---|---:|---|---:|
| 06 | 10 s | UNKNOWN, no incumbent | 10.54 |
| 06 | 30 s | 1362/1362 | 23.919 |
| 07 | 10 s | 1817/1817 | 4.364 |
| 07 | 30 s | 1817/1817 | 4.290 |

The alternative `cpsat_date_time.py` allocates exact requested counts to dates and work windows, enforces rolling frequency, minimum intervals, distinct preparation witnesses, window-level resource capacities and cross-window relaxing-first ordering. Separate daily models check all exact window choices against start domains, overlaps and same-day clinical ordering. Only proven infeasible assumption cores generate master cuts, including both positive and negative literals; UNKNOWN does not create a cut. This full-demand-only experiment refuses same-admission fixed patient sessions and supplied schedule hints. Under a 30-second internal budget, neither hard reference was solved: 06 ended with master UNKNOWN after 35 rounds and 790 cuts (30.60 s wall); 07 ended with day 6 UNKNOWN after 30 rounds and 830 cuts (30.62 s wall). No candidate was returned or accepted. This decomposition is not recommended to replace the current exact model on the basis of these results. No general performance or infeasibility claim.

New uniform 30-second exact-feasibility trials (sequential, 05–07 then 01–04, same image and limits):

| Reference | Full placed / demand | Wall seconds | Solver status |
|---|---:|---:|---|
| 01 | 618/618 | 0.569 | OPTIMAL |
| 02 | 771/771 | 0.605 | OPTIMAL |
| 03 | 937/937 | 0.711 | OPTIMAL |
| 04 | 1236/1236 | 0.976 | OPTIMAL |
| 05 | 872/872 | 2.127 | OPTIMAL |
| 06 | 1362/1362 | 24.285 | OPTIMAL |
| 07 | 1817/1817 | 4.315 | OPTIMAL |
| Total | 7613/7613 | 33.589 | |

Seven of seven full solutions validated; all counts match frozen certificates. Case 06 solved twice at 30 s budget (23.919 and 24.285 s wall), case 07 three times (one 10 s and two 30 s budgets). These are limited repeat observations, not a guarantee for other inputs or machine loads. Exact wall times include model construction, Python startup and solver-side validation, exclude container startup and the subsequent reference audit. No comfort pass was run on this uniform exact batch. Solver status OPTIMAL here means exact feasibility, not optimal waiting. Current adaptive defaults (2/5-second solver budgets) are unchanged. Recommend a bounded full-demand-first extension when no shortage is proven, followed by a validated incumbent fallback and fixed-count comfort optimization; the integrated extended strategy remains to be tested. Full Go suite, vet, diff check, image build and all 20 Python tests passed. No commit, deployment, or working database modifications.

### Integrated extended-quality mode

The opt-in benchmark mode `extended-quality` uses the existing room diagnostic and incumbent selection, but gives the unhinted exact phase 30 solver seconds (instead of 2). If a shortage is proved, it skips that phase. If exact search fails, it retains the independently validated Go incumbent and tries the existing 5-second hinted maximization and 2/3/4-second local neighborhoods, stopping at the computed upper bound. It then runs the existing fixed-date, fixed-count 5-second comfort optimization. Experimental date/time decomposition is explicitly disabled. Existing modes and the production handler are unchanged. A benchmark-only `CLINIC_CP_BENCH_EXACT_SECONDS` override accepts integers 1 through 30 for exercising timeout handling. These are per-phase budgets, not a 30-second overall deadline.

Sequential blind runs of the same seven frozen references under 4 CPU quota, 512 MiB RAM, no extra swap, 2 workers, no network:

| Reference | Placed / demand | Gap before min | Gap after min | Final mean gap min | Final P90 min | Total wall s |
|---|---:|---:|---:|---:|---:|---:|
| 01 | 618/618 | 22870 | 3070 | 17.34 | 60 | 6.580 |
| 02 | 771/771 | 23820 | 7200 | 41.14 | 100 | 6.484 |
| 03 | 937/937 | 29280 | 9560 | 45.09 | 100 | 6.764 |
| 04 | 1236/1236 | 46660 | 8990 | 22.64 | 70 | 7.285 |
| 05 | 872/872 | 22550 | 12280 | 70.17 | 140 | 7.929 |
| 06 | 1345/1362 | 21240 | 16410 | 57.38 | 130 | 58.773 |
| 07 | 1817/1817 | 46710 | 38780 | 104.53 | 200 | 10.780 |
| Total | 7596/7613 | 213130 | 96290 | | | 104.595 |

All seven results passed both validators; all comfort candidates passed the independent fixed-date/count and non-worsening per-patient-day acceptance check. Paired total generated gap reduction was 54.82%; this compares each run's own incumbent to its comfort result, not the earlier exact batch. Peak cgroup memory was 191418368 bytes (182.55 MiB). The exact phase returned UNKNOWN on reference-06 after 30.506 s wall despite the two earlier full solutions with a 30 s solver limit; Go returned 1343 and local search improved to 1345. This is a search miss, not an infeasibility proof: the frozen full witness remains valid. Thus the previous 7/7 exact batch is not a reliability guarantee. Reference-07 reached full coverage but its comfort result is worse than the earlier independent quality run's partial schedule; fixed dates, different incumbents and finite solver budgets matter. No comfort optimum is claimed.

Fallback tests: reference-06 with a deliberately shortened 1-second exact budget returned UNKNOWN, retained and improved the Go candidate to 1345/1362, then reduced the paired gap from 21240 to 16040 minutes; all validation passed, 29.953 s wall. Known-shortage large-03 skipped exact search, improved Go 857 to the proven upper bound 859/864 (5 unavoidable missing baths), then reduced gap from 15650 to 6570 minutes in the comfort pass; validation passed, 15.247 s wall. Its existing API search status remains search_exhausted; the diagnostic proof is logged separately. Next improvement should focus on reproducibility and robustness of exact search on reference-06 (bounded repeated strategies/seeds, independent holdouts, common overall deadline), not change frozen witnesses. Optional/fixed-session parity and actual VPS performance still untested. No commit or deployment.

Reproduce from backend (PowerShell; read-only certificates, no production database):

```powershell
docker build -f Dockerfile.cpsat-experiment -t clinic-schedule-cpsat-reference:local .
$dir = (Resolve-Path optimizer/reference_cases).Path
docker run --rm --cpus=4 --memory=512m --memory-swap=512m --network=none --mount "type=bind,source=$dir,target=/app/optimizer/reference_cases,readonly" -e CLINIC_CP_REFERENCE_VERIFY=1 clinic-schedule-cpsat-reference:local sh -c './cpsat-benchmark -test.v -test.run ^TestCPVerifyReferences$ -test.timeout=90s'
foreach ($case in @('reference-01','reference-02','reference-03','reference-04')) {
    foreach ($mode in @('go','adaptive','quality')) {
        docker run --rm --cpus=4 --memory=512m --memory-swap=512m --network=none --mount "type=bind,source=$dir,target=/app/optimizer/reference_cases,readonly" -e CLINIC_CP_REFERENCE_BLIND=1 -e "CLINIC_CP_REFERENCE_CASE=$case" -e "CLINIC_CP_BENCH_MODE=$mode" clinic-schedule-cpsat-reference:local sh -c './cpsat-benchmark -test.v -test.run ^TestCPBlindReference$ -test.timeout=90s'
        if ($LASTEXITCODE -ne 0) { throw "Reference test failed: $case $mode" }
    }
}
```

Reproduce all ten cases from backend (PowerShell):

```powershell
docker build -f Dockerfile.cpsat-experiment -t clinic-schedule-cpsat-adaptive:local .
foreach ($i in 1..10) {
    $case = 'large-{0:D2}' -f $i
    docker run --rm --cpus=4 --memory=512m --memory-swap=512m --network=none -e "CLINIC_CP_BENCH_CASE=$case" -e CLINIC_CP_BENCH_MODE=adaptive clinic-schedule-cpsat-adaptive:local
    if ($LASTEXITCODE -ne 0) { break }
}
```

### Connected-capacity packing and repeated dense-reference validation

Added two benchmark-only controls to `optimizer/cpsat_compact.py`:

- `CLINIC_CP_BENCH_SEED` sets the CP-SAT random seed (default `1`, range 0..2147483647).
- `CLINIC_CP_BENCH_PACKING=1` adds redundant necessary connected-capacity bounds for each patient/day and room/day. It subtracts the applicable fixed/global occupancy and breaks, then bounds total selected duration and the number of intervals at each duration threshold by the remaining contiguous free segments. The existing `NoOverlap`, medical, weekly, interval, date and start-domain constraints remain in force. Both controls are opt-in; defaults and the production handler are unchanged.

The seed/worker-only 15-second experiments on `reference-06` (workers 1/2/4, seeds 1/2) all returned `UNKNOWN` without an incumbent. With packing enabled, 2 workers and a 30-second exact budget also returned `UNKNOWN`. With packing enabled, 4 workers and seed 1, four independent exact-only trials all found and independently validated `1362/1362` in 9.821, 6.208, 5.687 and 5.796 seconds. This is four observed successes, not a general guarantee.

The next blind batch used the same frozen seven references, sequentially, with `extended-quality`, packing enabled, 4 workers, seed 1, 4 CPU quota, 512 MiB RAM, no extra swap and no network. The saved witness was mounted read-only and was loaded only after each search. All seven exact phases returned `OPTIMAL` at the full room upper bound; all seven results passed the normal Go candidate validator, `referenceValidate` (including `jointAudit`), and certificate fingerprint/full-count checks. Every fixed-count comfort pass was accepted as non-worsening. Results:

| Reference | Placed / demand | Exact status | Gap before min | Gap after min | Final mean gap min | Final P90 min | Search wall s | Peak MiB |
|---|---:|---|---:|---:|---:|---:|---:|---:|
| 01 | 618/618 | OPTIMAL | 22480 | 2880 | 16.18 | 60 | 7.130 | 231.66 |
| 02 | 771/771 | OPTIMAL | 24010 | 7300 | 41.71 | 110 | 6.677 | 145.32 |
| 03 | 937/937 | OPTIMAL | 29030 | 9410 | 44.18 | 100 | 6.945 | 159.83 |
| 04 | 1236/1236 | OPTIMAL | 50680 | 11630 | 28.86 | 90 | 7.757 | 203.70 |
| 05 | 872/872 | OPTIMAL | 22630 | 11230 | 64.17 | 130 | 7.646 | 143.18 |
| 06 | 1362/1362 | OPTIMAL | 20330 | 15790 | 55.60 | 120 | 13.934 | 207.36 |
| 07 | 1817/1817 | OPTIMAL | 50050 | 43350 | 116.85 | 220 | 12.425 | 240.72 |
| **Total** | **7613/7613** | | **219210** | **101590** | | | **62.515** | **240.72 max** |

The paired generated daily-gap reduction was 117620 minutes (53.66%). These are gaps between generated appointments, not direct measurements of actual patient waiting; lunch is included in the gap metric. Comfort is `FEASIBLE`, not proven optimal. The high P90 and mean on reference-07 show that full coverage is not the end of quality work. Search wall time includes the room diagnostic, exact phase, comfort pass and benchmark-internal validation performed before the timer is read; it excludes container startup and the final independent reference audit/certificate read. Peak is the cgroup peak for each individual container; the maximum was 252416000 bytes (240.72 MiB), below the 512 MiB limit. No VPS measurement.

After the batch, `TestCPVerifyReferences` independently revalidated all seven frozen certificates. All seven JSON SHA-256 hashes were unchanged from the frozen values recorded above. The blind tests did not provide certificate dates, times or hints to the optimizer.

#### Known-shortage regression and packing trade-off

The `large-03` fixture has 864 mandatory sessions and an independent room relaxation proving an upper bound of 859/864: five bath sessions are unavoidable omissions. Exact-full search is correctly skipped when this shortage is proven. Two sequential runs with packing enabled (4 workers, seed 1) each returned 858/864: five proven unavoidable baths plus one unresolved bath. The remaining local phases did not improve the count; comfort preserved 858 and reduced its own paired gap (13750 to 6300 minutes in the first run; 13750 to 6530 in the second). The API status remains `search_exhausted`; the one additional omission is not proved impossible.

A control run with packing disabled and the same worker/seed/resource settings reached 859/864, matching the independent upper bound, through the `room-times` neighborhood. This single control demonstrates search-path sensitivity; it does not establish that packing makes the model unsound or that the no-packing configuration is more reliable. The packing inequalities are intended as necessary redundant bounds, but they change the CP-SAT search path and can reduce the best partial incumbent found within the finite budget. Keep packing benchmark-only until repeated infeasible/near-capacity comparisons and dedicated model-level checks establish whether its trade-off is worthwhile. Do not enable it globally or interpret 858/864 as a new capacity proof.

Added `test_existing_rules_with_packing` to `optimizer/test_cpsat_compact.py`, reusing assertions for distribution, absence/busy/weekly limits, fixed sessions, relaxing-first order, same-room exclusivity, prerequisite alternatives, rolling weekly limits, other-admission occupancy and global blocks. All 21 Python tests passed both with packing enabled and with default packing disabled (2.282 s and 2.258 s respectively). The test source was bind-mounted read-only into the existing local image for these runs.

The attempted image rebuild after adding this Python test did not complete: Docker Hub returned `401 Unauthorized` while resolving `python:3.11-slim-bookworm`. No source-code change to the optimizer was pending in that rebuild; the previously built `clinic-schedule-cpsat-packing:local` image was used for the blind benchmarks, and the updated Python test directory was bind-mounted for unit tests. Full `go test ./... -count=1`, `go vet ./...` and `git diff --check` passed after the test addition. No commit, deployment, production-handler change or working database write.

Reproduce the packed blind batch from `backend` (read-only certificates):

```powershell
$dir = (Resolve-Path optimizer/reference_cases).Path
foreach ($i in 1..7) {
    $case = 'reference-{0:D2}' -f $i
    docker run --rm --cpus=4 --memory=512m --memory-swap=512m --network=none --mount "type=bind,source=$dir,target=/app/optimizer/reference_cases,readonly" -e CLINIC_CP_REFERENCE_BLIND=1 -e "CLINIC_CP_REFERENCE_CASE=$case" -e CLINIC_CP_BENCH_MODE=extended-quality -e CLINIC_CP_BENCH_PACKING=1 -e CLINIC_CP_WORKERS=4 -e CLINIC_CP_BENCH_SEED=1 clinic-schedule-cpsat-packing:local sh -c './cpsat-benchmark -test.v -test.run ^TestCPBlindReference$ -test.timeout=120s; r=$?; echo PEAK_BYTES; cat /sys/fs/cgroup/memory.peak; exit $r'
    if ($LASTEXITCODE -ne 0) { throw "Reference test failed: $case" }
}
```

## Repeated seed and packing comparison (2026-12-02)

The existing `clinic-schedule-cpsat-packing:local` image was used with the current `optimizer` directory bind-mounted read-only. All trials were sequential, with 4 CPU quota, 512 MiB RAM, no swap, no network and four CP-SAT workers. The seven frozen reference certificates were mounted with the optimizer directory and read only after each blind search. No source model or production setting was changed for these experiments.

### Blind exact-feasibility matrix

Ran all seven references for seeds 1, 2 and 3, with connected-capacity packing both disabled and enabled. Each unhinted exact-feasibility search had a 15-second solver budget; room-bound integration and partial maximization were disabled. Every successful schedule passed the application validator, `jointAudit`, and the frozen certificate fingerprint/full-count check.

| Seed | Packing OFF | Packing ON |
|---:|---:|---:|
| 1 | 6/7 (reference-06 UNKNOWN) | 7/7 |
| 2 | 5/7 (reference-06 and 07 UNKNOWN) | 7/7 |
| 3 | 6/7 (reference-07 UNKNOWN) | 7/7 |
| **Total** | **17/21** | **21/21** |

All four OFF failures were `UNKNOWN` after the time budget. Their frozen certificates independently prove that the original inputs are feasible, so these are search misses, not infeasibility results. All 21 ON runs returned `OPTIMAL` for the feasibility model and produced full validated schedules. This status says nothing about comfort optimality. Successful wall times were 0.697–6.898 s without packing and 0.692–10.396 s with packing; timed-out runs took about 15.6 s. Peak cgroup memory was 246,685,696 bytes OFF and 257,867,776 bytes ON, below the 512 MiB limit.

On this fixed feasible holdout set, packing improved the observed full-schedule recovery from 17/21 to 21/21. Three seeds are still a small experiment and do not establish a general reliability guarantee.

### Partial-course direct maximization

To test the packing trade-off on courses with proven room shortages, ran direct unhinted maximization for three seeds and both packing settings. Each run used a 15-second solver budget, `MAX_ONLY=1` and the independent room bounds. Every returned candidate passed the Go validator.

| Case | Demand | Independent upper bound | Packing OFF (seeds 1/2/3) | Packing ON (seeds 1/2/3) |
|---|---:|---:|---:|---:|
| large-03 | 864 | 859 | 857 / 858 / 857 | **859 / 859 / 859** |
| large-10 | 1236 | 1230 | 1207 / 1203 / 1200 | 1209 / 1212 / 1198 |
| 653-blocked | 653 | 650 | 648 / 648 / 647 | **650 / 650 / 650** |

Packing reached the proven upper bound on every large-03 and 653-blocked trial; the corresponding solver status was `OPTIMAL`. On large-10 it was mixed: the best packed result was 1212, while seed 3 produced 1198 versus 1200 without packing. None of the large-10 results reached its upper bound. The room shortages remain five, six and three respectively; the residual gaps in the returned candidates are not additional proofs of infeasibility.

### Hybrid incumbent-preserving comparison

Repeated the same 18 combinations using the benchmark hybrid: first run and validate the Go incumbent, then send it as an advisory hint to CP-SAT with a 15-second budget, retaining whichever validated candidate has the larger count. All 18 final candidates passed Go validation.

| Case | Go incumbent | Packing OFF (seeds 1/2/3) | Packing ON (seeds 1/2/3) | Upper bound |
|---|---:|---:|---:|---:|
| large-03 | 857 | 858 / 859 / 859 | **859 / 859 / 859** | 859 |
| large-10 | 1222 | 1228 / 1228 / 1226 | 1226 / 1228 / 1227 | 1230 |
| 653-blocked | 649 | 650 / 650 / 650 | 650 / 650 / 650 | 650 |

With a Go hint, both settings reached the upper bound on all 653-blocked trials. Packing reached the large-03 upper bound in all three seeds; without packing, seed 1 stopped one session below it. The large-10 results were effectively tied and did not show a consistent packing advantage. Its best hybrid result remains 1228/1236, two below the room upper bound of 1230; no claim is made that those two are impossible.

Together, the exact and partial experiments support keeping packing available for controlled search, especially exact feasibility and the large-03-like room bottleneck. They do not support enabling it globally: its effect on large-10 partial search varies by seed, and the earlier adaptive packed runs on large-03 still returned 858 while a no-packing control reached 859. Preserve the best validated incumbent and keep packing opt-in pending broader clinical-input comparisons.

### Repeated reference-07 comfort pass

Ran `extended-quality` six times on reference-07, using seeds 1–3 with packing OFF and ON. The exact phase had a 15-second budget; the fixed-date/fixed-count comfort phase had its existing 5-second budget. All accepted comfort candidates preserved the exact patient/procedure/date/duration assignments, passed the independent validators, and did not worsen any patient-day gap. The comfort solver status was `FEASIBLE` in every accepted run, not a proof of comfort optimality.

| Seed | Packing | Exact phase | Placed | Gap before min | Gap after min | Reduction min | Final mean gap min | Final P90 min |
|---:|---|---|---:|---:|---:|---:|---:|---:|
| 1 | OFF | OPTIMAL | 1817/1817 | 46710 | 39440 | 7270 | 106.31 | 200 |
| 1 | ON | OPTIMAL | 1817/1817 | 50050 | 40860 | 9190 | 110.13 | 210 |
| 2 | OFF | UNKNOWN; Go fallback | 1784/1817 | 31270 | 25470 | 5800 | 68.47 | 160 |
| 2 | ON | OPTIMAL | 1817/1817 | 47550 | 41370 | 6180 | 111.81 | 200 |
| 3 | OFF | UNKNOWN; Go fallback | 1784/1817 | 31270 | 26000 | 5270 | 69.89 | 160 |
| 3 | ON | OPTIMAL | 1817/1817 | 47720 | 40200 | 7520 | 108.36 | 200 |

Packing recovered the full reference-07 schedule in all three seeds; without packing, the 15-second exact search did so once. The two OFF fallbacks retained 1784 validated appointments and the comfort pass improved their own paired gaps, but those partial results are not comparable to full-course comfort. For the three full packed schedules, the final mean daily gap was 108.36–111.81 minutes and P90 was 200–210 minutes. These are generated-appointment gap metrics, include breaks, and are not measurements of actual patient waiting. The paired reductions are 6,180–9,190 minutes per run; no fairness or comfort-optimality claim follows.

### Input and time-grid edge cases

Added Python tests for an empty mandatory course and for rejecting optional procedures as compact-model input. The empty model returns zero appointments and zero missing sessions; the application handler separately rejects an empty course instead of reporting successful generation. Existing Go tests verify that `mandatoryCoursePlans` removes optional sessions before mandatory optimization and that the optional pass only fills gaps between mandatory anchors. Existing compact-model regressions cover fixed sessions and patient absences with packing both OFF and ON.

Added an off-grid rejection case to `TestCourseOptimizerRejectsInvalidResults`. The general Go validator still permits a non-grid start only when it continues a same-patient mandatory session contiguously; `TestCourseValidationPreservesContiguousNonGridDurations` covers that exception. The CP-SAT model remains grid-only, and its neighborhood/comfort paths reject an incumbent containing unrepresentable off-grid appointments. This is a known conservative limitation: CP-SAT cannot reproduce every valid off-grid chain generated by the Go scheduler.

`TestEmptyCourseCannotReportSuccessfulGeneration` and the real-database preview harness require `CLINIC_TEST_DATABASE_URL` or a disposable snapshot; they were not rerun in this phase. No working database was accessed or modified for these edge-case checks.

After the experiments, all seven frozen certificates again passed `TestCPVerifyReferences`, and all seven JSON SHA-256 hashes matched the values recorded before the trials. Python regression tests passed 23/23 with packing OFF and 23/23 with packing ON. `go test ./... -count=1`, `go vet ./...` and `git diff --check` passed. No database writes, commit, deployment or production setting change occurred.

## Read-only preview hardening (2026-12-02)

The schedule-generation handler now starts every `preview=true` request in a PostgreSQL `SERIALIZABLE READ ONLY` transaction. Preview skips both advisory write locks and the normal replacement `DELETE`; instead, the occupied-slot query filters the exact set of replaceable planner-generated rows that normal generation deletes. Manually protected rows remain visible. Legacy protected appointments that need a missing procedure association are associated in memory during preview, without issuing the `UPDATE`. The response returns before the insert batch and schedule-report write. Normal non-preview generation retains its existing write transaction and replacement behavior.

The real-snapshot preview test accepts an explicit `CLINIC_CP_SNAPSHOT_DSN` only with `CLINIC_CP_LIVE_READONLY=1`, restricts that mode to the local `clinic-schedule-db-1:5432` container, and sets `default_transaction_read_only=on` on its pool. The test checks that setting and compares the full appointment fingerprint before and after the handler call. The default path still requires the disposable `clinic-cpsat-real-test-db` host.

Added `TestCPPreviewReadOnlyPreservesProtectedOptionalAbsenceAndOffGridOccupancy` for a disposable PostgreSQL schema. It seeds a replaceable generated mandatory appointment, a manually protected optional appointment, a patient absence, an off-grid external room interval and two later room blocks. The test asserts that preview removes only the replaceable row from solver occupancy, preserves the protected optional booking, passes the absence and off-grid busy interval into CP-SAT, places the two mandatory sessions in the only remaining windows, and leaves the appointment fingerprint unchanged. The test source compiles and the ordinary Go suite, `go vet` and `git diff --check` pass.

An earlier attempt to restore a real-data snapshot and an earlier Docker-hosted integration test command were blocked by the execution safety layer before execution. Subsequently the integration tests were run successfully using a dedicated, **synthetic** disposable PostgreSQL 17 database (`clinic_cpsat_preview`), served only at `127.0.0.1:55433`, with per-test transient schemas. The test database uses disposable in-memory storage; it is not a copy of the clinic's records. This is a genuine database-backed test, but is not a live clinical-data preview.

The new test `TestCPPreviewReadOnlyPreservesProtectedOptionalAbsenceAndOffGridOccupancy` passed with both a separately validated deterministic CP-SAT-format candidate and the **real compact Python CP-SAT solver**. It verifies that an absent first day is skipped; a 09:05–09:55 external room block is retained; automatically generated mandatory occupancy is excluded for preview replacement; a protected optional session remains fixed; and all two required sessions fit exactly at 10:00 and 11:00 the following day. Both the complete appointment fingerprint and the absence of persisted schedule reports are checked after the request. The paired Python `test_preview_off_grid_occupancy_protected_optional_and_absence` also passed with packing ON and OFF.

Added `TestCPPreviewReadOnlyKeepsLegacyProtectedMandatory`. A two-session mandatory treatment has one manually protected, older row whose `source_procedure_id` is NULL. The handler accounts for the protected session, associates its procedure only in memory, invokes CP-SAT for the one remaining session, and returns 2/2 mandatory sessions without updating the protected row. This database-backed test passed twice: once using the same Go-side independent CP-SAT result validator with a predefined candidate, and once invoking the real Python CP-SAT solver. Both runs verify the original appointment fingerprint and that the legacy association stays NULL in storage. The two integration tests explicitly refuse database names other than `clinic_cpsat_preview` or unexpected database hosts/ports.

For the real Python solver runs from the Windows Go tests, a short-lived local Go test proxy forwarded only the optimizer's JSON stdin to `clinic-schedule-cpsat-packing:local` with `--network=none`, mounting the current optimizer sources read-only. The Python subprocess had no database connection or credentials; the Go process connected exclusively to the disposable PostgreSQL database. Each real CP-SAT preview returned and independently validated 2/2 mandatory sessions.

Ten database-backed Go integration regressions passed together: both new CP preview tests, manually protected out-of-hours handling, mandatory/optional anchor enforcement, pairwise absence relocation, absence relocation preview, impossible absence rollback, rejection of absences on protected sessions, persistence of absences across plan edits, and existing schedule regeneration with protected sessions. `go test ./... -count=1`, `go vet ./...` and `git diff --check` passed. Python unittest discovery passed 24/24 with default packing OFF and 24/24 with global packing ON. All temporary test schemas were removed. No source database write, commit, push or deployment took place; the working database's count of 675 non-cancelled appointments was unchanged between read-only checks.

Reproduce the database portion with a **fresh disposable** PostgreSQL instance on the dedicated local port (never point `CLINIC_TEST_DATABASE_URL` at the working clinic database):

```powershell
docker run -d --name clinic-cpsat-unit-db -p 127.0.0.1:55433:5432 --tmpfs /var/lib/postgresql/data:rw,noexec,nosuid,size=512m -e POSTGRES_USER=clinic_schedule -e POSTGRES_PASSWORD=unit-test-only -e POSTGRES_DB=clinic_cpsat_preview postgres:17-alpine
$env:CLINIC_TEST_DATABASE_URL = 'postgres://clinic_schedule:unit-test-only@127.0.0.1:55433/clinic_cpsat_preview?sslmode=disable'
go test ./cmd/api -run '^TestCPPreviewReadOnly' -v -count=1
docker rm -f clinic-cpsat-unit-db
```

Set `CLINIC_CP_PREVIEW_TEST_SOLVER=1`, `CLINIC_OPTIMIZER_PYTHON` and `CLINIC_OPTIMIZER_SCRIPT=optimizer/cpsat_compact.py` to run the same tests with a Python/OR-Tools executable available locally or through a temporary no-network process proxy. Default test mode uses a predefined candidate and exercises all server and validation steps without requiring OR-Tools on the host.

The real-data copy/preview remains unexecuted because source-data restore and direct live preview were blocked. Therefore the current evidence supports a safe, independently checked **synthetic PostgreSQL preview candidate**; it does not establish full-course performance or correctness on the 13 actual admissions. The existing seven frozen synthetic references remain the evidence for larger full-course CP-SAT results.

## Thirty new course stress matrix (2026-12-02)

Added opt-in `TestCP30Benchmark` in `cmd/api/course_cpsat_30_benchmark_test.go`, `optimizer/benchmark30.ps1` and `optimizer/benchmark30_aggregate.ps1`. There are exactly 30 **new, deterministic synthetic inputs**: 1/2/3/5/8 periods of 7 days per patient, crossed with 2/4/6/8/10/12 patients. Source profiles alternate between the existing standard and linked clinical fixtures. Each case varies prescribed mandatory counts via a documented 0.65/0.85/1.00/1.15/1.30 load multiplier, together with staggered arrivals, absences and immutable external room blocks. Requested counts are limited by the original weekly frequency and minimum spacing requirements, and linked target counts never exceed required distinct preparation counts. No medical duration, weekly restriction, prerequisite or other scheduling rule was weakened. These synthetic input counts are for stress-testing only, not treatment recommendations.

Algorithm: benchmark-only **extended-quality** = independent room capacity relaxation, short full-demand CP-SAT search if shortage unproved, validated Go fallback, hinted partial CP-SAT, room-fixed/room-times/patient-dates neighborhoods, and an accepted-only fixed-date/count comfort pass. An optional `CLINIC_CP_30_REFINE_SECONDS=30` runs a longer hinted CP-SAT maximizer **only when the validated incumbent is still below the independent upper bound**, retains a candidate only if it increases the count, then optionally reruns comfort. Unknown solver statuses do not establish impossibility. Every completed result underwent `validateGeneratedCourse` **and** the separate `jointAudit`, and placement/upper-bound arithmetic was checked before any result was recorded.

All trials were sequential, isolated by Docker container, with 4 CPU quota, 512 MiB RAM, no swap/network/database, 4 CP-SAT workers and bind-mounted current optimizer sources. Three initial configurations were compared: 30 cases with packing ON/seed 1/exact 15 s; 9 unresolved cases with packing OFF/seed 2/exact 30 s; 9 unresolved cases with packing ON/seed 3/exact 30 s. Finally all 9 unresolved cases received another pass with packing ON/seed 4/exact 15 s plus at most 30 s of hinted maximization. The total **57/57** runs passed independently. The consolidated per-case report selects the largest count, then lowest generated daily-gap total at the same count, then the faster equivalent result. Each case has one selected validated schedule **count** from a single run; results are not summed from different candidates within the same course.

| Periods (weeks) | Courses | Patients per course | Mandatory demand | Best placed | Proven unavoidable | Unresolved |
|---:|---:|---|---:|---:|---:|---:|
| 1 | 6 | 2/4/6/8/10/12 | 922 | 882 | 38 | 2 |
| 2 | 6 | 2/4/6/8/10/12 | 1900 | 1890 | 10 | 0 |
| 3 | 6 | 2/4/6/8/10/12 | 2841 | 2788 | 52 | 1 |
| 5 | 6 | 2/4/6/8/10/12 | 4941 | 4817 | 102 | 22 |
| 8 | 6 | 2/4/6/8/10/12 | 8437 | 7834 | 509 | 94 |
| **All** | **30** | **2–12** | **19041** | **18211** | **711** | **119** |

Best-of-trials coverage is **18,211/19,041 = 95.64%** of all requests and **18,211/18,330 = 99.35%** of the independent upper-bound sum. Sixteen courses are fully placed; **23 of 30** meet their upper bound (including seven with a proven capacity deficit). The remaining seven contain 119 unproven omissions: course-03 (2), course-18 (1), course-20 (13), course-23 (1), course-24 (8), course-29 (24), course-30 (70). The 711 proved missing sessions are impossibilities of these synthetic resource profiles; the 119 remaining misses are **not** proof of infeasibility. The two most demanding profiles (10/12 patients × 8 weeks) account for 94 of those 119 unresolved.

The first 30-case pass took **358.664 measured seconds** (mean 11.955 s per course, median 7.259 s, P90 30.691 s, max 34.539 s). Nineteen of the selected results were found in individual runs under 10 s before the refinement passes. The average time for the selected winning run is **18.692 s**, but this excludes earlier unsuccessful attempts to improve the same course. **All 57 trial wall times total 1252.762 s** (about 20.9 minutes), excluding Docker startup and script aggregation; the greatest observed cgroup peak was **344.52 MiB**, under the 512 MiB limit. Separate phases have finite budgets, so these are not hard 15-second end-to-end deadlines. All selected comfort passes were independently checked; gap metrics count generated-appointment intervals including lunch, not actual waiting or proven comfort optima.

The optional longer hinted refinement improved the best total from 18,108 to **18,211** sessions (+103) while preserving independently checked incumbents. In particular, course-10 and course-15 reached their proven upper bounds, and the two largest 8-week cases improved from 2023 to 2056 and 2303 to 2356 sessions. This supports an adaptive latency policy: stop on full or independently proved maximum results, and allocate extra search time only to unresolved cases. It does not imply every input can be fully completed, or that the global optimum will be found under a finite deadline.

Detailed **input plus result for every course** is preserved in `optimizer/benchmark30_results/final_best_refined/report.md`, with `best.json`, `best.csv`, `summary.json` and each original run's log and configuration file. Reproduce the batch from backend PowerShell with `& .\optimizer\benchmark30.ps1 -RunName your_unique_run -ExactSeconds 15 -Packing 1 -Seed 1`; reproduce the targeted long refinement with `-Indices @(3,10,15,18,20,23,24,29,30) -RunName your_unique_refine -ExactSeconds 15 -Packing 1 -Seed 4 -RefineSeconds 30`. Reaggregate selected run directories via `benchmark30_aggregate.ps1` and a new output name. No application database access or write, production optimizer switch, commit, push or deployment was performed.

## Targeted recovery and independent patient bounds (2026-12-02)

The next experimental stage retained the previous 57 validated trial records and added 14 successful benchmark trials. The optional compact time-unit mode uses exact integer units relative to each workday's start, with minute-level filtering of admissible starts against immutable occupancy and breaks. All mandatory fixture durations are divisible by ten minutes; incompatible durations or time steps are rejected. The default remains one minute. The exact-start Boolean model is a separate diagnostic with explicit grid and input guards, patient and room slot exclusivity and medical constraints; its two course-03 runs returned FEASIBLE 123 and 124, not global proofs.

Independent bounds now include room-only, joint patient/room date/segment and per-patient daily-pattern relaxations. The patient model uses unrestricted integer minutes, earliest-finish dominance over feasible subsets of a patient's daily procedures, relaxation-first order, distinct preparations, rolling weeks and minimum spacing; it ignores other patients' generated room bookings. Same-course fixed occupancy is explicitly unsupported. Exact per-patient maxima can be summed, with full demand as the conservative fallback for unproved patients. A combined daily-pattern/room-segment relaxation was also tested; it did not tighten the previously proven joint maxima on the remaining six cases. Bounds are combined by the minimum of valid upper bounds, never by adding potentially overlapping shortages.

The original joint diagnostic proved course-18 upper 797. The new per-patient diagnostic proved course-03 upper 124 (all six patient maxima OPTIMAL, including patient 6 at 19/21) and course-20 upper 620 (patients 1 and 2 exact maxima 171/173 and 133/136; patient 3 remains unproved; patient 4 exact 158/158). Course-03's validated certificate matches the input fingerprint and attains this maximum. Course-20's 612 placements leave eight unresolved; FEASIBLE incumbents in the relaxation are not counted as real appointments or proofs.

For targeted recovery, the new window repair wrapper freezes all generated sessions outside a calendar-date window and includes them in demand, rolling frequency and spacing constraints. The original full course is independently validated after reconstruction; only count-improving candidates replace the incumbent, then the comfort pass can improve daily gaps without changing patient/procedure/date assignments. The runner now saves full synthetic schedule certificates and input SHA-256, can load prior certificates for refinement, and refuses overwriting certificates. Historical records without complete certificates are retained as count/metric evidence, not reconstructed as hints.

| Case | Demand | Previous best | Compressed 10-min | 14-day repair | 21-day repair | Final proven upper | Unresolved |
|---|---:|---:|---:|---:|---:|---:|---:|
| course-03 | 126 | 124 | 124 | — | — | 124 | 0 |
| course-18 | 828 | 797 | — | — | — | 797 | 0 |
| course-20 | 625 | 612 | 612 | 612 | — | 620 | 8 |
| course-23 | 1128 | 1101 | 1101 | 1101 | — | 1102 | 1 |
| course-24 | 1670 | 1586 | 1590 | 1591 | 1593 | 1594 | 1 |
| course-29 | 2241 | 2056 | 2067 | 2071 | 2073 | 2080 | 7 |
| course-30 | 2748 | 2356 | 2356 | 2384 | 2389 | 2426 | 37 |

The selected best-of-71 results now contain **18,268/19,041** mandatory procedures (95.94%); **719** proven unavoidable omissions and **54** unresolved, compared with 18,211 placed, 711 proven omissions and 119 unresolved before this stage. This is 57 added real assignments and eight additional proven omissions; 25/30 courses attain their proven upper bounds, 16/30 are fully placed, and 99.71% of the combined independent upper-bound sum is attained. The unresolved goal below 30 has not yet been reached. The largest remaining gap is course-30 (37).

Run directories: `compressed10_pack1_seed4` (six cases, same 15s exact/30s refine budgets), `window14_from_compressed_seed5` (five cases, packing ON, up to six 14-day windows at 4s each), `window21_from_window14_seed6` (three cases, packing OFF, up to six 21-day windows at 5s each). All run with 4 CPU quota, 512 MiB RAM, no network. The proof logs are in `joint_diagnostic`, `joint_daily_patterns`, `patient_bound03_20`, and `independent_grid03`; the final consolidated report is `benchmark30_results/final_best_windows21/report.md`, alongside `best.json`, `best.csv`, `summary.json` and `certificate-audit.log`. The aggregator now accepts explicit successful diagnostic logs, checks demand and available fingerprints, and retains the original room upper separately. For the historical course-18 record without a fingerprint, the deterministic fixture was rebuilt unchanged; no historical hash equality is asserted.

The initial 30-case latency is still the historical mean 11.955 s, median 7.259 s, P90 30.691 s; the targeted stage does not establish an improved first-pass latency. All 71 benchmark trials accumulated 1831.552 measured wall seconds, excluding proof diagnostics and process startup outside the measured tests. The selected winning-run mean of 13.575 s includes incremental window repairs that already have an incumbent and is not an end-to-end latency estimate. The largest observed peak across those benchmark runs is 344.52 MiB. Some proof and benchmark processes ran concurrently, so their wall times are not isolated speed-comparison measurements. On course-30 the 14-day repair added 28 sessions in 36.76 s, the following 21-day repair added five in 42.61 s. The worst patient's completion improved from 70.79% in the compressed certificate to 78.09% in the final repair certificate; this is a measured fairness metric, not an optimized fairness guarantee.

Validation: 14/14 new benchmark witnesses re-opened from disk, matched their exact input hashes and counts, and passed both independent Go checks. Python unittest discovery passed 51/51 with packing OFF and ON; Go full tests, vet, diff check and all seven frozen reference certificate audits passed. The seven frozen file hashes are unchanged. All new modes remain experimental; no database access, production switch, commit, push or deployment was performed. The fresh real-data read-only preview remains unexecuted.

## Disjoint patient-day neighborhoods and stronger bounds (2026-12-02)

The prior 71-trial best set (18,268/19,041, 54 unresolved) was extended with ten additional independently validated trials. New search modes are opt-in; the production scheduler and existing default compact settings are unchanged.

* Mask repair releases whole patient-days, either three selected calendar weeks or a subset of complete patient stays plus a shared week. Unreleased appointments count towards demand, spacing and rolling frequency and remain immutable within that repair. A separate independently audited best incumbent is preserved while equal-cardinality intermediate schedules can be explored to escape plateaus.
* Target-room repair releases dates for one or two rooms ranked by their remaining independently bounded capacity, together with prerequisite-linked procedure series; other dates are frozen but times can be rescheduled. Weighted mask repair ranks patients by prescription deficits weighted by the remaining room capacity, retaining a small weight for patients in saturated rooms to permit exchanges.
* Optional maximal daily time-feasible subset selectors and LP linearization strengthen the compact search without replacing its actual interval constraints. The daily-pattern bound uses unrestricted integer minutes and maximal feasible patient-day subsets, then couples patient dates through room segment duration/threshold constraints and independent room/patient caps. Only exact OPTIMAL maximization or INFEASIBLE of an unrestricted minimum-count decision is aggregated as additional combined proof; FEASIBLE incumbents and restricted decision failures are not proofs.

| Case | Demand | Prior best | New best | Prior upper | New upper | Remaining unresolved |
|---|---:|---:|---:|---:|---:|---:|
| course-20 | 625 | 612 | 613 | 620 | 613 | 0 |
| course-23 | 1128 | 1101 | 1101 | 1102 | 1102 | 1 |
| course-24 | 1670 | 1593 | 1593 | 1594 | 1593 | 0 |
| course-29 | 2241 | 2073 | 2080 | 2080 | 2080 | 0 |
| course-30 | 2748 | 2389 | 2414 | 2426 | 2426 | 12 |

The patient-only pattern diagnostic proved course-20 upper 618; the coupled room/patient pattern model then proved OPTIMAL 613 (4.231 s wall), matching its new audited 613 certificate. The coupled decision model with all dates unrestricted proved INFEASIBLE at target 1594 on course-24 (3.673 s wall), so its existing audited 1593 is optimal. Course-29 attained its unchanged room upper bound 2080. Course-23 target feasibility returned UNKNOWN for unrestricted search and INFEASIBLE only for a restricted neighborhood; its remaining gap is still unresolved. The combined diagnostic did not tighten the course-30 bound.

Course-30 progression: 2389 -> 2408 (mask, seed7, 56.80 s) -> 2409 (room-target, seed9, 58.47 s) -> 2413 (mask plus daily patterns, seed10, 63.69 s) -> 2414 (weighted mask, seed11, 54.40 s). Course-29 room-target repair added seven sessions in 19.24 s; course-20 mask repair added one in 39.77 s. These are incremental budgets starting with certified incumbents, and some runs shared host resources. They are not first-pass speed comparisons. On course-30 the worst patient's completion increased from 78.09% to 84.27% across these saved solutions, while total gaps changed from 43,740 to 38,830 minutes. Fairness has not yet been optimized as a separate objective, and some individual patients' counts decreased as aggregate count improved.

Final selected best-of-81: **18,301 / 19,041** (96.11%), **727** proven unavoidable omissions, **13** unresolved, **99.93%** of the combined upper-bound sum 18,314. 28/30 courses attain their proven maximum, 16/30 are fully placed. Relative to the prior stage: 33 additional placements, eight additional proven omissions, 41 fewer unresolved. Relative to the original 57-trial benchmark: 90 additional placements, 16 additional proven omissions, unresolved 119 -> 13. The interim goals of fewer than 30 unresolved and at least 27 certified maximum courses are met. Historical first-pass mean remains 11.955 s; no new speedup claim. Total measured wall time of the 81 benchmark trials is 2249.281 s, excluding independent proof diagnostics and process startup. Maximum observed benchmark memory peak remains 344.52 MiB under the 512 MiB limit.

New run directories: `mask_from_window21_seed7`, `mask20_from_window14_seed8`, `room_target_from_mask_seed9`, `mask_pattern30_seed10`, `weighted_mask30_seed11`, `target23_seed7`, `mask_pattern23_seed11`. Proof logs: `patient_pattern_stage2/bounds.log`, `combined_pattern_stage2/bounds.log`, `combined_pattern_stage2/course24-decision.log`. The aggregate accepts the combined exact decision record only when the target, INFEASIBLE status and upper arithmetic agree; an unsuccessful/unknown decision is ignored. Full results: `benchmark30_results/final_best_targeted_stage2/{report.md,best.csv,best.json,summary.json,certificate-audit-success.log}`. The first certificate audit exposed a Windows PowerShell single-result object rather than array; the reader now supports historical single-result objects and the runner serializes an array explicitly. No historical result file was rewritten. The rerun passed all ten new persisted certificates with input fingerprints and both independent Go validators.

Validation: Python 59/59 with packing OFF and ON, Go full suite, vet, diff check, seven frozen certificate audits and their unchanged hashes. No DB, production switch, commit, push or deployment. Real-data read-only preview remains outstanding. The remaining two unresolved courses are 23 and 30; no global optimality is claimed for them.

## Unified bounded search, final target recovery and fairness (2026-12-02)

The previous best-of-81 was extended with 33 audited trials (30 fresh unified courses, two course-23 date-master runs, one focused course-30 recovery). On course-23 the unrestricted date/window master, with necessary patient-day patterns, room caps, spacing and preparation constraints, proves target 1102 INFEASIBLE. The guarded input has ten-minute durations and no same-course fixed appointments, so all valid Go starts, including contiguous continuations, lie on the grid. This establishes maximum 1101 with the validated witness. The separate course-30 unrestricted segment-coupled relaxation proves 2426 INFEASIBLE; adding necessary relaxing-first prefix/suffix room workload cuts proves 2425 INFEASIBLE (23.424 s solve, 28.291 s wall), hence upper 2424. The midpoint target 2420 was UNKNOWN; no stronger conclusion is drawn.

Focused exact local repair releases selected complete calendar days ranked by unmet series and residual room quotas. It preserves every other appointment and all demand, spacing and rolling-frequency constraints. It added three sessions to the 2414 incumbent (76.130 s wall, one CPU) and returned 2417, independently audited. No restricted-search status is a global proof. Course-30 remains unresolved by seven.

Final best-of-114: **18,304/19,041 (96.13%)**, 730 proven unavoidable omissions, seven unresolved, 18,311 certified aggregate upper, **99.96% of upper**, 29/30 courses attain their bound and 16/30 are fully placed. The original room upper for course-30 is 2426; the combined bound is 2424. Raw focused trial quoted the latter, so aggregation explicitly classifies it as a combined-bound run and requires the matching proof log rather than treating it as a room bound. No historical trial file was rewritten. The authoritative aggregate is `benchmark30_results/final_best_unified_stage3_verified/`. Total measured wall time across the 114 count/comfort trials is 2791.214 s, excluding separate proof diagnostics and process startup. The maximum among recorded memory peaks is 344.52 MiB; the focused trial does not record a memory peak.

The opt-in Go benchmark coordinator in `course_cpsat_unified_benchmark_test.go` computes independent room caps, reuses them for compact search, attempts short exact feasibility if there is no known shortage, obtains and audits a Go fallback, then uses hinted CP-SAT. When a gap remains it attempts a bounded joint proof and alternates targeted room/date-mask repairs; the best audited incumbent is retained across failures and timeout. A final comfort pass is constrained by the same overall context deadline. Cached caps are explicitly disabled in residual window repair, which changes the input counts. This is an experimental synthetic coordinator, not the deployed scheduler.

Fresh 30-course run, seed 1, ten-minute units, adaptive packing/seed changes, 45-second coordinator budget, 4 CPU and 512 MiB per container, no saved incumbents and no network:

| Stage | Placed | Mean s | Median s | P90 s | Max s | Courses at strongest independently proven upper |
|---|---:|---:|---:|---:|---:|---:|
| Original first complete run | 18101 | 11.955 | 7.259 | 30.691 | 34.539 | 22 |
| Unified initial phase | 18059 | 3.943 | 1.377 | 9.090 | 10.924 | 19 |
| Unified complete run | 18230 | 14.572 | 3.790 | 44.426 | 45.079 | 23 |
| Historical best-of-114 | 18304 | — | — | — | — | 29 |

The initial phase omits extended recovery, independent combined proof and final comfort; its time is not directly comparable to a complete run. The full unified run improves placements by 129 over the original first run, but its mean and P90 are longer. It matches the historical best count on 23/30 cases and is 74 sessions below the best aggregate. Nineteen full runs finish within 10 seconds, 27 initial phases within 10 seconds. The fresh run's max observed peak is 259.68 MiB. Some independent diagnostics ran concurrently with the fresh batch; these are measured observed wall times, not isolated equal-budget speed claims. The 45-second context covers the coordinator, while final audit/serialization may slightly exceed it. New per-case results, all 30 certificates, comparison and independent audit: `benchmark30_results/unified45_fresh/` (including `comparison/report.md`). Reproduce with `& .\optimizer\benchmark30.ps1 -Indices @(1..30) -RunName unique_unified_run -TimeUnitMinutes 10 -UnifiedSeconds 45`.

Fairness is a separate opt-in, fixed-cardinality max-min experiment. A strictly greater minimum completion fraction n/d would require every patient i to receive at least floor(n*demand_i/d)+1 sessions. If their sum exceeds the fixed total, a validated witness at n/d proves the max-min optimum without relying on restricted-search statuses. Greedy legal transfers can reach that arithmetic ceiling; otherwise a guarded exact interval solver optimizes the ratio. This metric gives all prescribed mandatory sessions equal count weight, not clinical priority weights; aggregate deficit concentration and comfort optimality are not proven. The final time-only pass preserves the exact patient/procedure/date/duration multiset and never increases any patient-day gap relative to its fairness input.

| Case | Fixed count | Worst patient before | Worst patient after | Total gap before fairness (min) | After fairness | After comfort | P90 before → final (min) |
|---|---:|---:|---:|---:|---:|---:|---:|
| 29 | 2080 | 201/224 (89.73%) | 227/245 (92.65%) | 38830 | 40170 | 34940 | 180 → 170 |
| 30 | 2417 | 180/213 (84.51%) | 187/213 (87.79%) | 39080 | 41350 | 37920 | 160 → 150 |

Both minimum fractions are arithmetically optimal at their fixed counts: a strictly higher fraction would require 2082 and 2418 appointments respectively. Course-30 cardinality is not yet globally optimal. Course-29 fairness and comfort took 9.149 s and 6.065 s; at 2417, course-30's 24 legal transfers reached the arithmetic ceiling in 0.951 s, then comfort took 6.157 s. The final comfort solver is FEASIBLE, not proven globally optimal. The fairness redistribution can reduce some better-served patients' counts even while improving the worst ratio. Results and audited final certificates are separate from the count/comfort-only historical aggregator: `fairness29_30_comfort_seed13_retry` (course29) and `fairness30_2417_comfort_seed20` (course30), under benchmark30_results. The intermediate fairness results retain before/after counts and all patient ratios. The previous fairness experiment at 2414 is retained.

Proof logs: `target23_date_master_proof_seed8/course-23.log`, `combined_pattern_stage3/segment-target2426.log`, `combined_pattern_stage3/order-windows-target2425.log`. Focused recovery: `focused_segment30_seed19/repair-retry.log`. Some unsuccessful initial compilation/shell/guard attempts are retained as logs and were not counted as solver trials. The unified coordinator and all fairness, comfort, and recovery strategies remain experimental; no production optimizer switch, real database access, commit, push, or deployment was performed. The full real-data read-only preview remains outstanding.

Final validation: Go full suite, `go vet`, `git diff --check`, Python unittest discovery 70/70 with packing OFF and ON, all seven frozen reference certificate audits and unchanged SHA-256 hashes passed. All 30 fresh unified certificates and the new focused and target certificates were reopened and audited; fairness and comfort certificates passed their independent Go audits. The seven remaining sessions are neither proven impossible nor found within the tested budgets.

## Adaptive read-only API preview (2026-12-02)

The experimental coordinator is now available through the actual API preview path, explicitly enabled with `CLINIC_COURSE_PREVIEW_OPTIMIZER=adaptive-cp-sat`. Normal generation and the ordinary Dockerfile are unchanged. The coordinator retains the best independently validated schedule, even if a subprocess fails or times out. Its 20-second context leaves headroom under the HTTP server's 30-second write timeout; audit and serialization can add a small overrun. This is not a measured real-data HTTP latency guarantee.

Room names are mapped to opaque ASCII aliases using Go's existing room equivalence relation, without mutating the original inputs or weakening validation. This also enables room diagnostics for Cyrillic names while preserving distinctions such as `Straße` versus `STRASSE`. Room bounds have a shared 2.5-second diagnostic budget; only completed exact bounds are used, with the remaining demand retained conservatively. Go fast generation has an adaptive budget and any partial schedule is independently validated before reuse. The final version adds a short global Go improvement phase before hinted CP-SAT, followed by bounded local improvement and comfort where appropriate. Experimental subprocess configuration is isolated from normal generation.

Fresh synthetic matrix, 30 courses, 4 CPU quota and 512 MiB per container, no saved incumbents:

| Run | Placed | Gap to historical proven upper | Mean s | Median s | P90 s | Max s | Peak MiB |
|---|---:|---:|---:|---:|---:|---:|---:|
| Original first complete run | 18101 | 210 | 11.955 | 7.259 | 30.691 | 34.539 | 299.82 |
| Unified 45-second run | 18230 | 81 | 14.572 | 3.790 | 44.426 | 45.079 | 259.68 |
| Preview v2 | 17356 | 955 | 10.654 | 7.344 | 19.557 | 20.165 | 230.69 |
| Preview v3 | 18032 | 279 | 10.825 | 7.629 | 19.981 | 20.278 | 216.09 |
| Historical best-of-114 | 18304 | 7 | — | — | — | — | — |

The original preview trial (`adaptive_preview20_fresh`) failed to obtain a validated schedule on course-30 (29/30 succeeded). The subsequent v2 and v3 runs both passed all 30 courses. V3 adds 676 appointments over v2, reduces the observed P90 relative to the original baseline, but places 69 fewer appointments than the baseline and 198 fewer than the unified 45-second run. Sixteen courses finish within 10 seconds, 16 are fully placed, and 20 attain the strongest previously proven upper bound. Mean initial phase: 5.697 s for 17976 appointments; the fast Go fallback alone produces 15275 in 0.594 s mean, and the global Go improvement raises this to 17941. Of 70 solver calls, 65 return validated responses. Course-30 retains its audited Go incumbent (2266) when both solver calls fail to return usable responses; its historical witness is 2417. The historical best-of-114 is unchanged (18304/19041; 730 proven omissions, seven unresolved). No speedup at equal cardinality is established, and the goal of under 10 seconds mean with no loss of completeness remains unmet.

Three PostgreSQL integration cases passed using a disposable database and internal network: protected optional session with patient absence and off-grid occupancy; legacy protected mandatory session; Cyrillic room shortage (3/4, proven upper 3). Real CP-SAT returned usable results in the first and third cases. The data fingerprints remain unchanged; ordinary generation did not invoke the experimental preview. Temporary database/network resources were removed. The Go suite, vet, Python tests 71/71 with packing ON and OFF, all seven frozen reference certificate audits and the independent reopening of all 30 saved v2 and v3 certificates passed.

Results: `benchmark30_results/adaptive_preview20_v3/`, including `comparison/{summary.json,per-case.csv}` and `certificate-audit.log`; integration log: `benchmark30_results/preview_integration_v3/integration.log`. Reproduce with `& .\optimizer\benchmark30.ps1 -Indices @(1..30) -RunName unique_preview_run -TimeUnitMinutes 10 -Preview`. Comparison script: `optimizer/benchmark30_compare_preview.ps1`. Separate `Dockerfile.cpsat-preview` is prepared but has not been built; tests used the existing local experimental image. The real clinical database has not been accessed and the real-data preview remains outstanding. No production switch, commit, push or deployment. Keep the new mode opt-in until completeness and real-data validation improve.

## Further bounded-preview trials and isolated read-only server (2026-12-02)

Two additional fresh 30-case exploratory passes ran with the same 4-CPU / 512-MiB / network-none container limits, seed 1, ten-minute solver units, and no saved incumbent. All cases returned independently validated schedules. Results are observations under local host load, not controlled speedups:

| Run | Placed / 19,041 | Mean wall s | Maximum wall s | Peak MiB |
|---|---:|---:|---:|---:|
| v3 reference | 18,032 | 10.825 | 20.278 | 216.09 |
| v6 parallel room diagnostic / Go improvement | 18,036 | 11.069 | 20.218 | 220.99 |
| v7 large-course local window repair | 18,001 | 11.443 | 20.021 | 216.76 |

The v6 trial overlapped independent room diagnostics and Go incumbent improvement on large cases. It improved course-29 from 2020 to 2023 and course-30 from 2266 to 2276, but worsened some other courses, adding only four sessions in aggregate while increasing mean wall time. The v7 trial used targeted date windows on large overloaded courses; the larger model startup and search cost did not reliably improve the incumbent, and aggregate count regressed by 35 relative to v6. Neither trial met 18,230 fresh placements or mean at most 10 s. Exact historical upper bounds and best-of-114 remain unchanged. Raw evidence: `benchmark30_results/adaptive_preview20_v6_full30/` and `benchmark30_results/adaptive_preview20_v7_largeonly_full30/`. The Python window-repair code is retained for separate experiments, but the Go coordinator calls it only with `CLINIC_CP_PREVIEW_WINDOW_REPAIR=1`; ordinary preview defaults to the previously validated search path. Each returned candidate still requires Go validation.

To prepare for separately authorized clinical read-only experiments, `CLINIC_PREVIEW_ONLY_SERVER=1` selects an isolated server configuration. It requires `CLINIC_COURSE_PREVIEW_OPTIMIZER=adaptive-cp-sat`, skips startup migrations and catalog seeding, exposes only `GET /healthz` and `POST /v1/schedules/generate`, and rejects generation requests unless `preview=true` before opening a transaction. The preview transaction itself uses PostgreSQL `READ ONLY` and returns before appointment/report persistence. Existing normal startup and routes remain unchanged without this opt-in. Route/configuration rejection has an isolated Go test.

Actual clinical testing still requires explicit separate authorization. The proposed safe setup is a separate process bound to loopback or a restricted network, a PostgreSQL role granted only the needed SELECT permissions, and no migration capability; avoid logging or persisting raw patient inputs, appointment payloads, and solver stderr. Before a real clinical preview, check the schema/role compatibility and capture only aggregate counts, validated violations and latency after data minimization. Do not connect to the working database or enable ordinary generation as part of synthetic benchmarking.

The separate experimental API image was built locally as `clinic-schedule-cpsat-preview:local` from `Dockerfile.cpsat-preview`. Offline container checks confirmed OR-Tools 9.15.6755, nonroot `app` execution, and the API startup path requiring `DATABASE_URL` with the preview-only flags. The no-database startup check exits with the expected missing-DSN error; it is not an HTTP smoke test against a database. The full Go suite, `go vet`, route/configuration tests, and diff whitespace check passed after read-only startup changes. No container was started against clinical data.

## Hoisted room comparisons in first-pass Go search (2026-12-02)

The fresh v8 run, launched before this optimization, placed 18,029/19,041 in 11.097 s mean. Profiling a fresh, independently audited course-30 preview for 20.43 s (CPU samples 9.01 s) identified repeated Unicode room comparisons as the dominant Go cost: `findPatientSlots` 4.11 s cumulative CPU, `globalFindMinute` 3.21 s, `sameRoom` 3.82 s, and `roomKey` 3.16 s (cumulative figures overlap and must not be added). Profile: `benchmark30_results/preview_go_profile30/go-cpu.pprof`.

The existing daily packer now calculates the set of occupied intervals conflicting with each task's patient or room **once per call**, instead of invoking `sameRoom` for every candidate start. The global Go search similarly computes each procedure's normalized room key once per date/minute search and once per recursive pair-packing step. No schedule constraints, priorities, time-slot choices, room equivalence semantics or acceptance validation were relaxed. Regression tests cover Cyrillic case/space equivalence, the distinct Go Unicode folds `Straße` vs `STRASSE`, same-patient occupancy, organization-wide closures, and empty-room semantics. The performance-only change also affects the ordinary Go packer; its existing functional tests remain green.

New **single fresh pass**, no saved certificates or hints, the same 30 synthetic courses, 4 CPU quota, 512 MiB, no network, seed 1, ten-minute units, 20-second preview coordinator:

| Run | Placed / 19,041 | Gap to historical upper 18,311 | Mean s | Median s | P90 s | Max s | Peak MiB |
|---|---:|---:|---:|---:|---:|---:|---:|
| v8 before room prefilter | 18,029 | 282 | 11.097 | 7.371 | 20.072 | 20.661 | 213.97 |
| **v9 with room prefilter** | **18,103** | **208** | **10.262** | **5.994** | **19.367** | **20.248** | **221.05** |

All 30/30 v9 schedules passed independent Go validation and `jointAudit`, then all 30 saved certificates were reopened and independently validated against exact synthetic fingerprints. The improvement is **+74 mandatory placements** and **0.835 s lower observed mean time** relative to v8. v9 also places two more appointments than the older 18,101 baseline with a much shorter P90. Seventeen of 30 v9 cases complete within ten seconds; 16 are fully placed and 20 attain the strongest historical proven upper. The best-of-114 offline historical result remains 18,304, and the proposed fresh-run targets of 18,230 and ten seconds mean are still unmet.

The v9 first-phase mean is 4.537 s, initial Go fallback mean 0.076 s, and initial Go plus global improvement places 17,997 appointments. Across 75 CP-SAT calls, 68 yielded validated responses; 238 exact room-diagnostic rows were returned. In the **v9 full-matrix pass**, course-29 placed 2,042/2,241 (previous v8: 2,020), and course-30 placed 2,302/2,748 (previous v8: 2,266). The separate preceding paired v9 trial reached 2,044 and 2,321 on those courses respectively; the difference is observed run-to-run variability, not a guaranteed new best for one preview.

A subsequent opt-in v10 trial gave courses 29–30 two additional seconds of Go restarts and skipped their unrestricted hinted CP stage. It retained 2,042 and 2,302 placements, but took 20.24 s and 20.39 s respectively, slower than the full v9 observations of 19.17 s and 18.88 s. This alternative was **rejected and removed from the coordinator and benchmark switches**. Its trial files remain at `benchmark30_results/adaptive_preview20_v10_go_focus_2930/` as negative evidence. No trial's better validated incumbent was replaced, and restricted/timeout outcomes were never promoted to proof.

Evidence: `benchmark30_results/adaptive_preview20_v8_full30/`, `benchmark30_results/adaptive_preview20_v9_room_prefilter_full30/`, and its `comparison/{summary.json,per-case.csv}`. Reproduce a fresh run with `& .\optimizer\benchmark30.ps1 -Indices @(1..30) -RunName unique_preview_run -TimeUnitMinutes 10 -Preview`. The full Go suite, `go vet`, targeted Unicode and patient-occupancy regression tests, saved-certificate audits, and whitespace check passed. No clinical database, deployment, ordinary production scheduler switch, commit or push was involved.

The post-prefilter course-30 CPU profile (`benchmark30_results/preview_go_profile30_v9/go-cpu.pprof`) found a new hotspot in `fastWeeklyAllowed` (1.42/6.37 sampled CPU seconds), which was still checking each of seven rolling windows separately. A mathematically equivalent thirteen-day counter passed 1,000 boundary/date comparisons with the original seven-window implementation and the full Go suite. However, in a new bounded 29–30 trial it placed 2,027 and 2,307 appointments in 19.45 and 19.48 seconds, while the full v9 pass had 2,042 and 2,302 in 19.17 and 18.88 seconds. Neither the aggregate of these two courses nor observed latency improved, and CP-SAT response variability affected the results. The weekly-counter optimization was therefore **reverted** to preserve the v9 configuration. Negative evidence: `benchmark30_results/adaptive_preview20_v11_weekly_counter_2930/`. More controlled trials would be needed to show an actual speed improvement; no global optimality or equal-count speedup is claimed.

Final post-revert verification: `go test ./... -count=1`, `go vet ./...` and `git diff --check` passed. The v9 matrix's thirty persisted certificates and the v10 pair were reopened and checked with independent Go reference validation and matching input SHA-256 fingerprints. Python unittest discovery completed **73/73 tests** for both packing OFF and ON in an isolated, network-disabled Docker container. Benchmark-specific temporary executable files were removed; all original and new result directories were retained. Normal application containers and the clinical database were untouched.

## Sparse frozen CP-SAT neighborhood trials (2026-12-02, continued)

The bounded v9 course-30 preview sometimes spent 6–7 seconds on a hinted full CP-SAT model that returned no validated response, then roughly five seconds on a room-target neighborhood that also returned no usable response. For a neighborhood, ordinary `cpsat_compact.py` creates optional date/interval variables for every eligible procedure/date pair and *afterwards* freezes dates of unchanged series to their incumbent values. To reduce model size without changing valid neighborhood schedules, an **opt-in only** `CLINIC_CP_BENCH_SPARSE_FROZEN=1` Python mode omits those already-forbidden dates before constructing the model. The Go coordinator enables it for room-target, room-times, room-fixed and patient-dates phases only when `CLINIC_CP_PREVIEW_SPARSE_FROZEN=1` is explicitly provided. The synthetic harness exposes `-SparseFrozen`. The default v9 preview path remains unchanged.

The new `released_neighborhood_series` helper shares the same prerequisite-closure/release rules between prefilter and neighborhood fixing. Preserved dates still have their original intervals and room/patient constraints; every incumbent start must be fully representable or the neighborhood is rejected. A Python regression covers fixed other-room dates, linked preparation/target series, patient-date release, and rejection of off-grid incumbents. Each solver result still passes independent Go schedule validation and `jointAudit`; an early-pruned CP-SAT model is **never** considered proof of global infeasibility.

| Fresh synthetic configuration | Mandatory placements / 19,041 | Mean wall s | P90 s | Peak MiB | Validated |
|---|---:|---:|---:|---:|---:|
| v9 reference | **18,103** | 10.262 | 19.367 | 221.05 | 30/30 |
| v12 opt-in sparse frozen (full matrix) | 18,083 | **10.060** | 19.340 | **211.25** | 30/30 |

v12 improved observed average time by 0.202 s and peak memory by 9.8 MiB but placed 20 fewer mandatory appointments. An earlier independent 29–30 *paired* v12 run placed 2,046 and 2,330 appointments, yet the 30-case single fresh pass placed 2,023 and 2,302 on those same courses. This illustrates variability of short-budget CP-SAT calls; the paired gain is not a reliable full-pass improvement. Full evidence: `benchmark30_results/adaptive_preview20_v12_sparse_full30/` including `comparison/{summary.json,per-case.csv}`; paired trial: `benchmark30_results/adaptive_preview20_v12_sparse_2930/`. Both runs had per-case 4-CPU/512-MiB/network-none isolation, seed 1, grid 10 minutes and no saved incumbent.

One additional isolated v13 trial used `CLINIC_CP_PREVIEW_SKIP_HINT_LARGE=1` to skip the unrestricted hinted CP attempt for overloaded courses with at least 2,000 required sessions, giving room-target neighborhoods earlier access to the remaining time. It **regressed**: course-29 placed 2,020 and course-30 placed 2,302, at 20.770 and 20.264 seconds respectively. Both independently passed `jointAudit`, but the bypass was removed from Go and the harness immediately after the test. Negative evidence: `benchmark30_results/adaptive_preview20_v13_direct_room_2930/`.

Verification after removing the unsuccessful phase bypass: `go test ./... -count=1`, `go vet ./...`, `git diff --check`, and independent reopening of all 30 v12 and both v13 saved certificates using original synthetic input SHA-256 fingerprints all succeeded. Python unittest discovery passed **75/75 tests** in both packing configurations. v12 stays explicitly opt-in for further experimentation; v9 remains the preferred fresh-preview configuration. The targets of 18,230 in a single fresh pass and mean at most ten seconds are still unmet. No real database connection, deployed change, production flag switch, commit or push occurred.

Other fresh **paired** presolve experiments were completed without altering the default preview mode. A complete-inactive-hint variation (`benchmark30_results/adaptive_preview20_v13_complete_hint_2930/`) placed 2,026/2,302 in 20.197/19.934 s on courses 29/30, versus 2,042/2,302 in 19.17/18.88 s for the full v9 observations. An opt-in reduced-presolve/probing variation (`CLINIC_CP_PREVIEW_FAST_PRESOLVE=1`, `-FastPresolve`; results `benchmark30_results/adaptive_preview20_v14_fast_presolve_2930/`) placed 2,026/2,332 in 19.701/20.880 s. The latter improved course-30 cardinality by 30 over the full v9 run but regressed course-29 by 16 and exceeded 20 seconds observed wall time on course-30. These paired trials are **not** evidence of a complete-matrix improvement or equal-count speedup and neither configuration was promoted to the default. Both pairs' saved certificates reopened and passed independent Go/reference validation.

## Repeated fresh v15: sparse frozen + reduced presolve (2026-12-02)

Combining the frozen-date pruning with a smaller CP-SAT presolve/probing portfolio substantially improved the fresh 20-second synthetic preview. The two knobs change **model representation and search effort only**: pruning removes optional date choices already fixed to zero in a restricted neighborhood; limiting presolve iterations and probing never removes clinical/resource constraints. Every accepted result still passes Go `validateGeneratedCourse` and benchmark `jointAudit`, and all existing capacity-proof distinctions remain unchanged.

Both full 30-case passes used seed 1, fresh inputs, no saved incumbent, packing ON, ten-minute CP time unit, one isolated network-disabled Docker container per course, 4 CPU and 512 MiB quota. The repeat deliberately used a new output directory. The available evidence shows comparable settings and two completed valid runs, not a formally controlled equal-cardinality speedup:

| Run | Placed / 19,041 | Gap to proven upper 18,311 | Mean s | Median s | P90 s | Max s | Peak MiB | 30-case audit |
|---|---:|---:|---:|---:|---:|---:|---:|---|
| v9 previous preview | 18,103 | 208 | 10.262 | 5.994 | 19.367 | 20.248 | 221.05 | PASS |
| **v15 first fresh** | **18,154** | **157** | **8.107** | 3.702 | 18.257 | 20.066 | 251.29 | PASS |
| **v15 repeat fresh** | **18,149** | **162** | **8.665** | 4.218 | 18.649 | 20.349 | 251.59 | PASS |

Compared with v9, both new runs gained **46–51 mandatory appointments** and reduced mean wall time by **1.597–2.155 s**. Nineteen courses finished within 10 seconds in each v15 run, compared with 17 for v9. Both had 16/30 fully scheduled courses and 21/30 at their strongest historical proven upper (v9: 20/30). The proposed mean <=10 s target was attained twice; the 18,230 fresh placement target is still 76–81 appointments away. Historical best-of-114 remains 18,304 actual validated appointments and the strongest aggregate upper bound remains 18,311. No proof follows from either individual preview timeout.

Course-29 placed 2,047 then 2,048 (v9: 2,042; proven upper 2,080). Course-30 placed 2,331 in both passes (v9: 2,302; proven upper 2,424). Accordingly 125–126 of the remaining 157–162 gap appointments belong to these two courses. The synthetic worst patient's completion on course-30 rose from 64.607% in v9 to 70.968% in both v15 passes, while the course-29 worst ratio remained 79.911%. The sum of measured patient-day waiting gaps across the matrix fell from 265,240 minutes in v9 to 257,820 and 257,750 minutes in v15; these are *observed* aggregates with different total appointment counts, not an equal-cardinality comfort optimum.

The selected **experimental preview only** now enables the combined v15 knobs by default through `previewCompactModelOptions`. Either can be explicitly turned off with `CLINIC_CP_PREVIEW_SPARSE_FROZEN=0` or `CLINIC_CP_PREVIEW_FAST_PRESOLVE=0`; the benchmark harness deliberately sets disabled values unless `-SparseFrozen -FastPresolve` are supplied. Search changes are restricted to the compact CP-SAT script, with fast presolve only for courses of at least 1,000 appointments and never for exact or comfort phases. Regular generation remains governed by its existing configuration and never selects this preview unless `CLINIC_COURSE_PREVIEW_OPTIMIZER=adaptive-cp-sat` is separately enabled. No deployment or switch in a running service was performed.

Results and independently validated certificates: `benchmark30_results/adaptive_preview20_v15_sparse_presolve_full30/` and `benchmark30_results/adaptive_preview20_v15_sparse_presolve_repeat30/`, each with `comparison/{summary.json,per-case.csv}`. Reproduce with `& .\optimizer\benchmark30.ps1 -Indices @(1..30) -Preview -SparseFrozen -FastPresolve -TimeUnitMinutes 10 -Seed 1 -RunName unique_v15_run`. Both 30-case saved matrices were reopened with `TestCP30SavedCertificates`, exact synthetic fingerprints and the independent reference auditor. `go test ./... -count=1`, `go vet ./...` and `git diff --check` passed. Python unittest discovery passed 74/74 in each packing mode with both knobs enabled, and the baseline-off suite passed as well. The three initially failing frozenDates assertions under globally enabled sparse pruning were confined to the count of eliminated model equalities, not to schedule validity; baseline-model tests now explicitly disable pruning and the sparse-specific test verifies the smaller variable/equality counts and identical clinical assignments.

This is **synthetic evidence only**. Real clinical data read-only validation still needs separate explicit authorization and a SELECT-only database role. No live database, production deployment, commit or push occurred.

### Additional independent v15 replay and API smoke validation

A third fresh 30-course replay, `benchmark30_results/adaptive_preview20_v15_repeat_full30/`, independently placed **18,153/19,041** mandatory sessions in **8.556 s mean**, **4.144 s median**, **18.804 s P90**, **20.055 s maximum**, with **251.75 MiB** peak observed memory. Nineteen courses were at most ten seconds, 16/30 were fully placed, and 21/30 attained their strongest historical upper. Its 30 saved certificates passed fingerprint checks and independent Go reference validation, as did the first and other repeat matrices. Three v15 fresh results are therefore **18,154, 18,153 and 18,149**; all have mean time below ten seconds and all pass 30/30 independent audits. The two repeat benchmark processes partly overlapped on the host; their measured latency is not an isolated controlled speed comparison.

The v15 API preview was also exercised against a **disposable synthetic PostgreSQL database**, in a dedicated temporary Docker network. All three actual HTTP-handler integration fixtures passed: protected optional appointments with absences and off-grid occupancy; legacy protected mandatory appointments; and the Cyrillic room-capacity shortage. Existing calendar fingerprints were unchanged, incomplete preview persisted no report, and the ordinary generation path never used the experimental optimizer. Evidence: `benchmark30_results/preview_integration_v15/integration.log`. The disposable PostgreSQL container, internal network and test binary were removed afterwards. No live clinical database was accessed.

An isolated experimental API Docker image, `clinic-schedule-cpsat-preview:v15-local`, built successfully using `Dockerfile.cpsat-preview`; offline checks verified the unprivileged `app` runtime, packaged compact solver and OR-Tools 9.15.6755. This image is a local experimental artifact, not a deployed service. Production containers and the ordinary scheduling workflow remained unchanged. Before real clinical validation, follow `REAL_DATA_READONLY_VALIDATION.md` and obtain separate explicit authorization.

## Longer cardinality search and bounded fairness recovery (2026-12-02)

The v15 first phase on courses 29/30 had a strong but incomplete independently validated Go incumbent, a 5 s hinted full CP search, then a 3 s local room-target improvement. It subsequently spent around 3 s in fixed-cardinality waiting-time refinement while **mandatory sessions remained below the diagnostic upper bound**. The experimental `CLINIC_CP_PREVIEW_CARDINALITY_FOCUS` policy reallocates that final time to the primary objective. On courses with at least 2,000 requested mandatory sessions it extends the first room-target local solve from 3 to 5 solver seconds and skips the comfort phase while below the diagnostic upper. It changes no medical, occupancy, spacing, weekly, protected-appointment or prerequisite constraints; candidate acceptance still requires complete independent Go validation. Smaller courses retain the previous sequence.

All trials used fresh synthetic inputs, seed 1, packing ON, 10-minute compact units, network-disabled per-case Docker isolation with 4 CPU and 512 MiB quota. Every returned course passed `validateGeneratedCourse` and the separate `jointAudit`; persisted certificates retain original input fingerprints. The two 30-case v16 cardinality-focused runs were independent fresh passes with no saved incumbents.

| Fresh run | Mandatory placed / 19,041 | Gap to proven upper 18,311 | Mean s | P90 s | Max s | Peak MiB |
|---|---:|---:|---:|---:|---:|---:|
| v15 repeat reference | 18,149 | 162 | 8.665 | 18.649 | 20.349 | 251.59 |
| **v16 first** | **18,173** | **138** | **7.589** | **17.303** | **19.336** | 252.95 |
| **v16 repeat** | **18,162** | **149** | **7.770** | **17.301** | **18.702** | 252.10 |
| v20 cardinality + greedy fairness | 18,157 | 154 | 7.821 | 17.423 | 18.760 | 251.87 |

The two v16 runs place 13–24 more appointments than the cited repeat v15 run, and both have lower observed mean latency. Twenty and nineteen of 30 cases, respectively, completed within ten seconds; 16/30 were fully scheduled, and 21/30 attained their strongest historical proven upper in each run. Course-29 placed 2,050 in both, versus a proven upper of 2,080. Course-30 placed 2,346 and 2,335 versus a proven upper of 2,424. The first v16 total is the strongest **fresh bounded 20-second preview** seen in these experiments. It remains 57 below the proposed 18,230 target; neither timeouts nor restricted local solves are global cardinality proofs. CPU contention and CP-SAT nondeterminism can alter results at fixed seed; do not claim a deterministic improvement guarantee.

Three targeted alternatives were rejected after independently audited **paired 29–30** trials. Releasing the two highest residual-demand rooms simultaneously (v17, `adaptive_preview20_v17_pair_rooms_2930`) placed 2,046/2,326, inferior to single-room v16's paired 2,050/2,346. Extending the original room-target CP solve to seven seconds (v18, `adaptive_preview20_v18_long_room_2930`) placed 2,051/2,346 with increased wall time of 18.18/19.39 s; the marginal one appointment does not justify the latency. Targeting the second ranked room instead (v19, `adaptive_preview20_v19_second_room_2930`) placed 2,035/2,309. The v17–v19 switches were removed from Go and the benchmark harness, while their trial results and validated certificates remain saved.

At unchanged cardinality, v16's decision to skip comfort increased the **observed** aggregate patient-day waiting gap: 260,240 min in the v16 repeat versus 257,750 min in v15 repeat. Course-30's least-completed patient went from 70.968% of mandatory demand in v15 repeat to 69.758% in v16 repeat despite the higher total placement count. The user-specified priority of mandatory count over fairness and waiting is preserved; these secondary regressions motivated a short bounded fairness recovery pass.

The v20 experiment adds `CLINIC_CP_FAIR_GREEDY_ONLY=1` and a 0.75-second cap on the Python fairness transfer heuristic (`CLINIC_CP_FAIR_GREEDY_SECONDS`). The existing `cpsat_fairness.py` transfer search reassigns original room/day/time slots between eligible patients; it cannot delete or add an appointment. Both patients' local plans are checked, the inventory is preserved, and the Go caller additionally requires exactly the same count, full independent course validation, and a **strictly better exact worst completion fraction**. It uses the short remaining preview budget only after the main cardinality search on large incomplete, fully representable, unprotected scopes. On failure, timeout, or nonimprovement the validated original incumbent remains. This quick mode does not claim global max-min optimality.

| Course and trial | Mandatory placed | Worst patient's exact completion (reported %) |
|---|---:|---:|
| 29: v16 first / repeat | 2,050 / 2,050 | 79.911 / 79.911% |
| 29: v20 paired / full | 2,047 / 2,048 | **90.155 / 91.071%** |
| 30: v16 first / repeat | 2,346 / 2,335 | 69.355 / 69.758% |
| 30: v20 paired / full | 2,346 / 2,334 | **83.568 / 78.873%** |

Both v20 paired and full results passed independent audits, and the fairness phase returned `IMPROVED` with the same appointment count it received. Cross-run count differences (18,157 vs 18,162/18,173) originate in the earlier bounded search, not in a replacement of a better incumbent. The full v20 run had 30/30 valid courses and mean 7.821 s, retaining the <10 s target. The fairness redistribution did **not** minimize patient waiting: aggregate patient-day gaps increased from 260,240 min in v16 repeat to 262,870 min in v20 full, with a different total count. Further comfort refinement at fixed count and preserved fairness is therefore still outstanding.

The explicitly selected experimental adaptive preview now defaults to the v16 cardinality policy on courses with at least 2,000 mandatory sessions and the v20 short greedy fairness recovery where eligible. Each can be disabled separately via `CLINIC_CP_PREVIEW_CARDINALITY_FOCUS=0` and `CLINIC_CP_PREVIEW_FAIR_GREEDY=0`. The synthetic benchmark harness deliberately defaults these switches to OFF unless `-CardinalityFocus -FairGreedy` are supplied, so baseline controls remain reproducible. Reproduce v20 with `& .\optimizer\benchmark30.ps1 -Indices @(1..30) -Preview -SparseFrozen -FastPresolve -CardinalityFocus -FairGreedy -TimeUnitMinutes 10 -Seed 1 -RunName unique_v20_run`.

Evidence: `benchmark30_results/adaptive_preview20_v16_cardinality_full30/`, `adaptive_preview20_v16_cardinality_repeat30/`, `adaptive_preview20_v20_fair_greedy_2930/`, `adaptive_preview20_v20_fair_greedy_full30/` and their comparisons and certificates. All 30-course certificates and the rejected paired trials were reopened with original SHA-256 input fingerprints and independent Go reference validation. Go suite/vet, Unicode room equivalence tests and Python regression tests of the pure greedy mode passed; full verification after selecting experimental defaults is recorded separately below. No real database connection, production optimizer flag switch, deployment, commit or push was performed.

Final verification after selecting the v20 experimental defaults: `go test ./... -count=1`, `go vet ./...`, and `git diff --check` passed. Python unittest discovery passed **75/75** in both packing configurations with sparse-frozen and reduced-presolve enabled. The independent saved-certificate test accepted both complete v16 matrices, the complete v20 matrix, and each rejected paired v17/v18/v19 trial. A fresh local API image `clinic-schedule-cpsat-preview:v20-local` built successfully from the separate `Dockerfile.cpsat-preview`; offline checks confirmed the `app` (nonroot) image user, Python 3.11.18 and presence of the updated compact and fairness solver scripts. The ordinary backend Dockerfile, live containers and database were not changed.

## Opt-in bounded waiting-time improvement after fairness (2026-12-03)

The v20 cardinality focus skips Python `quality-times` while the mandatory count is below the diagnostic upper. A new **opt-in** `CLINIC_CP_PREVIEW_COMFORT_AFTER_FAIRNESS=1` (`-ComfortAfterFairness` in `benchmark30.ps1`) tests a one-second Python quality pass only if over 2.7 s remain, and a cheaper Go `comfort-greedy` pass if over 0.85 s remain. The default for this extra post-fairness optimization remains **off**; existing v20 behavior and normal Go generation remain unchanged. The Go pass considers up to 40 earlier-grid starts for appointments following a same-patient daily gap, for at most 0.5 s and with a deadline reserve. It validates each candidate against the complete independent Go clinical/resource rules, preserves the patient/procedure/date/duration multiset, permits no increase of any patient-day gap, and accepts only strictly lower total waiting. The coordinator also checks count and exact worst-patient fraction before promotion; timeout and rejection retain the validated incumbent. Fixed same-course appointments are excluded from this optimization. Neither method changes the first cardinality search's budget. No global comfort optimality is claimed.

All fresh trials used synthetic inputs only, seed 1, packing ON, ten-minute time unit, isolated Docker containers with 4 CPU, 512 MiB and no network. The first pair (`adaptive_preview20_v21_comfort_after_fairness_2930`) found no time to run Python quality. The second pair (`adaptive_preview20_v22_greedy_comfort_2930`) unintentionally placed the Go phase inside the Python quality condition, so neither improvement mechanism ran: these are retained negative diagnostic results. The corrected pair (`adaptive_preview20_v23_greedy_comfort_2930`) ran Go comfort on course 29 (accepted) and course 30 (retained). Every case passed `jointAudit` and persisted a certificate.

| Fresh complete run | Mandatory / 19,041 | Mean wall s | P90 s | Max wall s | Peak MiB | Total patient-day waiting min | Joint audit |
|---|---:|---:|---:|---:|---:|---:|---|
| v16 first | 18,173 | 7.589 | 17.303 | 19.336 | 252.95 | 261,240 | 30/30 |
| v20 fairness | 18,157 | 7.821 | 17.423 | 18.760 | 251.87 | 262,870 | 30/30 |
| **v23 opt-in comfort** | **18,156** | **7.821** | **17.831** | **19.193** | **252.19** | **257,100** | **30/30** |

The v23 full run (`adaptive_preview20_v23_greedy_comfort_full30`) had 16 fully scheduled courses, 21 at their strongest historical proven upper, and 19 under ten seconds. Its total mandatory count is **one below v20** and **17 below the v16 first fresh run**, so the additional comfort option is **not** promoted to the experimental default. Aggregate waiting is lower by 5,770 minutes than v20, but runs started from independently searched fresh schedules; this is not an equal-incumbent or deterministic 5,770-minute improvement. On v23 course 29, 2,050 were placed with 48,300 minutes waiting; the worst patient's completion was 90.674%. On course 30, 2,331 were placed with 53,780 minutes waiting; the worst completion was 79.343%. V20 full had 2,048/2,334 placed and 91.071%/78.873% worst completion respectively. These differences occur across fresh runs; retiming itself cannot alter per-patient completion.

A dedicated fresh instrumentation replay (`adaptive_preview20_v24_comfort_telemetry_29`) measured the **within-run** Go comfort effect on course 29: `comfort-greedy` accepted in **0.373 s**, reducing total daily waiting **48,880 → 48,300 minutes (−580)** while keeping **2,050 mandatory appointments**, the exact patient/procedure/day inventory, every individual's nonincreasing gap and the fairness ratio. This is a confirmed local improvement from the incumbent passed into the quality phase, not a global optimum or a guaranteed improvement on every run. The original CP quality mode still requires sufficient time; in the recorded large-course trials it did not execute.

All 30 v23 certificates plus its 29–30 pair, v20 full and the earlier diagnostic pairs were reopened with the original input SHA-256 fingerprints and independent Go reference audit. Unit tests include a positive Go gap reduction and rejection when the target room is occupied; `go test ./... -count=1`, `go vet ./...`, and `git diff --check` passed following the instrumentation changes. Reproduce with `& .\optimizer\benchmark30.ps1 -Indices @(1..30) -Preview -SparseFrozen -FastPresolve -CardinalityFocus -FairGreedy -ComfortAfterFairness -Packing 1 -TimeUnitMinutes 10 -Seed 1 -RunName unique_v23_run`. No real clinical database, production deployment, running application container, commit or push was involved.

## Post-v23 cardinality and comfort experiments (2026-12-03)

Two additional focused synthetic experiments tested whether surplus preview time can be redirected without weakening any clinical constraints. All candidate appointments still undergo independent Go validation and the separate `jointAudit`. These experiments are **opt-in**, and none has displaced the v16/v20 experimental defaults.

**v25, shortened large-course hinted solve, rejected.** An opt-in three-second initial hinted CP-SAT solve (instead of five) allowed an extra patient-dates neighborhood on course 29, but this phase added zero mandatory appointments and consumed time otherwise available for greedy fairness. The fresh pair placed 2,050 on course 29 and 2,331 on course 30 in 18.90/16.80 s, with the worst-patient completion at 79.911%/78.404%. Compared with historical v16's 2,050/2,346 and v20's substantial fairness gain on course 29, there was no convincing improvement. The `-ShortHint` and `CLINIC_CP_PREVIEW_SHORT_HINT` switches and their Go policy were **removed**; negative certificates remain in `benchmark30_results/adaptive_preview20_v25_short_hint_2930/`.

**v26, alternative comfort moves, not promoted.** The optional Go `comfort-greedy` was extended to try moving the preceding procedure later when shifting the next one earlier fails, followed by a small number of equal-duration same-room/date swaps. Each accepted move must preserve the full patient/procedure/day/duration inventory, mandatory count and exact worst-patient completion; each individual patient-day gap must not increase; every candidate passes Go clinical validation. Synthetic tests demonstrate valid reverse shifts, an equal-duration swap, and rejection of occupied-room conflicts. The v26 fresh pair placed 2,050/2,331 with 48,560/53,780 total waiting minutes; the Go pass reduced the course-29 gap by 360 minutes in that particular run and retained course 30 unchanged. Independent same-incumbent replays of the previously validated v20 and v23 **full** certificates found a 580-minute improvement on v20 course 29 (49,910 → 49,330), no improvement on v20 course 30, and no additional improvement on either already-refined v23 incumbent. Therefore no extra large-course comfort gain is established for the new movement types. The existing `-ComfortAfterFairness` option remains explicitly opt-in. Evidence: `adaptive_preview20_v26_bidirectional_comfort_2930/` and the replay test `TestCP30SavedComfortReplay`.

**v28/v29, medium-course last-chance cardinality, promising locally but not promoted.** While courses with 1,000–1,999 requested mandatory sessions remain below their diagnostic upper bounds, the previous coordinator may still spend about 2.5 s on `quality-times`, which cannot add mandatory sessions. New opt-in `CLINIC_CP_PREVIEW_MEDIUM_LAST_CHANCE=1` (benchmark `-MediumLastChance`) spends at most two solver seconds on a third selected `room-target` neighborhood, with a distinct seed and an unchanged 20-second request budget. When this additional phase ran and shortage remained, subsequent waiting-time quality is skipped. A candidate is accepted only if it increases mandatory count and survives the independent Go audit. The original behavior, cardinality-focused large-course policy and normal production generator are unchanged when the option is disabled.

The first v28 pair (`adaptive_preview20_v28_medium_last_chance_2324/`) showed **1098 → 1099** on course 23 during the new `room-target-last` phase, but a following `quality-times` call timed out and raised observed wall time to 20.05 s. That timeout did not invalidate the 1099 appointment incumbent. The controller now skips comfort after a last-chance attempt below upper. In a fresh v29 pair (`adaptive_preview20_v29_medium_last_chance_2324/`), course 23 again improved exactly 1098 → 1099 and finished in 17.74 s; course 24 finished with 1580 appointments in 16.34 s, with no improvement in the last-chance phase. In the fresh 30-case v29 matrix, course 23 independently improved exactly 1098 → 1099 for a **third time**, finishing in 17.10 s. Course 24 placed 1587 but did not run last-chance; its improvement over an earlier fresh run belongs to the preceding search, not the new policy. These are independent observations of a one-appointment local gain, not a proof of future deterministic behavior.

| Fresh 30-case run | Mandatory / 19,041 | Mean wall s | P90 s | Max wall s | Peak MiB | Total waiting min | Independent audit |
|---|---:|---:|---:|---:|---:|---:|---|
| v16 first, best fresh count | **18,173** | **7.589** | 17.303 | 19.336 | 252.95 | 261,240 | 30/30 |
| v20 fairness baseline | 18,157 | 7.821 | 17.423 | 18.760 | 251.87 | 262,870 | 30/30 |
| v23 opt-in comfort | 18,156 | 7.821 | 17.831 | 19.193 | 252.19 | **257,100** | 30/30 |
| v29 opt-in medium last-chance | 18,160 | 7.908 | 17.487 | 18.630 | 252.62 | 270,830 | **30/30** |

The full v29 result (`adaptive_preview20_v29_medium_last_chance_full30/`) is **3 appointments above the cited v20 fresh run, but 13 below the best v16 fresh run**. Its 18,160 is 70 below the proposed 18,230 interactive target and 151 below the historically strongest aggregate proven upper of 18,311. The larger aggregate waiting total is expected when some incomplete medium courses no longer use their last available time on comfort; cross-run totals also refer to different cardinalities and incumbents. Course 29 placed 2,050 and course 30 2,330; their worst completion ratios were 90.674% and 78.404% in this fresh sample. These differences between full runs are not caused by the medium last-chance feature, which applies only to demand between 1,000 and 1,999.

All 30 v29 certificates and the v25/v26/v28/v29 focused certificates passed exact synthetic input fingerprints and independent reference Go validation. The benchmarks ran sequentially with one disposable network-disabled container per course, 4 CPU and 512 MiB, no saved incumbent or external clinical database. The original v16 **18,173** remains the strongest observed single fresh 20-second count, while v20's fairness and v23's verified same-incumbent comfort gains remain valuable secondary results. The new medium search is retained for further controlled experiments only. No live DB usage, deployment, commit or push occurred.

## Strict near-upper large-course neighborhood (2026-12-03, v30–v33)

Motivation: on courses 29–30 the unrestricted hinted CP-SAT phase runs for about five solver seconds and often adds only two appointments to the validated Go incumbent; the following five-second `room-target` CP-SAT phase supplies most of the cardinality increase. The `room-target` model previously allowed `sum(active) >= incumbentCount`. The new **opt-in** `CLINIC_CP_BENCH_STRICT_IMPROVE=1` replaces that neighborhood floor with `sum(active) >= incumbentCount+1`. It affects **only** the restricted room-target model, never the complete course constraints or the production Go scheduler. An unsatisfiable or timed-out neighborhood is not a global infeasibility proof and cannot displace the independently validated Go incumbent.

The experiment is exposed in adaptive preview by `CLINIC_CP_PREVIEW_STRICT_NEIGHBOR=1`, and in the isolated harness by `-StrictNeighbor` (requires `-Preview -CardinalityFocus`). The first pair `adaptive_preview20_v30_strict_neighbor_2930` yielded **2051/2333** on courses 29/30; its repeat `adaptive_preview20_v31_strict_neighbor_repeat_2930` yielded **2051/2328**. Although 2051 beats the historical **fresh** course-29 result of 2050 by one appointment in both runs, the unqualified constraint appeared less effective on course 30 (the best historical fresh result there was 2346). Both pairs passed joint audit. The difference across runs is stochastic search behavior, not an invalidity or cardinality deletion by the optimizer.

To reduce the risk on harder courses, the Go coordinator now enables the strict room-target cutoff only if the current validated incumbent is within **3% of the locally computed upper bound** (`100*(upper-current) <= 3*upper`) on a course of at least 2000 mandatory sessions. This is only a heuristic for choosing where to search; the diagnostic upper is never upgraded to a global mathematical proof. Course 29 qualifies at the start of its first neighborhood (2029 placed versus room diagnostic 2080); course 30 does not (2309 versus 2426). This adaptive selection is still **off by default**. The first selective pair `adaptive_preview20_v32_near_upper_strict_2930` reached **2051/2331** in 17.01/18.79 seconds, with all independent validations passed.

The independent **fresh 30-course** run `adaptive_preview20_v33_near_upper_strict_full30` also placed 2051/2331 on courses 29/30 and passed **30/30 jointAudit**. Course 29 had **91.071%** worst-patient completion, equal to v20's complete run, with one more mandatory session than v16's best fresh course-29 run; course 30 had 79.343% worst completion. Four independent fresh strict/selective attempts found **2051** on course 29 (v30, v31, v32, v33), but this is not a guarantee of future performance.

| Fresh 30-course run | Mandatory / 19,041 | Mean s | P90 s | Max s | Peak MiB | Waiting minutes | Joint audit |
|---|---:|---:|---:|---:|---:|---:|---|
| v16 first (best fresh cardinality) | **18,173** | **7.589** | 17.303 | 19.336 | 252.95 | 261,240 | 30/30 |
| v20 fairness | 18,157 | 7.821 | 17.423 | 18.760 | 251.87 | 262,870 | 30/30 |
| v29 medium last-chance opt-in | 18,160 | 7.908 | 17.487 | 18.630 | 252.62 | 270,830 | 30/30 |
| **v33 selective strict opt-in** | **18,160** | **7.733** | **17.280** | **18.588** | **252.45** | **261,420** | **30/30** |

The aggregate v33 result is three above the single cited v20 fresh run, equal to v29 and **13 below v16**. The mean time is lower than v20 but above v16. Different fresh CP-SAT search paths account for many differences outside the selected near-upper neighborhood; the total patient waiting difference is not a within-incumbent causal estimate. The original proposed target of 18,230 mandatory placements in one 20-second fresh matrix remains unmet (v33 is 70 short).

All 96 saved certificates across v16/v20 and v30–v33 were reopened by `TestCP30SavedCertificates` and validated against original SHA-256 synthetic fixtures and the independent Go reference audit. The expanded Python `test_cpsat_*.py` suite passed **76/76** with packing disabled and enabled, in isolated 4 CPU / 512 MiB / no-network Docker; `go test ./... -count=1`, `go vet ./...` and `git diff --check` passed. A Python unit test confirms that strict room-target returns an additional appointment when possible and otherwise correctly reports no neighborhood incumbent. Reproduction: `& .\optimizer\benchmark30.ps1 -Indices (1..30) -Preview -SparseFrozen -FastPresolve -CardinalityFocus -FairGreedy -StrictNeighbor -Packing 1 -TimeUnitMinutes 10 -Seed 1 -RunName unique_v33_run`. The opt-in is retained for future comparison, **not promoted to the default**, as v16 still leads on the primary priority. No clinical database, production deployment, running service, commit or push was involved.

## Course-30 room-search diversification: negative trials (2026-12-03, v34–v37)

Course 30's fresh baseline after the Go and hinted CP stages is consistently around **2309 placed**; its five-second `room-target` phase has previously produced between 2328 and 2346 appointments. Two bounded, opt-in variations were evaluated, then their code switches were removed after insufficient evidence of improvement. All four trials were **fresh synthetic course-30 previews** using seed 1 for the global model, ten-minute grid, packing ON, sparse-frozen and fast presolve, cardinality focus and greedy fairness. Each ran sequentially in an isolated no-network Docker container with 4 CPU / 512 MiB. Every result passed `jointAudit`, the independent saved-certificate Go reference validation, and fixture SHA-256 checks. No clinical data were used.

First, experimental `-RoomTargetSeed` changed only the **first local room-target CP-SAT random seed** on courses demanding at least 2500 appointments. Seed 7 (`adaptive_preview20_v34_room_seed7_30`) placed **2337** in **18.86 s**, while seed 19 (`adaptive_preview20_v35_room_seed19_30`) placed **2331** in **18.91 s**. Both retained the independently valid initial incumbent, but neither approached the previous v16 fresh course-30 count of **2346**. This demonstrates search-path variability, not a reproducible cardinality gain. The override was removed from Go and the PowerShell benchmark harness; the negative results and certificates remain.

Second, experimental `-OmitReleasedZeroHints` retained the positive CP-SAT search hints for incumbent appointments while omitting advisory `x=0` hints for empty dates of series released in a `room-target` neighborhood. It did not change variable domains, frozen series, cardinality floors, medical/resource constraints or the Go accept rules. This ran only on a large course more than 3% below the room diagnostic bound. The first fresh pass (`adaptive_preview20_v36_omit_zero_hints_30`) placed **2332** in **18.75 s**, and the independent repeat (`adaptive_preview20_v37_omit_zero_hints_repeat_30`) placed **2337** in **18.29 s**. Neither exceeded v16's 2346, and neither demonstrated a stable advantage over ordinary fresh CP-SAT variation. The opt-in Go, Python and harness switches and their temporary tests were removed after verification; the saved outputs were **not** removed.

| Fresh course-30 run | Placed / 2748 | Wall s | Waiting minutes | Worst-patient completion |
|---|---:|---:|---:|---:|
| v16 best fresh (reference) | **2346** | 17.34 | 53,050 | 69.355% |
| v33 selective strict full run (reference) | 2331 | 18.59 | 53,780 | 79.343% |
| v34 local seed 7 | 2337 | 18.86 | 53,030 | 79.343% |
| v35 local seed 19 | 2331 | 18.91 | 53,830 | 80.282% |
| v36 omit zero hints | 2332 | 18.75 | 55,770 | 80.751% |
| v37 omit zero hints repeat | 2337 | 18.29 | 56,740 | **84.871%** |

Although v37's worst-patient completion is higher, the primary mandatory count is lower than v16. Comparing independently fresh schedules also cannot establish a causal comfort or fairness benefit. No full 30-course test was warranted because neither trial exceeded the existing course-30 cardinality reference.

A useful diagnostic emerged from the audited certificates: most procedure counts coincide between v16 and v33. The differences are `massage` **359 vs 340** and `bath` **131 vs 135** (all other procedure totals match). The v37 incumbent has `massage=353`, `bath=128`. This suggests the next improvement effort should examine **which date/room reassignments permit the additional massage sessions while retaining bath and all medical prerequisites**. Do not assume that the historical two-room simultaneous release (v17, previously negative) will help. Treat this as a targeted search hypothesis; no mathematical proof or improvement is claimed from this diagnostic.

## 15 new simulated user workflows, not tuned to existing course-30 (2026-12-03)

To verify general behavior against data that do not share the original fixed 30-course catalogue and patient population, the test suite now constructs **15 synthetic UI-style user flows**: create a catalogue, add 1–16 patients with individual arrival/departure dates and severities, choose 2–12 procedure types and per-patient counts, configure shared rooms, weekly limits, absences, time windows, alternative/single preparation, optional sessions, external occupancy and a manually protected session. The two algorithms receive exactly the same SHA-256-fingerprinted inputs, with individual case certificates and independent Go/`jointAudit`. The tests operate entirely in memory and Docker; they do not simulate browser clicks, HTTP or database persistence.

Fresh single-run results: ordinary Go placed **2446/3440** mandatory, mean **0.153 s**; adaptive Go + CP-SAT placed **2500/3440** mandatory, mean **3.320 s** (P90 18.669 s), **+54** across four difficult cases. Six of 15 were fully scheduled by both. The hardest stress case, with 16 patients, 42 days, shared rooms, absences, alternative prerequisites and 143 optional requests, placed **737/1532** mandatory with a worst-patient ratio of **11.1%**; its room diagnostic upper of 1157 does **not** prove that its remaining 420 appointments up to that bound are feasible. The extra optional sessions are attempted only when the mandatory plan is fully scheduled, matching the production API; all 15 saved final inputs and both sets of 15 certificates were independently verified. These are one-shot observations, not stable performance estimates or a basis to replace the normal Go generator.

The scenario construction code is `cmd/api/course_user15_simulation_test.go`, reproducible isolated harness `optimizer/benchmark_user15.ps1`, reviewable inputs `optimizer/user15_results/user15_adaptive_final/user-XX.input.json`, complete results in sibling `user15_go_final/` and `user15_adaptive_final/`, and full case-by-case report **`optimizer/USER15_SIMULATION.md`**. The next priority is testing more unseen user-style distributions and identifying generic bottlenecks in high-demand and poor fairness cases, independent of specific procedure names. No working patient data, real database, service or production deployment was touched.

### Direct 15-case run on the best historical fresh-cardinality preset, v16

The user specifically requested the **15 newly simulated user cases on the best version**, without treating a comparison of unrelated schedulers as the deliverable. The dedicated reproducible run is `optimizer/user15_results/user15_v16_best_count/`, with `-Mode adaptive -Preset v16-best-count`: sparse frozen and fast presolve enabled, large-course cardinality focus enabled, v20 greedy fairness disabled, v23/v29/v33 extra opt-ins disabled, packing ON and 10-minute unit. All 15 one-shot course schedules passed independent Go clinical validation and jointAudit, and all 15 saved certificates were rechecked by their exact input fingerprints. **2500/3440** mandatory procedures were placed; **6/15** courses completed all mandatory demand; mean **3.360 s**, P90 **18.930 s**, max **19.138 s**, peak **179.99 MiB**. Fifteen `user-XX.input.json` files contain the complete synthetic user selections. Detailed per-case results and limitations: **`optimizer/USER15_BEST_V16.md`**. No UI clicks, database or real patient data were involved.

### Separate 15 constructive fully feasible references (2026-12-03)

To answer whether the optimizer can recover schedules known beforehand to be medically possible, a **different group of 15 synthetic user courses** was independently generated and validated from planted calendars. The generator never calls the scheduler; each plan is formed from a concrete 100%-filled reference that passes `validateGeneratedCourse` and `jointAudit`. The planned times are withheld from the v16 search. Fresh v16 single runs **recovered 3459 of 3459 mandatory appointments across all 15**, for **15/15 proven cardinality optima**, worst-patient mandatory completion 100%, mean **1.062 s**, P90 **3.041 s**, max **3.924 s**, peak **140.54 MiB**. Both the 15 planted reference certificates and 15 independently searched result certificates passed an independent second Go audit and exact SHA-256 input checks after the run. This does not prove v16 always works on unrelated overcrowded user-created inputs; the planting procedure deliberately selects feasible counts. Detailed case-by-case results and reproduction are in **`optimizer/PLANTED15_REFERENCE.md`**, generator `cmd/api/course_planted15_reference_test.go`, runner `optimizer/benchmark_planted15.ps1`, and saved inputs/results in `optimizer/planted15_results/planted15_v16_fresh_full15/`. The earlier non-constructed user15 suite remains unchanged.

In the planted set, **10/15 inputs completed cardinality in the initial Go fallback** and the other **5/15 reached full cardinality through global Go improvement** (+33 appointments total); CP-SAT was invoked only for optional waiting-time `quality-times`, with no cardinality gains. Therefore the results validate the entire v16 pipeline on guaranteed-feasible examples, but are not evidence that CP-SAT improves mandatory counts on difficult guaranteed-feasible inputs. This limitation is explicit in the detailed Russian report.

### 15 harder but fully feasible reference scenarios, with genuine CP-SAT cardinality gain (2026-12-03)

The next benchmark preserves the independently audited complete 5 base planted-course witnesses but fills room intervals outside the witnesses with external reservations in one, two or three selected rooms. This gives 15 hard case variations **(5 base workloads × 3 room-load levels, not 15 independent distributions)** with known mathematically achievable maximum **7488/7488** mandatory appointments. v16 receives only the prescription inputs and occupancy, never the full witness. In one fresh, isolated 20-second pass per case, Go fast found **6982**, global Go improvement found **7305**, and CP-SAT further improved the validated incumbents to **7399** (+94), completing **11/15** fully; mean **8.539 s**, P90 **18.665 s**, max **19.857 s**, peak **264.30 MiB**. Remaining known-search deficits: hard-10 **24**, hard-13 **8**, hard-14 **22**, hard-15 **35**, sum **89**. These four were repeated with the same placed counts; all reference and optimizer certificates (30 full + 8 repeat) passed independent Go/jointAudit and exact SHA-256 checks. The shortfall cannot be attributed to inherent capacity infeasibility because full validated witness timetables exist for every input. Detailed protocol and per-case telemetry: **`optimizer/HARD15_REFERENCE.md`**. Code: `cmd/api/course_hard15_reference_test.go`, `optimizer/benchmark_hard15.ps1`. Results: `optimizer/hard15_results/hard15_v16_fresh_full15/` and `hard15_v16_repeat_10_13_14_15/`. No production/clinical DB/commit/push.

## ExtraCount: 30-second cardinality-first experiment (2026-12-03)

The ordinary preview default is still 20 seconds. The previous 30-second budget-only experiment placed 2477/2559 in its four-case run and 7404/7488 in its full run (versus 7399 at 20 seconds). The new opt-in CLINIC_CP_PREVIEW_EXTRA_COUNT=1 is active only above the normal budget. It permits up to eight alternating room/patient-date rounds rather than four, with additional calls limited by remaining time and a 1.5-second allowance for overhead; the overall context deadline and audited strictly count-improving acceptance remain intact. If an extra round ran while demand remains unmet, the secondary quality-times pass is suppressed. No medical constraints changed.

| Case | Known maximum | 20s | 30s targeted | 30s full | ExtraCount targeted | ExtraCount full |
|---|---:|---:|---:|---:|---:|---:|
| hard-10 | 777 | 753 | 755 | 755 | 755 | 755 |
| hard-13 | 426 | 418 | 419 | 417 | 424 | 422 |
| hard-14 | 579 | 557 | 561 | 561 | 561 | 561 |
| hard-15 | 777 | 742 | 742 | 742 | 748 | 748 |
| Total | 2559 | 2470 | 2477 | 2475 | 2488 | 2486 |

The full fresh ExtraCount run achieved 7415/7488, missing 73, 11/15 complete; +11 versus full 30s v16 and +16 versus full 20s v16. Mean 10.927s, P90 27.886s, max 28.555s, peak 264.23 MiB, 52 solver calls. Ordinary 30s: mean 10.723s, P90 28.398s, max 28.549s, peak 262.73 MiB, 50 calls. Aggregate waiting increased from 78290 to 121530 minutes, minimum patient completion unchanged at 83.78%. Different schedules have different cardinalities: this is not an isolated causal measure of comfort. hard-13 fluctuated but improved in both trials; hard-15 improved by six in both. The third room neighborhood in targeted hard-15 reached 748 in 1.226s. Local OPTIMAL does not establish global optimality. Preserve all earlier certificates; do not promote to production or claim typical performance from two runs. Five base workloads x three occupancy levels, not independent population samples.

Run directories under optimizer/hard15_results: hard15_v16_30s_10_13_14_15, hard15_v16_30s_full15, hard15_v16_30s_extra_count_10_13_14_15, hard15_v16_30s_extra_count_full15. Both ExtraCount runs independently audited all 38 new certificates with matching input fingerprints. go test ./... -count=1, go vet ./..., git diff --check passed. Reproduce: ./optimizer/benchmark_hard15.ps1 -BudgetSeconds 30 -ExtraCount 1 -Indices (1..15) -RunName unique_name. No real DB, deployment, commit or push. Next hypothesis: preserve cardinality gains and recover comfort within residual budget, while seeking generic improvements for unresolved courses.

## LinkedSearch and ResidualComfort, isolated 30-second experiments

Both are opt-in on ExtraCount, with ordinary preview unchanged at 20 seconds. LinkedSearch extends extra room-target rounds by releasing all procedure series of patients with a deficit in the selected room; the existing prerequisite closure, frozen-date guard, strict count acceptance and clinical checks remain. ResidualComfort uses only remaining time after count search: a sparse quality-times model omits all non-incumbent dates, fixes the patient/procedure/day assignments and optimizes starts, followed where possible by the existing independently validated greedy compaction. No count-search time is intentionally reserved for comfort. All accepted comfort changes preserve each patient-day assignment and never worsen any patient-day gap. Targeted phase telemetry initially reported the pre-CP gap again for the greedy phase; corrected before the full run, without changing search decisions.

| Case | Maximum | ExtraCount targeted | LinkedSearch targeted | ResidualComfort targeted | ResidualComfort full |
|---|---:|---:|---:|---:|---:|
| hard-10 | 777 | 755 | 755 | 755 | 755 |
| hard-13 | 426 | 424 | 426 | 426 | 424 |
| hard-14 | 579 | 561 | 564 | 561 | 561 |
| hard-15 | 777 | 748 | 744 | 748 | 748 |
| Total | 2559 | 2488 | 2489 | 2490 | 2488 |

LinkedSearch is mixed (+1 total, -4 on hard-15); leave off, no full run. ResidualComfort targeted waiting 41970 vs 70950 minutes (-40.85%), with 2490 vs 2488 placements; the extra two placements came from variable cardinality search, not comfort. Full fresh ResidualComfort run: 7417/7488, missing 71, 11/15 complete, waiting 92720 vs ExtraCount 121530 (-23.70%), mean 11.124s vs 10.927s, P90 29.221s, max 29.241s, peak 264.46 MiB, 55 solver calls. Worst overall patient 83.78% unchanged; hard-13 worst declined from 94.59% to 92.31% during the independent count search, not the comfort phase. Direct within-incumbent improvements in full run: hard-10 17880->16470, hard-13 10510->9900, hard-14 23760->7010, hard-15 19940->11660 minutes, total reduction 27050, with identical counts and no worse individual daily gaps. Cross-run waiting comparisons are observational; no guarantee of fresh-run cardinality or fairness improvement.

Artifacts: optimizer/hard15_results/hard15_v16_30s_linked_search_10_13_14_15, hard15_v16_30s_residual_comfort_10_13_14_15, hard15_v16_30s_residual_comfort_full15. Input SHA-256 matched; 46 new certificates passed independent Go/jointAudit. Compact Python suite 26 tests, Go suite, go vet and git diff --check passed. Reproduce using benchmark_hard15.ps1 -BudgetSeconds 30 -ExtraCount 1 -ResidualComfort 1 -Indices (1..15) -RunName unique_name. Keep ResidualComfort as best current experimental candidate on this suite; LinkedSearch remains optional, not combined by default. No real DB/deployment/commit/push. The suite is five base workloads at three occupancy levels; broader independent workloads remain necessary.

## Full-feasibility search: ExactCover and ExactGrid

The objective remains 100% mandatory completion on independently proven feasible inputs, not merely a high percentage. ExactCover adds redundant exact time-cell coverage constraints to fully saturated rooms in the full-only model: the prescribed total duration must equal the union of legally reachable cells. Each legal start has a Boolean choice, linked to the original interval and presence. Existing medical/resource constraints are retained. ExactGrid is a separate full-only variant encoding patient/room clashes with Boolean start choices and per-cell exclusivity instead of NoOverlap; it shares compact legal start domains, interval-duration, rolling frequency, minimum spacing and prerequisite logic. Both are disabled by default, restricted to the experimental preview when budget exceeds 20 seconds. ExactCover uses up to 20 solver seconds in a 30s preview with 4 workers, and up to 50 in an isolated 60s diagnostic. The 60s budget is test-harness only. The experiment changes both full-search formulation and time/workers, so it does not isolate the cause of the gains.

| Case | Maximum | ResidualComfort fresh full | ExactCover 30s targeted | ExactGrid 30s targeted | ExactCover 60s diagnostic |
|---|---:|---:|---:|---:|---:|
| hard-10 | 777 | 755 | 753 | 755 | 753 |
| hard-13 | 426 | 424 | 426 | not run | not run |
| hard-14 | 579 | 561 | 579 | not run | not run |
| hard-15 | 777 | 748 | 742 | 742 | 742 |

ExactCover solved hard-13 fully in 5.243s wall and hard-14 in 23.045s wall, with exact phase OPTIMAL. Targeted 30s aggregate 2500/2559, but regressions on hard-10/15 because longer exact attempts displaced local improvements. ExactGrid reached the 512 MiB container memory ceiling and returned no exact incumbent on either case; the Go fallback remained validated. The 60s exact attempts also returned no exact incumbent and took 58.440/58.250s wall. Neither failure nor a rejected trial proves infeasibility. All eight new case executions and 16 new reference/result certificates were independently audited and the input hashes match. Python compact suite 28 tests, Go suite, vet, diff check passed. The older best certificates were retained: per-case historical best across different runs now covers 7437/7488, 13/15 fully completed; unresolved hard-10 22 and hard-15 29, total 51. This is a best-of-multiple-runs portfolio, NOT a new single fresh full-matrix result. The previous fresh full run remains 7417/7488. No full15 rerun for the new exact variants due to mixed regressions on the two largest cases. Keep both variants opt-in and do not change production. Next hypothesis: date assignment master plus exact daily placement, with sound infeasible-core cuts and broadening beyond room-only neighborhoods; benchmark independently on hard-10/15, then fresh full15 and new independent workloads if successful. Existing date-time implementation has restricted input assumptions and must be generalized/audited before use here.

Run directories: optimizer/hard15_results/hard15_v16_30s_exact_cover_10_13_14_15, hard15_v16_30s_exact_grid_10_15, hard15_v16_60s_exact_cover_10_15. No real DB, deployment, commit or push.

## SegmentDateTime: full-demand master with progressively exact days (2026-12-03)

New opt-in `cpsat_segment_date_time.py` reuses legal start domains from the compact model. The master allocates complete demand across dates and connected room/patient free components, with frequency, spacing, prerequisite matching, capacity and necessary pairwise ordering constraints. Exact daily interval subproblems check room/patient conflicts, relaxing-first and distinct prerequisite witnesses. Only proven infeasible assumption cores create cuts; UNKNOWN is not infeasibility. No witness is used as a hint. Same-course fixed patient sessions deliberately fall back to the existing scheduler; this is not yet a general replacement for the compact model.

Initial 30s target run: hard-10 753/777, hard-15 742/777, both independently audited. Unhinted 20s diagnostics showed master UNKNOWN with no daily rounds. Added sound subset-sum segment capacity bounds (global required room duration implies local minimum load from upper bounds on all other segments). Diagnostic master first solved in 1.65s/2.56s, then timed out after 32/59 proven cuts. Optional activation inserts the exact interval model of each conflicting day into the master, rather than repeatedly rediscovering day conflicts. Unhinted activation diagnostic hard-10 returned full count in 11.31s (diagnostic only); hard-15 had one conflicting day in round six before timeout. Integrated activation run hard-10 777/777 in 15.73s, hard-15 742/777, audited. Optional compulsory-cell exclusivity constraints on patient and room were then added; both target cases achieved 777/777 in 19.51/24.17s, with audited certificates. Peak targeted memory 494.4 MiB.

| Case | Known maximum | Prior full ResidualComfort | New targeted | New full15 |
|---|---:|---:|---:|---:|
| hard-10 | 777 | 755 | 777 | 777 |
| hard-13 | 426 | 424 | not run | 426 |
| hard-14 | 579 | 561 | not run | 546 |
| hard-15 | 777 | 748 | 777 | 777 |

Full fresh run 7455/7488 (99.56%), 14/15 full, missing 33; +38 compared with previous full run 7417/7488. Mean 10.001s vs 11.124s, P90 25.789s vs 29.221s, max 29.979s vs 29.241s, peak 491.38 vs 264.46 MiB, waiting 84520 vs 92720 minutes (different schedules and cardinality), worst patient 80.56% vs 83.78%. Earlier independent ExactCover certificate for hard-14 was 579/579; combined historical best certificates therefore reach 7488/7488 and 15/15, NOT a single fresh run. Fresh hard-14 regression is unresolved: full phase consumed ~20.39s and left insufficient time for cardinality repairs. Do not replace earlier better certificates or declare production readiness. Peak memory is close to 512 MiB cap; some rejected targeted runs marginally exceeded 30s elapsed (30.04s). The new algorithm remains opt-in; production default 20s unchanged. Next priority: adaptive exact-phase selection and safe fallback budget; reproduce full15 100% in a single fresh run, then independent varied courses.

Artifacts under optimizer/hard15_results: hard15_v16_30s_segment_date_time_10_15, hard15_segment_diagnostics, hard15_segment_packing_diagnostics, hard15_segment_activation_diagnostics, hard15_v16_30s_segment_activate_10_15, hard15_v16_30s_segment_compulsory_10_15, hard15_v16_30s_segment_compulsory_full15. All 42 new integrated run reference/result certificates passed independent Go/jointAudit; full run and final targeted hashes match baseline. Diagnostics are not counted as independently validated schedules. Python compact suite 30 tests, Go suite, vet and diff check passed. Reproduce: ./optimizer/benchmark_hard15.ps1 -BudgetSeconds 30 -ExtraCount 1 -ResidualComfort 1 -SegmentDateTime 1 -SegmentActivate 1 -SegmentCompulsory 1 -Indices (1..15) -RunName unique_name. No real DB, deployment, commit or push.

## HybridExact: selective exact cover within SegmentDateTime

The first hybrid shares master segment selectors with Boolean exact-start cover constraints in provably saturated room segments. It retains daily exact validation, activation and all clinical rules. Only starts lying on a relaxed tiling are kept for encoded segments; no reference witness is used. HybridExact=2 (Lazy) prunes impossible starts in saturated segments at master construction but introduces precise exact-cover variables only on activated conflict days, with per-segment and aggregate caps (160/2200 variables, 14000 cell terms). Exact starts share the activated day interval variables. The optional HybridWorkers parameter controls CP-SAT workers (2/3/4); container remains 4 CPU, 512 MiB, offline, 30s overall. Both variants remain opt-in.

| Case | Maximum | SegmentDateTime full15 | Hybrid eager 4w | Lazy 4w | Lazy 2w | Lazy 3w |
|---|---:|---:|---:|---:|---:|---:|
| hard-10 | 777 | 777 | 753 | 753 | 777 | 777 |
| hard-13 | 426 | 426 | 426 | 426 | 426 | 426 |
| hard-14 | 579 | 546 | 546 | 579 | 546 | 546 |
| hard-15 | 777 | 777 | 742 | 742 | 742 | 742 |
| Total | 2559 | 2526 | 2467 | 2500 | 2491 | 2491 |

Mean wall (four cases): eager 23.673s, Lazy4 21.825s, Lazy2 22.873s, Lazy3 23.131s. Peak memory 512, 512, 446.8, 512 MiB respectively. Several runs marginally exceeded 30s wall (~30.03s). Lazy4 solved hard-14 in 21.178s/359.61 MiB; Lazy2 and Lazy3 solved hard-10 in 23.566s/386.27 MiB and 24.990s/450.03 MiB. No hybrid configuration improved the aggregate of the preceding full SegmentDateTime run. Memory-ceiling readings do not alone prove OOM; rejected exact phases yielded no validated exact incumbent. Reduced workers remove some memory pressure but do not reliably close demand. No full15 run for hybrid, do not promote. Historical best certificates remain 7488/7488 across multiple runs; best single full15 remains 7455/7488. Next structural hypothesis: compress the shared time model rather than add many redundant start literals, avoid retaining duplicate daily/compact model structures and preserve useful exact-day assignments between master iterations. Test on independent workloads before considering production. No hardcoded case selection.

Run directories under optimizer/hard15_results: hard15_v16_30s_hybrid_exact_10_13_14_15, hard15_v16_30s_hybrid_lazy_10_13_14_15, hard15_v16_30s_hybrid_lazy_w2_10_13_14_15, hard15_v16_30s_hybrid_lazy_w3_10_13_14_15. All 32 new reference/result certificates passed independent Go/jointAudit; input SHA-256 matches baseline. Compact Python suite 31 tests, Go suite, vet and diff check passed. Reproduce Lazy4 using benchmark_hard15.ps1 -BudgetSeconds 30 -ExtraCount 1 -ResidualComfort 1 -SegmentDateTime 1 -SegmentActivate 1 -SegmentCompulsory 1 -HybridExact 2 -HybridWorkers 4 -Indices @(10,13,14,15) -RunName unique_name. Production default 20s unchanged. No real DB, deployment, commit or push.

## SegmentDateTime reuse and partial-incumbent recovery

Two independent opt-in modes were evaluated on the same hard15 inputs with 30s overall budget, 4 CPU and 512 MiB, no HybridExact. SegmentReuse avoids constructing the unused compact interval model, lazily builds daily models, releases a standalone daily model on activation, and hints selected/unselected options of successful days plus exact starts of activated days without fixing them. This combined experiment regressed (2467/2559 vs prior 2526/2559 on four cases); leave disabled. It does not isolate the effects of memory changes and hints.

SegmentPartial keeps the original SegmentDateTime search, reserves at most 1.2s of its internal budget for recovery, retains the best subset of feasible days from ONE master assignment and attempts exact maximum-cardinality subsets on its failed days, constrained to previously selected options. No combining of different rounds. Removal preserves cross-day upper bounds; daily prerequisite witnesses, resources and ordering remain enforced. UNKNOWN is not a conflict proof; a timed-out day can be promoted to the master without adding an infeasibility cut. All returned schedules still require independent Go validation and cardinality-based acceptance. Fixed-session fallback remains unchanged.

| Case | Maximum | Prior full15 | Reuse targeted | Partial targeted | Partial full15 |
|---|---:|---:|---:|---:|---:|
| hard-10 | 777 | 777 | 753 | 777 | 777 |
| hard-13 | 426 | 426 | 426 | 426 | 426 |
| hard-14 | 579 | 546 | 546 | 577 | 578 |
| hard-15 | 777 | 777 | 742 | 777 | 777 |
| Total | 2559 | 2526 | 2467 | 2557 | 2558 |

Full fresh SegmentPartial run: 7487/7488, 14/15 complete, missing 1; +32 over prior SegmentDateTime 7455. Mean wall 9.630s vs 10.001s, P90 24.786s vs 25.789s, maximum 29.305s vs 29.979s, peak 500.50 vs 491.38 MiB, total waiting 90000 vs 84520 minutes (different schedules/cardinalities), worst patient 97.826% vs 80.556%. Targeted hard-14 exact phase retained 577; full run retained 576, hinted improved to 577 and room-target to 578. Hence partial recovery prevents losing most of the master work; not a proof of full feasibility search success or of a stable fresh-run result. Only one remaining appointment on this full run; 100% still not attained in a single run. Memory remains near cap. Next: near-complete repair within budget, then repeat and new independent cases. Historical best portfolio remains 7488/7488 across runs.

Artifacts: optimizer/hard15_results/hard15_v16_30s_segment_reuse_10_13_14_15, hard15_v16_30s_segment_partial_10_13_14_15, hard15_v16_30s_segment_partial_full15. All 46 reference/result certificates independently audited, input SHA-256 matched. 33 Python tests (including exact subset recovery), Go tests, vet, diff check passed. Reproduce: ./optimizer/benchmark_hard15.ps1 -BudgetSeconds 30 -ExtraCount 1 -ResidualComfort 1 -SegmentDateTime 1 -SegmentActivate 1 -SegmentCompulsory 1 -SegmentPartial 1 -Indices (1..15) -RunName unique_name. Production remains 20s; no database, deployment, commit or push.

## NearFull: exact deficit-patient/room completion

On top of SegmentDateTime + SegmentPartial, an opt-in near-complete search runs when 1–3 mandatory sessions remain, the upper bound equals full demand, the incumbent is validated, the grid is aligned and there are no protected fixed sessions. It replaces the ordinary hinted phase in that situation. In each neighborhood the compact model fixes every series' requested count exactly, clears the secondary objective and retains the original clinical/resource constraints. Dates outside released series remain fixed; starts can be rearranged. Released series include prerequisite closure. NearFull=1 tries deficient-patient series, then all rooms used by deficient patients; NearFull=2 uses deficient patients and only rooms of deficient procedures, with up to 5 solver seconds within remaining budget. This is based on input and current deficit, not case ID or procedure name. An unsuccessful restricted search is not a global infeasibility proof. Go accepts only validated improvements and retains prior incumbent on failure.

Targeted NearFull=1: hard-10 777/777, hard-13 426/426, hard-14 577/579, hard-15 777/777 (2557/2559). NearFull=2 targeted hard-14: exact phase 577, near-full-room 579 in 3.283s, wall 28.427s, peak 283.52 MiB. The first attempt to build the Linux test binary failed on Windows host memory (VirtualAlloc 1455); retry used process-local GOMEMLIMIT=256MiB, GOGC=40 and GOFLAGS=-p=1 for compilation. Docker solver resource limits unchanged. The incomplete build directory/result artifact is not a completed benchmark.

Fresh full15 NearFull=2: **7488/7488, 15/15 complete, zero missing**, one configuration, no reference hints, all courses below 30s. Mean wall 9.851s, P90 25.064s, max 25.638s, peak 493.09 MiB, waiting 85820 min, worst patient 100%. Previous SegmentPartial full15: 7487/7488, mean 9.630s, max 29.305s, peak 500.50 MiB, waiting 90000 min. In the fresh full run hard-14 exact retained 577 and near-full-room reached 579 in 0.709s (solver 0.190s); total 25.638s. The single fresh complete run is a milestone, not a guarantee for future courses; repeatability of full15 and broader independent workloads remain open. Memory remains near cap; fixed-session support still uses the existing fallback. Production default remains 20s; the experimental 30s budget also requires HTTP deadline review before deployment.

Artifacts: optimizer/hard15_results/hard15_v16_30s_segment_near_full_10_13_14_15, hard15_v16_30s_segment_near_room_14_retry, hard15_v16_30s_segment_near_room_full15. All 40 reference/result certificates independently audited, input SHA-256 matched. 34 Python tests, Go tests, vet and diff check passed. Reproduce: ./optimizer/benchmark_hard15.ps1 -BudgetSeconds 30 -ExtraCount 1 -ResidualComfort 1 -SegmentDateTime 1 -SegmentActivate 1 -SegmentCompulsory 1 -SegmentPartial 1 -NearFull 2 -Indices (1..15) -RunName unique_name. No clinical DB, deployment, commit or push.

## Independent15 and SegmentFixed

A second suite of 15 distinct deterministic synthetic workloads (8–20 patients, 12–42 days, 7–14 procedure types, 3–7 rooms) was constructed with new seeds, randomized durations, procedure choices, patient order, arrival/stay offsets and pressure on room capacity. Demand 5748 including three protected manual appointments. A generator error involving prerequisites for absent target series was corrected before evaluation; all 15 full witnesses passed independent validation. The original hard15 generator remains unchanged in semantics (nil RNG); its saved certificates revalidated. Witnesses never enter solver hints. The independent suite shares a constructive generator family with hard15, and is not a representative clinical sample.

Repeat of the previously complete hard15 configuration (NearFull=2, without SegmentFixed): 7486/7488, 14/15 complete, hard-15 missing two; mean 10.370s, max 29.067s, peak 496.30 MiB. This demonstrates search variability, not stable guaranteed completeness.

Independent15 baseline: 5731/5748, 12/15 complete. All three deficits were on protected-session workloads. SegmentFixed is an opt-in extension to SegmentDateTime: fixed same-course appointments outside prerequisite chains remain immutable in the existing common start domains; rolling seven-day master capacity now subtracts fixed appointments, including windows starting on a fixed day. Fixed preparation/target chains or unknown fixed procedures still use the existing fallback; no medical constraints weakened. Ordinary production budget remains 20s and new flags are disabled by default.

| Case | Maximum | Baseline | SegmentFixed targeted | SegmentFixed full15 |
|---|---:|---:|---:|---:|
| independent-06 | 212 | 206 | 212 | 212 |
| independent-11 | 526 | 521 | 526 | 526 |
| independent-14 | 354 | 348 | 354 | 354 |
| independent-09 | 626 | 626 | not run | 622 |

All three protected cases achieved full demand in both targeted and full runs, targeted walls 1.08/3.84/3.58s vs baseline 27.67/28.17/28.84s. Full fresh SegmentFixed run: 5744/5748 (99.9304%), 14/15 complete, mean 8.288s vs 12.694s, P90 17.850s vs 28.165s, max 29.782s vs 28.843s, peak 489.25 vs 455.64 MiB, waiting 99900 vs 107080 minutes (different cardinalities and schedules), worst patient 94.595% vs 86.667%. independent-09 has no fixed sessions: its exact phase retained 622/626, the hinted phase did not improve it, and a quality-times pass used remaining time. NearFull currently only triggers for at most three missing sessions; a broader deficit-based repair strategy and memory reduction remain hypotheses, not verified improvements. No single full independent15 run has attained 100% yet. Combined historical results are 5748/5748 across multiple runs only.

Artifacts under optimizer/hard15_results: hard15_v16_30s_segment_near_room_repeat15, independent15_segment_near_room_fresh, independent15_segment_fixed_06_11_14, independent15_segment_fixed_full15. All 96 reference/result certificates independently rechecked across these four runs; corresponding inputs match SHA-256, and the three protected cases were also checked by validateFinalCourse during execution. 35 Python compact tests, Go tests, vet and diff check passed (existing Git LF/CRLF warnings only). Reproduce independent suite using ./optimizer/benchmark_hard15.ps1 -Independent 1 -Indices (1..15) -BudgetSeconds 30 -ExtraCount 1 -ResidualComfort 1 -SegmentDateTime 1 -SegmentActivate 1 -SegmentCompulsory 1 -SegmentPartial 1 -NearFull 2 -SegmentFixed 1 -RunName unique_name. No clinical database, deployment, commit or push.

## Adaptive NearFull and isolated segment storage experiment

NearFull=3 is an opt-in bounded relative deficit threshold: initially 1% (3–12 appointments), then 2% (same caps), with up to six solver seconds for deficits above three while leaving 2.2s for startup/validation. Existing NearFull=2 is unchanged. The first independent-09 run retained 619/626 (29.51s, 465.8 MiB); seven missing exceeded the 1% threshold. The 2% run attained 626/626 (25.05s, 500.4 MiB) in the SegmentDateTime phase itself, so does not demonstrate benefit of the threshold. The four hard cases with NearFull=3 attained 2524/2559: 777,426,579,742; hard-15 peak 512 MiB and wall 30.032s. Memory ceiling alone does not prove OOM. No promotion of NearFull=3. A separate opt-in TestPlanted15SavedNearFull reads the independently validated prior optimizer incumbent, never a reference witness; four solver seconds/two workers, six-second subprocess timeout, exact deficit-patient/room neighborhood, accepts only audited improvements. On saved independent-09 schedules (619 and 622) the solver exited 2 in both cases, retaining the old result; no global infeasibility conclusion. These diagnostics are not fresh-run benchmark scores.

SegmentReuse=2 isolates compact storage from the unsuccessful earlier change to hints: skip unused compact model, lazily build daily submodels and release standalone model of promoted day; preserve original selected-option hints. Tested with NearFull=2, SegmentFixed=1, 30s budget, 4 CPUs/512 MiB. No change to legal domains or medical rules. Targeted results in three separate runs:

| Case | Demand | Placed | Wall s | Peak MiB |
|---|---:|---:|---:|---:|
| hard-10 | 777 | 777 | 19.092 | 428.86 |
| hard-13 | 426 | 426 | 6.261 | 168.27 |
| hard-14 | 579 | 579 | 27.893 | 278.86 |
| hard-15 | 777 | 777 | 23.612 | 483.48 |
| independent-09 | 626 | 626 | 19.071 | 462.70 |

Total 3185/3185 across five fresh target cases, NOT a full-matrix result. hard-14 exact partial 577 improved to 579 via near-full-room (3.048s). independent-09 exact attained full demand in 12.788s. Compared with prior unsuccessful runs, memory pressure decreased on some difficult cases, but stochastic variation and changed timing mean a stable causal improvement is not proven. SegmentReuse=2 is a promising opt-in candidate for full hard15 and independent15 regression/repeat testing; not production default. Prior best full-matrix results remain 7488/7488 (hard15, repeat 7486), 5744/5748 (independent15). Fixed prerequisite-chain support remains outstanding.

Artifacts under optimizer/hard15_results: independent15_adaptive_near_09, independent15_adaptive_near2pct_09, hard15_adaptive_near2pct_10_13_14_15, repair_diagnostic_independent15_adaptive_near_09, repair_diagnostic_independent15_segment_fixed_full15, hard15_segment_storage_10_15, hard15_segment_storage_13_14, independent15_segment_storage_09. 26 reference/result certificates checked, corresponding hashes match, 36 Python tests, Go tests, vet and diff check pass. Reproduce storage mode with benchmark_hard15.ps1 -BudgetSeconds 30 -ExtraCount 1 -ResidualComfort 1 -SegmentDateTime 1 -SegmentActivate 1 -SegmentCompulsory 1 -SegmentPartial 1 -NearFull 2 -SegmentFixed 1 -SegmentReuse 2 -Indices (1..15) -RunName unique_name; add -Independent 1 for independent suite. No clinical database, deployment, commit or push; production 20s unchanged.

## SegmentReuse=2: fresh full hard15 + independent15 validation

One frozen experimental configuration was evaluated on both complete suites sequentially, no changes to solver code or settings between runs: 30s, 4 CPUs, 512 MiB, ExtraCount=1, ResidualComfort=1, SegmentDateTime=1, SegmentActivate=1, SegmentCompulsory=1, SegmentPartial=1, NearFull=2, SegmentFixed=1, SegmentReuse=2; HybridExact=0. All 30 cases reached full mandatory demand in fresh runs, not a best-of portfolio. Total 13236/13236; 30/30 courses; zero missing; every patient 100%; all wall times <30s. Independent Go/jointAudit verified all 60 reference/result certificates, inputs matched SHA-256 against prior full runs. Protected ordinary sessions validated in benchmark. No reference hints.

| Suite | Previous full placed | New full placed | Mean s | P90 s | Max s | Peak MiB | Waiting min |
|---|---:|---:|---:|---:|---:|---:|---:|
| hard15 | 7488/7488 | 7488/7488 | 9.656 | 24.320 | 27.937 | 487.26 | 84430 |
| independent15 | 5744/5748 | 5748/5748 | 7.422 | 17.591 | 18.278 | 440.81 | 104620 |

Combined mean 8.539s, maximum 27.937s, peak 487.26 MiB, waiting 189050 minutes. Comparison baselines are hard15_v16_30s_segment_near_room_full15 and independent15_segment_fixed_full15. Prior mean 9.851/8.288s, peak 493.09/489.25 MiB, waiting 85820/99900. Independent waiting increased by 4720 minutes while count rose by four; different schedules and cardinality, no equal-count comfort improvement claim. Hard15 maximum wall increased, despite lower mean and P90. Independent-09 full 626/626, 17.591s, 440.81 MiB. Both full matrices now succeed on one configuration; limited synthetic suite and stochastic search do not imply future 100% guarantee. Memory near cap on hard15, fixed prerequisite chains remain fallback. Next: freeze this experimental candidate, repeat both suites without changes before broader holdout and protected prerequisite-chain work. Production default 20s unchanged, no clinical DB, commit, push or deployment.

Artifacts: optimizer/hard15_results/hard15_segment_storage_full15 and independent15_segment_storage_full15. Reproduce using benchmark_hard15.ps1 -Indices (1..15) -BudgetSeconds 30 -ExtraCount 1 -ResidualComfort 1 -SegmentDateTime 1 -SegmentActivate 1 -SegmentCompulsory 1 -SegmentPartial 1 -NearFull 2 -SegmentFixed 1 -SegmentReuse 2 -RunName unique_name; add -Independent 1 for independent suite. git diff --check PASS (existing LF/CRLF warnings only); no solver code changed in this validation stage.

## Frozen SegmentReuse repeat and DayQuality experiment

Repeated both complete suites with the unchanged successful configuration (SegmentReuse=2, NearFull=2, SegmentFixed=1, 30s, 4 CPU, 512 MiB). hard15 7486/7488, 14/15, mean 9.571s, P90 23.836s, max 30.027s, peak 483.69 MiB, waiting 95350 min, worst patient 97.368%. hard-14 exact retained 577, near-full-room rejected, quality-times hit deadline; 2 missing. independent15 5748/5748, 15/15, mean 7.428s, P90 16.590s, max 21.746s, peak 441.20 MiB, waiting 101150 min. Combined 13234/13236, 29/30; no guarantee of repeatable 100%. The repeat audit printed PASS for both suites (60 certificates, matching SHA-256); shell returned 1 after the tests, not a reported Go audit failure. Prior successful full-matrix certificates preserved.

DayQuality is a separate date-fixed comfort mode in cpsat_day_quality.py. It reuses legal start domains with sparse metadata, builds independent daily exact interval models, retains immutable date/procedure assignments, room and patient non-overlap, relaxing-first and distinct prerequisite witnesses. Each patient-day gap is bounded by the previous gap. Failed or timed-out days retain incumbent times. Go validates the complete candidate and independently checks daily assignments, fairness and no increased patient-day waiting. Only full mandatory incumbents without same-course fixed sessions use the opt-in DayQuality=1 in the usual quality-times phase, within the existing budget; incomplete or protected cases retain previous policy. The 2s daily budget includes Python model construction; sparse baseline uses its usual 2s solver budget. Paired saved-incumbent diagnostics (not fresh course searches), two workers for sparse and one for each daily solve:

| Case | Count | Initial gap min | Sparse gap min | Daily gap min | Sparse wall s | Daily wall s |
|---|---:|---:|---:|---:|---:|---:|
| hard-10 | 777 | 11330 | 8230 | 4350 | 2.519 | 1.831 |
| hard-14 | 579 | 7420 | 4700 | 3960 | 2.496 | 0.916 |
| hard-15 | 777 | 13060 | 9430 | 4560 | 2.546 | 1.875 |
| independent-09 | 626 | 14080 | 10030 | 9160 | 2.528 | 0.775 |
| Total | 2759 | 45890 | 32390 | 22030 | | |

Daily gap 52.0% below original and 32.0% below sparse; all date assignments and cardinalities unchanged, no individual patient-day worsened. All 16 diagnostic reference/result certificates independently re-opened and verified. Integrated target run DayQuality=1: hard-10 777/777 in 18.607s, exact incumbent gap 19680→4380; hard-14 579/579 in 24.698s, gap 18040→4100; hard-15 775/777 in 28.871s, near-full-room rejected, DayQuality not called. 2131/2133; full cardinality variation preceded comfort and cannot be attributed to it. Peak 485.89 MiB. Six integrated certificates independently audited, hashes matched. 37 compact Python tests, Go tests, vet and diff check PASS. Keep opt-in; no full integrated matrix yet, no new 20s experiment, no protected prerequisite-chain or further memory work in this stage. Next priority stabilize near-full recovery and deadline reserve; then full DayQuality evaluation, protected chains and 20s budget. Production 20s unchanged; no real DB, deployment, commit or push.

Artifacts under optimizer/hard15_results: hard15_segment_storage_repeat15, independent15_segment_storage_repeat15, day_quality_diagnostic_hard15_segment_storage_full15_10, day_quality_diagnostic_hard15_segment_storage_full15_14, day_quality_diagnostic_hard15_segment_storage_full15_15, day_quality_diagnostic_independent15_segment_storage_full15_9, hard15_segment_day_quality_10_14_15. Reproduce integrated: same storage flags as prior full run plus -DayQuality 1. No benchmark artifacts overwritten.

## NearFull=4: localized exact cover, strict improvement and deadline reserve (incomplete validation)

Controlled diagnostics on previously generated validated incomplete incumbents, not fresh global searches. Same neighborhood near-full-room, 4 solver seconds, 2 workers, 512 MiB. Only full-demand feasibility may assert exact room coverage; this encoding is restricted to the sparse neighborhood, not the global SegmentDateTime hybrid. Repair-hint experiment is independently selectable. All eight diagnostics retained or improved the independently validated starting incumbent; no global infeasibility conclusion from rejected subprocesses.

| Case | Before | Baseline | Local cover | Repair hint | Cover + hint |
|---|---:|---:|---:|---:|---:|
| hard-14 | 577/579 | 577 | 579 | 577 | 579 |
| hard-15 | 775/777 | 775 | 775 | 775 | 775 |

Hard-14 cover wall 2.376s, solver 1.732s; cover+hint wall 2.958s, solver 2.221s. Hard-15 failed to improve in all four modes. New experimental NearFull=4 uses up to four solver seconds on local exact cover, then attempts strictly higher cardinality in the same deficit-derived neighborhood if time remains (without full-demand equality or exact cover). Reserves 500ms from overall deadline, clips solver/process time, avoids comfort search while below upper bound; original modes unchanged. New compact test verifies saturated cover and partial strict-improvement separation; 38 Python tests and targeted Go tests passed. Integrated benchmark build failed before any scenario ran because C: had ~20 MB free (Windows disk-full error). No complete full-matrix or integrated result for mode 4; independent saved-certificate re-open audit and full Go/vet regressions remain pending. The diagnostic test independently validates input and improved candidate during execution; outputs are retained in optimizer/hard15_results/near_repair_14_{baseline,cover,hint,cover-hint} and near_repair_15_{baseline,cover,hint,cover-hint}. Failed build directory is not a completed run. No previous certificates or user files deleted; no clinical DB, commit, push or deployment. Production default remains 20s. Retry only after freeing sufficient disk space or arranging safe alternate build storage. Reproduce using existing storage flags + -NearFull 4 -DayQuality 1, new unique run name.
