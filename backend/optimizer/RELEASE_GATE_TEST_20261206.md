# CP-SAT pre-production test gate — 2026-12-06

## Decision: NO-GO for real clinical production

This report records **fresh synthetic-only, isolated** tests. It is not a
deployment authorization. No live clinic database was accessed, no real
calendar was modified, no production optimizer flag was enabled, and no
benchmark witness or frozen result was used as a search hint.

**Synthetic HTTP/staging checks: PASS. Clinical validation of obtained
results: PASS. Repeatable maximal cardinality and authorized real-data
read-only shadow checks: NOT MET.**

## Execution environment

- Host: Windows workspace; required host free-RAM guard at least 3,500,000 KiB.
  The guard temporarily blocked a test attempt when host memory was low;
  heavy tests began only after it passed.
- CP-SAT/Bounded50 containers: 4 CPU, 512 MiB memory and swap cap,
  no network, 20-second preview budget.
- HTTP integration: local disposable synthetic PostgreSQL 17, 256 MiB,
  internal Docker-only network with no published ports; API test process
  limited to 4 CPU / 512 MiB, with 30-second HTTP write timeout.
- Test-only HTTP admission gate admits one preview and rejects concurrent
  overload. **This gate is not implemented as a production server admission
  guarantee.**

## Clinical and build regressions

| Gate | Fresh result |
|---|---|
| Python CP-SAT unittest discovery | 131 tests, PASS |
| Bounded50 comparison tests | 6 tests, PASS |
| `go test ./... -count=1` | PASS (database-dependent tests run separately below) |
| `go vet ./...` | PASS |
| PowerShell benchmark syntax check | PASS, both scripts |
| `git diff --check` | PASS; Windows LF/CRLF warnings only |
| Frozen Bounded50 manifest and certificate SHA256 | MATCH |

## Isolated synthetic HTTP / crash / concurrency

Results under `optimizer/hard15_results/`:

- `candidate_http_release_gate_20261206_01/`:
  `candidate-http.log`, `existing-api.log`, `checkpoint.log`.
  HTTP integration and retry **617/617**; four simultaneous overload
  requests rejected promptly with HTTP 503; canceled requests release DB
  resources; preview remains read-only (before/after database fingerprint
  unchanged). Independent clinical audit covers linked/protected and
  legacy sessions, absences, off-grid occupied slots and room shortage.
  A missing-Python fallback returned a **clinically checked 604/617**;
  this is degraded cardinality, not full recovery.
- `candidate_http_live_release_gate_20261206_01/`:
  `live-http.log`. Cancellation of an **already running real Python
  child** reaped it and released DB connections. Retry **617/617**;
  four overload requests HTTP 503; cgroup peak 436,469,760 bytes
  (416.25 MiB), OOM and OOM-kill zero.
- `candidate_http_memory_release_gate_20261206_01/`:
  `memory-series.log`. Six sequential full HTTP previews **617/617
  each**, independently audited; all six requests below 20 s
  (13.49–14.22 s). Cgroup peak 431,783,936 bytes (411.78 MiB);
  cgroup OOM/OOM-kill/limit events zero. One Python child maximum,
  none retained after each request; cgroup idle current approximately
  24–26 MiB after each run. No observed cumulative memory leak in
  this six-run fixture.
- In the main HTTP suite a deliberately interrupted exact solver recovered
  a valid checkpoint (441 scheduled out of 579 requested) instead of
  exposing an unvalidated partial schedule.

All experimental PostgreSQL containers and Docker networks were removed
by their harnesses. Post-test `docker ps` was empty.

## Fresh repeatability: hard Bounded50 cases

Two independent fresh identical-configuration runs (same `SegmentSeed=2`,
count-probe, fairness tie-break and standard activation-on profile):

| Case | Proven count upper | Run A placed | Run B placed | Worst-patient completion |
|---|---:|---:|---:|---:|
| error-04 | 397 | **397** | **397** | 20% |
| error-11 | 548 | **544** | **540** | 75% |
| error-24 | 805 | **801** | **805** | 60% |

Run A: `bounded50_release_gate_a_20261206_01/`; Run B:
`bounded50_release_gate_b_20261206_01/`. Every case completed within
20 seconds (maximum 18.44 s); peak 356.96 MiB on error-11, 395.24 MiB
on error-24, all under 512 MiB; no OOM. **All six fresh saved
certificates passed independent Go `TestBounded50SavedResults`.**

Only **three of six** case-runs hit their proven upper. Error-11 never did;
error-24 did so only in the second run. These results disprove a claim of
repeatable maximal scheduling under this workload. They do not replace
or reproduce the frozen 50/50 *certificate collection*, nor constitute
a fresh repeated 50-case benchmark.

## Not executed / remaining release gates

1. **Real-data authorization missing.** No permission/scope/retention or
   separately provisioned PostgreSQL SELECT-only role was supplied.
   Therefore no real patient snapshot, clinic shadow preview, live
   non-write privilege failure test, or real-data compare was run.
2. Production-level request admission/backpressure is **not yet proven**;
   the HTTP concurrency gate exercised above is test-only.
3. No fresh *repeated full 50-case* upper-bound result; demanding scenarios
   already fail the proven bound. No formal guarantee of max-min fairness
   across real cohorts or late count gains.
4. No production-grade concurrency and host co-tenancy capacity study,
   authorized read-only role + API startup verification, real time-zone/DST
   stress on a representative protected snapshot, or controlled rollout/
   rollback drill.
5. Existing workspace includes pre-existing changed and untracked files.
   The release patch set requires separate review/build provenance.

**Next acceptable step:** controlled staging/shadow with an explicitly
approved, de-identified or read-only snapshot and a SELECT-only account,
full independent audit and request-level metrics, without enabling any
production write path. Production optimizer stays unchanged.

## Reproduction (isolated; RAM guard required)

From the backend directory, use distinct `-RunName` values for every
rerun. Existing output directories are intentionally immutable.

```powershell
# After verifying >= 3,500,000 KiB free physical memory:
./optimizer/benchmark_candidate_http.ps1 -RunName candidate_http_repro_a
./optimizer/benchmark_candidate_http.ps1 -RunName candidate_http_repro_b -LiveOnly
./optimizer/benchmark_candidate_http.ps1 -RunName candidate_http_repro_c -SeriesOnly

./optimizer/benchmark_hard15.ps1 -Profile peak-overload -Bounded50 -Indices 29,36,49 -WindowRepair 1 -SegmentSeed 2 -SegmentPartialCountTarget 1 -SegmentCountProbe 1 -SegmentTrace 1 -SegmentFairTiebreak 1 -RunName bounded50_release_repro_a
# The same flags with unique -RunName bounded50_release_repro_b
```

Reproduction of audits additionally requires
`CLINIC_BOUNDED50_INPUT_DIR`,
`CLINIC_BOUNDED50_VERIFY_RESULTS` and
`CLINIC_BOUNDED50_VERIFY_SUBSET`, then
`go test ./cmd/api -run '^TestBounded50SavedResults$' -count=1 -v`.
