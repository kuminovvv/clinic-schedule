# Real-course read-only validation protocol (preparation only)

Status: **not authorized or executed**. The adaptive CP-SAT preview remains experimental and must not replace ordinary generation.

Synthetic least-privilege preflight (2026-12-06): an independently
authenticated `SELECT`-only PostgreSQL login successfully served two
preview-only HTTP requests on a disposable synthetic fixture (617/617
mandatory each), while INSERT, UPDATE, DELETE and CREATE were independently
denied with SQLSTATE 42501, and the database fingerprint stayed unchanged.
Details and resource caveats (including one 497.65 MiB / 512 MiB cgroup
peak) are in `SHADOW_READONLY_PREFLIGHT_20261206.md`. This does **not**
change the status above: real-data authorization, scoped live credentials,
standalone process startup and representative shadow comparisons are still
outstanding.

## Gate before any real clinical data is accessed

1. Obtain specific authorization for the environment, course scope, responsible operator, retention policy and approved handling of sensitive clinical information. Do not import patient identifiers or clinical records into benchmark logs, source control or synthetic result folders.
2. Use a **separately provisioned read-only PostgreSQL role** with SELECT permissions only. Prefer a controlled de-identified snapshot in an isolated environment. A read-only transaction within one endpoint is not sufficient to make the whole server read-only.
3. Use the separately guarded `CLINIC_PREVIEW_ONLY_SERVER=1` mode in the isolated experimental binary; it skips `migrate()` and `seedProcedures()`, registers only health and preview generation routes, and rejects generation without `preview=true`. The ordinary startup still runs migrations and exposes writes. Verify the isolated mode against a disposable SELECT-only database role before real-data access; route unit tests alone do not prove database isolation.
4. Keep `CLINIC_COURSE_OPTIMIZER` and production scheduling behavior untouched. Activate `CLINIC_COURSE_PREVIEW_OPTIMIZER=adaptive-cp-sat` only in the isolated experimental process.
5. Set an explicit clinic timezone and enforce environment-level limits on CPU, memory, network, request concurrency and query duration. The current 20-second optimizer budget is separate from snapshot loading, validation, optional sessions and HTTP response time.

## Required preflight and trial checks

- Verify read-only role privileges and a deliberately rejected write against a disposable database. Verify migrations, catalog seeding, write routes and non-preview generation cannot run in isolated mode.
- Snapshot all relevant settings, course plans, catalog, protected mandatory/optional appointments, patient absence dates, external room occupancy and existing reports consistently; validate hashes/counts before and after each replay. Keep any record-level comparison in the approved protected environment.
- Independently run `validateOptimizedSchedule`, `validateGeneratedCourse` and `validateFinalCourse` for every candidate. Check prerequisites, relaxing-first ordering, duration/preparation, minimum intervals, rolling weekly caps, room/patient overlap, breaks, stay ranges and protected sessions; retain a previously validated incumbent if search fails.
- Compare preview with ordinary generation *without saving either result*: mandatory placements first, worst-patient completion percentage and deficit distribution second, waiting time and patient-day gaps third. Record request and total latency, 20-second search cutoff, Python responses, memory and errors. Treat synthetic proven bounds as inapplicable to real courses unless freshly established by valid compatible proofs.
- Exercise DST, Cyrillic and mixed-case room names, off-grid occupied slots, empty rooms, legacy appointments, cancelled appointments, optional-only plans, conflicting protected appointments and concurrent read-only previews.
- Require zero validation failures and explicit review of discrepancies across a representative course sample before proposing any production change.

## Current synthetic evidence

The deterministic 30-course synthetic matrix contains 19,041 required appointments. Historical best-of-114 validated schedules total 18,304 (not a fresh preview). The v3 single fresh bounded preview reached 18,032 in 10.825 seconds mean; the next-stage experiments are tracked separately in `optimizer/benchmark30_results/`. These synthetic figures do not establish real-world clinical completeness, production latency or permission to connect to a working database.

## Sequential versus concurrent diagnosis experiment

The subsequent v4/v5 focused trials and complete v6/v7 passes explored overlapping the Python room diagnostic with Go incumbent improvement. All reported cases passed the independent synthetic audit; the observed gains were not reliable across full passes:

| Fresh 30-course run | Mandatory placed | Mean wall seconds | P90 seconds | Courses <=10 s | Full courses |
| --- | ---: | ---: | ---: | ---: | ---: |
| v3 baseline | 18,032 | 10.825 | 19.981 | 16 | 16 |
| v6 concurrent (>=1000 sessions) | 18,036 | 11.069 | 19.806 | 15 | 15 |
| v7 concurrent (>=2000 sessions) | 18,001 | 11.443 | 19.839 | 15 | 16 |
| v8 window-repair trial | 18,029 | 11.097 | 20.072 | 16 | 16 |

