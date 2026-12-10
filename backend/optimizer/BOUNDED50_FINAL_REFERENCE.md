# Bounded50 final MaxPartial reference

Date: 2026-12-04. Branch: `experiment/cpsat-scheduler`.

## Decision

Freeze `bounded50_maxpartial_final_reference1` as the current synthetic
reference run for the 20-second, four-worker segmented MaxPartial profile.
This supersedes the earlier 400 MiB experiment gate: the accepted isolated
container limit is 512 MiB. A peak around 408 MiB is not a blocker; this run's
largest observed peak was 427.52 MiB, with no `memory.max`, OOM or OOM-kill
events. Do not reduce worker count merely to save memory at the cost of
appointments.

This is a reference configuration, not a production rollout. The MaxPartial
path remains explicitly opt-in and the ordinary preview/default behavior
has not been enabled or changed for production.

## Frozen configuration

- 50 deterministic Bounded50 inputs from `bounded50_reference_v2`, each run
  once, sequentially; no best-of retries and no reference witness hints.
- 20-second preview budget, `ShortTrial=1`, 4 CPU workers, 512 MiB cgroup
  memory and swap limit, network disabled, no database.
- `SegmentDateTime=1`, `SegmentActivate=1`, `SegmentCompulsory=1`,
  `SegmentPartial=1`, `SegmentMaxPartial=1`, `SegmentCheckpoint=1`.
- `SegmentWorkers=4`, `SegmentPortfolio=release`,
  `SegmentAdaptiveWorkers=0`, `SegmentMemory=2`, `SegmentReuse=2`,
  `SegmentProfile=1`.
- `SegmentFixed=1`, `SegmentLinkedFixed=1`, `FixedNearFull=1`, `NearFull=2`,
  `DayQuality=1`, `FixedDayQuality=1`, `ExtraCount=1`, `ResidualComfort=1`.
- `SegmentPartialTarget=0`, `SegmentPartialCountTarget=0`, `HybridExact=0`,
  `FinalComfort=0`, `LinkedSearch=0`, `ExactCover=0`, `ExactGrid=0`.
- The MaxPartial-only room diagnostic uses pressure priority to decide which
  exact room relaxations receive the bounded diagnostic time first. This is
  only an ordering heuristic: it is not a capacity cap. The Go caller accepts
  only `OPTIMAL` room maxima as proven caps; unknown or timed-out rooms remain
  unconstrained.
- Mandatory count is optimized first; patient coverage is the secondary
  master objective. Existing medical constraints, fixed/protected sessions,
  linked-preparation matching and independent Go validation remain enforced.

## Fresh full-matrix result

Run artifacts: `optimizer/hard15_results/bounded50_maxpartial_final_reference1/`

| Metric | Result |
|---|---:|
| Courses | 50/50 completed |
| Fully feasible courses | 25/25 at full demand |
| Overprescribed courses at independent upper bound | 23/25 |
| All courses at independent upper bound | 48/50 |
| Mandatory placed | 19,971 / 20,066 |
| Sum of independent per-course upper bounds | 19,976 |
| Unavoidable missing | 90 |
| Avoidable missing relative to proven upper bounds | 5 |
| Coverage of summed independent upper bound | 99.975% |
| Patients receiving zero appointments | 0 |
| Minimum worst-patient completion | 20% |
| Protected appointments retained | 6 |
| Maximum preview wall time | 19.09 s (`bounded50-error-24`) |
| Maximum cgroup peak | 427.52 MiB (`bounded50-error-24`) |
| Cases above 408 MiB | 1/50 |
| Cases above 512 MiB | 0/50 |
| OOM / OOM-kill / `memory.max` events | 0 / 0 / 0 |

The only two courses below their independent upper bound are:

| Case | Placed | Independent upper | Avoidable missing |
|---|---:|---:|---:|
| `bounded50-error-05` | 661 | 662 | 1 |
| `bounded50-error-24` | 801 | 805 | 4 |

All other 48 cases attain their independent upper bounds. The 90 other
missing appointments are proven unavoidable by the per-course input proofs.
The 50-course sum is therefore five appointments below the summed proven
maximum, not a claim of global optimality for the two cases above.

## Comfort evidence and limits

All 25 full-demand courses have an accepted `quality-times` result with
recorded before/after gaps. Across those same 25 courses, generated daily
waiting fell from 368,760 to 61,470 minutes (83.33%). The accepted quality path
keeps the daily patient/procedure assignments and durations unchanged, rejects
any increase in an individual patient-day gap, and does not reduce the
worst-patient completion ratio. For fixed/protected sessions,
`cpFixedComfortCompare` includes the immutable occupied intervals in both
measurements.