The measurements are single fresh passes on the same synthetic matrix and 4-CPU/512-MiB isolated Docker limits. Host contention and solver variability prevent attributing all differences to concurrency. The parallel room diagnostic/Go block was reverted after these results; it must not be promoted as an improvement. The v6/v7 result directories and validated certificates remain available for comparison, without substituting for a fresh run of later code.

The focused v8 trial exercised the newer `cpsat_preview_repair.py` coordinator on courses 29 and 30 after restoring sequential room diagnostics. Both passed independent audits but retained the Go incumbent: **2020/2241** and **2266/2748**. The local repair yielded no usable solver response in either trial. Its benefit remains unproven, and this is not a full 30-course pass.

The subsequent full v8 trial completed all 30 cases and passed the independent per-course audits, but returned **18,029/19,041** mandatory appointments, three fewer than v3, with 11.097 seconds mean runtime. The experimental local repair is therefore guarded behind `CLINIC_CP_PREVIEW_WINDOW_REPAIR=1` and disabled by default; this result provides no evidence for promoting the repair strategy. These v8 results refer to the benchmark binary compiled for that run, as subsequent source changes are not automatically part of a running benchmark.

## Updated synthetic readiness evidence (v15)

The separate adaptive preview now uses sparse frozen-date CP-SAT neighborhoods and reduced presolve/probing by default only when `CLINIC_COURSE_PREVIEW_OPTIMIZER=adaptive-cp-sat` is explicitly selected. They can independently be disabled with `CLINIC_CP_PREVIEW_SPARSE_FROZEN=0` and `CLINIC_CP_PREVIEW_FAST_PRESOLVE=0`. Across three validated fresh 30-course synthetic runs, v15 placed **18,154 / 18,153 / 18,149** of 19,041 requested appointments with mean times **8.107 / 8.556 / 8.665 seconds**. The latter two runs partly overlapped and are not controlled performance evidence. All 90 saved schedules passed independent Go certificate revalidation; no clinical scheduling rules were relaxed. The 18,230 fresh-cardinality target remains unmet.

The actual preview API completed three integration fixtures on a disposable synthetic PostgreSQL instance, including protected sessions, absences, off-grid occupancy and Cyrillic room shortages; appointment fingerprints stayed unchanged. The separate v15 experimental API Docker image was built and checked offline. Evidence resides in `benchmark30_results/preview_integration_v15/integration.log` and `benchmark30_results/adaptive_preview20_v15_sparse_presolve_full30/`. These checks prepare the *read-only* procedure described above but do not grant authorization to access real clinical data or establish production latency and reliability. The disposable database, network and temporary test binary were removed; production services were not changed.

## Updated synthetic evidence (v16 cardinality and v20 fairness)

The largest-course preview now uses a longer cardinality neighborhood first and a short, fixed-count greedy fairness recovery when enough time remains. These changes apply **only** to explicitly activated `adaptive-cp-sat` preview, can be disabled with `CLINIC_CP_PREVIEW_CARDINALITY_FOCUS=0` and `CLINIC_CP_PREVIEW_FAIR_GREEDY=0`, and are fully described in `EXPERIMENT.md`. All 30 cases in each full pass passed independent Go validation and `jointAudit`.

| Fresh synthetic full matrix | Mandatory placed / 19,041 | Mean wall s | P90 s | Peak MiB |
| --- | ---: | ---: | ---: | ---: |
| v16 cardinality, first pass | 18,173 | 7.589 | 17.303 | 252.95 |
| v16 cardinality, repeat | 18,162 | 7.770 | 17.301 | 252.10 |
| v20 cardinality + fairness | 18,157 | 7.821 | 17.423 | 251.87 |

The fixed-count fairness step improves the worst patient's synthetic completion on course-29 to 91.071% (v16 repeat 79.911%) and on course-30 to 78.873% (v16 repeat 69.758%). It does not certify global max-min fairness; different fresh course counts reflect bounded-search variability. The added balancing increased measured patient-day gaps relative to v16, so real-data readiness must compare **mandatory count, exact worst-patient completion, individual waiting and request-level latency** separately. The target 18,230 mandatory placements is not yet reached. The new image `clinic-schedule-cpsat-preview:v20-local` was built locally, without deployment or real database access.