The 25 overprescribed courses have no accepted quality result. The exact
DayQuality model requires a full date-fixed incumbent, while the 20-second
`ShortTrial` profile marks the deadline as tight and skips the residual
comfort phase for partial schedules. Their medical validity and cardinality
were independently checked, but the historical patient-day comfort criterion
is not established for those partial schedules. Do not interpret the enabled
`DayQuality`, `FixedDayQuality` and `ResidualComfort` flags as a 50/50 comfort
pass.

## Comparison with the previous 50-course ReleaseRound baseline

The prior fresh baseline is `bounded50_release_first1`.

| Metric | ReleaseRound baseline | Final MaxPartial |
|---|---:|---:|
| Courses at independent maximum | 35/50 | 48/50 |
| Mandatory placed | 19,880 | 19,971 |
| Avoidable missing | 96 | 5 |
| Unavoidable missing | 90 | 90 |
| Patients with zero appointments | 3 | 0 |
| Maximum wall time | 18.37 s | 19.09 s |
| Maximum peak memory | 379.17 MiB | 427.52 MiB |

The final profile places 91 more mandatory appointments, removes 91
avoidable misses and brings 13 additional courses to their independent
maximum. Runtime remains below the 20-second preview budget. Peak memory is
higher but remains below the isolated 512 MiB limit without OOM events.

## Historical 39-course full-feasibility and comfort reference

The earlier profile the user recalled is present in four saved runs:
`hard15_short20_fixed_dayquality_regression15` (15 courses),
`independent15_short20_fixed_dayquality_regression15` (15),
`linked_protected_short20_fixed_dayquality6` (6), and
`linked_protected_short20_fixed_dayquality_holdout_repeat3` (3). Together
they cover 39 fully feasible synthetic courses. This is a historical
four-run reference collection, not one newly executed 39-course batch.

| Metric | Historical profile | Fresh ReleaseRound on the same 39 input groups |
|---|---:|---:|
| Mandatory placed | 17,080 / 17,080 | 17,080 / 17,080 |
| Full courses | 39 / 39 | 39 / 39 |
| Minimum worst-patient completion | 100% | 100% |
| Final generated daily gap | 96,590 min | 101,670 min |
| Maximum wall time | 18.295 s | 18.348 s |
| Maximum peak memory | 418.50 MiB | 392.87 MiB |

The historical profile used four workers, a 20-second budget, `DayQuality=1`
and `FixedDayQuality=1`; it predates the ReleaseRound portfolio and did not
enable `SegmentMaxPartial`. Its saved logs contain the quality phase for all
39 courses. The independent Go comfort guard preserves each patient-day's
assignments and rejects a candidate if any patient's daily waiting increases,
including days with protected sessions. Its 96,590-minute aggregate meets the
historical comfort target exactly. The observed 418.50 MiB peak exceeded the
old 400 MiB experiment gate, but is below the currently accepted 512 MiB
isolated limit; OOM and OOM-kill counts were zero.

### Selected profile for fully feasible courses

Choose **PEAK** (the historical `v16-best-count` profile with `DayQuality` and
`FixedDayQuality`) as the primary reference for fully feasible workloads. The
39 input SHA-256 fingerprints match the later ReleaseRound comparison exactly.
Both profiles placed every mandatory appointment and passed all 39 quality
checks, but the historical profile was faster on every reported time
quantile:

| Time metric | Historical profile | ReleaseRound | Improvement |
|---|---:|---:|---:|
| Mean per course | 5.990 s | 6.482 s | 7.6% faster |
| Median | 4.105 s | 4.334 s | 5.3% faster |
| P90 | 15.087 s | 15.795 s | 4.5% faster |
| Maximum | 18.295 s | 18.348 s | 0.3% faster |

It also reduced generated waiting by 5,080 minutes (5.0%). The combined
portfolio is not eligible for this selection: its saved 39-course comparison
has only 38 accepted quality results and 118,410 waiting minutes. The
PEAK is therefore the selected full-feasibility/comfort model for this matrix,
with `SegmentMaxPartial` off and four workers. `SegmentPartial` remains the
separate checkpoint-recovery mechanism.

### Fresh PEAK overload stress test

Run: `peak_bounded50_stress_20261204_01`, using the exact 50 Bounded50 input
hashes and the historical PEAK settings, with `SegmentMaxPartial=0`.

| Metric | PEAK stress result |
|---|---:|
| Completed and independently audited | 50/50 |
| Full-demand courses at upper bound | 25/25 |
| All courses at independent upper bound | 34/50 |
| Mandatory placed | 19,871 / 20,066 |
| Avoidable gap to upper bounds | 105 |
| Unavoidable missing | 90 |
| Maximum wall time | 18.487 s |
| Maximum cgroup memory | 395.94 MiB |
| OOM / OOM-kill / `memory.max` events | 0 / 0 / 0 |

All 25 full-demand courses accepted `quality-times` and reduced generated daily
gap minutes from 368,760 to 61,020 (-83.45%). No overprescribed course accepted
the quality phase; three patients across those partial courses received zero
appointments. The 50 certificates were independently reopened by
`TestBounded50SavedResults`; all input fingerprints, Go validations, fairness
audits and independent upper-bound checks passed.

On the exact same 50 input hashes, the separate MaxPartial reference reached
48/50 upper bounds, placed 19,971 appointments and left no patient at zero, at
the cost of a higher 427.52 MiB peak. Keep the profiles separate: PEAK is the
full-feasibility/comfort choice; MaxPartial is the better overloaded-cardinality
choice, and neither establishes comfort on partial schedules.

### Workload-specific PEAK hybrid selection

The offline runner now exposes `-Profile peak-overload`, a frozen alias for
the validated four-worker, 512 MiB, 20-second `SegmentMaxPartial=1` release
configuration. It is restricted to Bounded50 overload indices 26..50. PEAK
remains unchanged for fully feasible courses.

The best-per-case overload collection
`peak_overload_maxpartial_best_20261204_01` selects among repeated runs with
identical input SHA-256 values; it is explicitly a multi-run best-of reference,
not a single batch. All 25 selected certificates were independently reopened
and checked against the input, clinical validator, fairness audit and
independent upper bound.

| Workload | Placed | Upper bound | At upper |
|---|---:|---:|---:|
| PEAK, 25 fully feasible courses | 9,988 / 9,988 | 9,988 | 25/25 |
| PEAK-OVERLOAD, 25 overloaded courses | 9,985 / 10,078 | 9,988 | 24/25 |
| Combined workload-specific selection | 19,973 / 20,066 | 19,976 | 49/50 |

All 25 PEAK full courses retained accepted DayQuality checks and reduced
generated daily gaps 368,760 -> 61,020 (-83.45%). In the selected overload
collection no patient has zero appointments. The former zero-coverage patients
now receive error-17 patient 14: 1/1, error-19 patient 12: 1/3, and error-20
patient 17: 3/5. These partial schedules do not inherit the full-course
comfort guarantee.

At the time this best-of collection was frozen, its only remaining upper-bound
gap was three appointments in error-24 (802/805). Repeated results ranged from
796 to 802. The selected artifact's `selection.json` identifies the source run
for each case. A later, separately audited case-specific improvement is
registered below; this historical collection itself remains unchanged.

This historical profile is the full-feasibility/comfort reference. The
Bounded50 MaxPartial profile is the separate overloaded-workload cardinality
reference. Their input matrices and cardinalities differ, so their aggregate
waiting totals must not be compared as if they measured the same workload.
The separate 30-course `final_best_unified_stage3_verified` result is not the
39-course comfort reference: it placed 18,304/19,041, attained 29/30 course
upper bounds, retained seven unresolved appointments, and had a 76.13-second
maximum selected-run time.

The historical 39-course selection is not certified on the overloaded
Bounded50 matrix. PEAK's fresh stress run reached 34/50 independent upper
bounds; the separate MaxPartial best-of collection reached 49/50 across the
workload-specific hybrid selection. No single saved full-matrix solver run
reached 50/50. Do not claim that one configuration has demonstrated both
39/39 full-feasibility comfort and 50/50 overloaded cardinality.

## Subsequent case-specific reference: WR-805

After the best-of collection above was frozen, a targeted window repair found
and independently audited a better certificate for `bounded50-error-24`.
The result is named **WR-805 (Window Repair 805)** and is registered at
`optimizer/hard15_results/error24_window_repair_patient91314_20261204_01/`.

| Metric | Historical collection | WR-805 |
|---|---:|---:|
| Placed | 802 | **805** |
| Independent upper bound | 805 | **805** |
| Avoidable missing | 3 | **0** |
| Unavoidable missing | 8 | **8** |
| Worst-patient completion | 60.0% | **60.0%** |

WR-805 uses the existing `repair_days()` implementation in
`optimizer/cpsat_window_repair.py`, restricting the repair to patients 9, 13
and 14. It ran with a 20-second budget, four workers and a 512 MiB memory
limit. The independent Go candidate audit passed twice. The certificate input
fingerprint matches the original error-24 reference input; the certificate
SHA-256 is recorded in the WR-805 manifest and README.

The old `peak_overload_maxpartial_best_20261204_01` directory and its 802
certificate are intentionally preserved. WR-805 is used as the error-24
replacement in the canonical 50-case portfolio described next.

WR-805 is a synthetic benchmark reference only. It does not change the
production optimizer, ordinary preview defaults, or the reference choice for
other workloads.

## Canonical 50-case reference portfolio: Bounded50 Universal Reference WR-805

The complete reference bundle is now materialized at
`optimizer/hard15_results/bounded50_universal_reference_wr805_20261204_01/`.
It contains all 50 independently auditable certificates, `selection.json`,
`reference.json`, `settings.json`, `audit.json` and a reproduction README.

| Aggregate metric | Canonical portfolio |
|---|---:|
| Cases | **50/50** |
| Full-demand cases | 25/25 |
| Overloaded cases | 25/25 |
| Mandatory appointments placed | **19,976 / 20,066** |
| Sum of independent per-case upper bounds | **19,976** |
| Cases at independent upper bound | **50/50** |
| Avoidable missing | **0** |
| Unavoidable missing | **90** |
| Patients with zero appointments | **0** |

This is a **single canonical reference portfolio**, not one solver profile or
one invocation: it selects PEAK for the 25 full-demand cases, PEAK-OVERLOAD
best-per-case for 24 overloaded cases, and WR-805 for `bounded50-error-24`.
The 50 certificates were reopened against the original v2 input manifest and
passed `TestBounded50SavedResults` as one complete 50-case audit. The input
manifest SHA-256 is
`116b0b56d2702006d190c5a6fe77ceaf839f6a974d34570cdd06807e44e8972b`.

Comfort scope remains split: all 25 full-demand cases have accepted
`quality-times` evidence; the 25 overloaded/partial schedules have clinical,
fairness and cardinality audits but do not inherit the full-course comfort
guarantee. This synthetic portfolio is not a production rollout and does not
change the default optimizer.

## Independent verification and regression checks

- `TestBounded50SavedResults`: all 50 saved certificates reopened and
  independently audited; all input fingerprints and upper-bound proofs
  matched. Protected appointments and full-plan fairness were checked.
- Python optimizer suite: 111/111 tests passed.
- `go test ./... -count=1`: passed.
- `go vet ./...`: passed.
- `TestPlanted15SavedCertificates`: 15/15 passed.
- `TestUser15SavedCertificates`: 15/15 passed.
- `TestCPVerifyReferences`: 7/7 frozen references passed.
- Disposable synthetic PostgreSQL/HTTP integration: preview, overload,
  retry, cancellation, read-only routes and checkpoint recovery passed.
- Live HTTP child-process test: cancellation reaped the child and released
  the DB transaction; subsequent retry placed 617/617.
- Six-run HTTP memory series: all six runs placed 617/617; Python child count
  returned to zero after each run and after settling. Peak 435.92 MiB, no OOM.
- All disposable containers and internal networks were removed by the test
  harness. No real clinical database was accessed.

## Reproduction

From `backend`, use a new run name (the runner is create-only):

```powershell
./optimizer/benchmark_hard15.ps1 -Bounded50 -Indices (1..50) -BudgetSeconds 20 -ShortTrial 1 -ExtraCount 1 -ResidualComfort 1 -SegmentDateTime 1 -SegmentActivate 1 -SegmentCompulsory 1 -SegmentReuse 2 -SegmentWorkers 4 -SegmentPartial 1 -SegmentMaxPartial 1 -SegmentCheckpoint 1 -SegmentMemory 2 -SegmentProfile 1 -SegmentPortfolio release -SegmentFixed 1 -SegmentLinkedFixed 1 -FixedNearFull 1 -NearFull 2 -DayQuality 1 -FixedDayQuality 1 -RunName another_bounded50_reference
```

Then reopen the results independently:

```powershell
$env:CLINIC_BOUNDED50_INPUT_DIR = (Resolve-Path optimizer/bounded50_reference_v2).Path
$env:CLINIC_BOUNDED50_VERIFY_RESULTS = (Resolve-Path optimizer/hard15_results/another_bounded50_reference).Path
go test ./cmd/api -run '^TestBounded50SavedResults$' -count=1
Remove-Item Env:CLINIC_BOUNDED50_INPUT_DIR,Env:CLINIC_BOUNDED50_VERIFY_RESULTS
```

## Limits

All Bounded50 inputs are deterministic synthetic cases. This evidence does
not authorize use on a working clinical database, prove behavior on arbitrary
real courses, or establish production memory availability under concurrency.
The real-data read-only validation protocol remains separate and has not been
executed. Keep the production optimizer selection unchanged until that
protocol and a separately approved real-data review are completed.
