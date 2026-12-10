# Bounded50 research: actual 20/60/120-second solver budgets

Date: 2026-12-06. **Synthetic research only; production remains NO-GO.**
This is a limited timing study, not evidence of repeatable fresh 50/50
optimality or authorization to access real clinical data.

## Why the existing 20-second cap needed research plumbing

The 20-second limit was enforced at several separate levels:
the Go Bounded50 benchmark test, peak-overload PowerShell profile, and
both exact phase budget expressions in `adaptiveCoursePreviewTrial`.
For the 120-second case, Python `cpsat_compact.py` also independently
rejected `CLINIC_CP_SECONDS > 60`; the Go child-environment sanitizer
removed inherited `CLINIC_CP_*` research flags, and the Go aggregate
trace parser refused events longer than 60 seconds. Two initial
120-second error-24 runs therefore returned to the Go fallback after
rejecting CP-SAT in less than one second. The resulting 797/805 and
795/805 **are invalid as long-budget CP-SAT comparisons** and are
excluded from the evidence table.

The corrected research path explicitly requires a Bounded50 test case,
shortTrial, a matching 60/120-second research opt-in, and an independently
passed Python 120-second segment-date budget gate. Only the guarded
test phase forwards that flag to the Python child. Normal production
calls have `shortTrial=false` and retain the original cap.

## Valid fresh single-seed comparison

All rows use **seed 2**, 4 CPUs, a constant 1,024 MiB Docker cgroup cap,
network disabled, no reference solution hint, count probe + trace +
fairness tie-break + ordinary activation. Times are measured wall time,
not nominal budgets. Each Bounded50 test performed its normal Go
clinical audit before writing the certificate.

| Case | Allowed budget | Placed / proven upper | Worst-patient completion | Total wall s | Exact phase s | Exact solver s |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| error-11 | 20s | 543/548 | 75% | 17.56 | 15.78 | 14.37 |
| error-11 | 60s | **548/548** | 75% | 19.44 | 13.75 | 12.82 |
| error-11 | 120s | **548/548** | 75% | 21.37 | 15.02 | 13.89 |
| error-24 | 20s | **805/805** | 60% | 16.47 | 9.62 | 8.42 |
| error-24 | 60s | **805/805** | 60% | 56.34 | 48.04 | 46.88 |
| error-24 | 120s | **805/805** | 60% | 76.65 | 64.80 | 63.30 |

Run directories, all under `optimizer/hard15_results/`:

- `bounded50_timebudget20_20261206_01/` (error-11 certificate/log only:
  the next case was not attempted because the host RAM guard blocked it)
- `bounded50_timebudget60_error11_20261206_01/`
- `bounded50_timebudget120_error11_20261206_01/`
- `bounded50_timebudget20_error24_20261206_02/`
- `bounded50_timebudget60_error24_20261206_02/`
- `bounded50_timebudget120_error24_20261206_03/`

The 60-second error-24 run needed four Master/Day validation rounds and
six proven daily cuts before the complete schedule. The 120-second run
needed four validated cardinality rounds and seven cuts before reaching
805; an additional fairness round could not invalidate the saved
complete result. Hence actual extended search was used.

By contrast, the 60-second error-11 run attained 548 in **under 20
seconds of total wall time**. Its longer declared budget changed the
per-stage allocation (e.g. count-probe Master time), but stochastic
solver behavior makes causality uncertain. Most importantly,
the 20-second error-24 run already attained the full upper. **A larger
budget cannot be treated as proof of automatic or monotonic quality
improvement.**

## Further replication and constraints

With **seed 3** and the identical 20s/4CPU/1,024MiB configuration,
`bounded50_timebudget20_error11_seed3_20261206_01/` returned
**543/548**, worst-patient 75%, wall 17.39 seconds. This confirms the
short-budget gap can recur at a different seed. A later seed-3 run
`bounded50_timebudget60_error11_seed3_20261206_02/` with the same
4CPU/1,024MiB setup and the 60-second budget reached **548/548**,
worst-patient 75%, in **19.03 s** (exact phase 13.07 s). All eight
valid seed-2/seed-3 certificates were independently revalidated by
`TestBounded50SavedResults`.

The corresponding initial `count` Master probe received **about
2.87 s** at the 20-second budget and returned `UNKNOWN`. With the
60-second budget, it was allocated **about 10.87 s** and found an
`OPTIMAL` solution by 7.59 s. For seed 2, the analogous count-probe
was allocated 2.87 s (`UNKNOWN`) versus 10.88 s (upper reached).
That explains why **two 60-second-budget runs each finished under
20 seconds of total wall time while reaching 548/548**. It points to
time *allocation within the initial Master probe*, not simply a need
for a longer response deadline. The four-worker CP-SAT run is not
deterministic enough to claim causality from two seeds alone.

An earlier seed-3 60-second attempt was **blocked before launch** by
the unchanged host free-RAM guard; it is neither a solver failure nor
a valid result. Additional multi-seed data are needed before estimating
success probabilities.

Synthetic research runs may sample the host's free RAM again after
the Go test binary is compiled, but **must never start** while free
physical memory is less than 3,500,000 KiB. The initial case batch
and several later preflights were blocked; none of those blocked cases
are entered as solved cases.

## Conclusion and next engineering action

The study demonstrates that the exact phase **can** execute for
substantially more than 20 seconds, and can use that time to close
several proven daily conflicts. It does **not** demonstrate a repeatable
upper-bound guarantee at 60 or 120 seconds.

**Immediate next hypothesis:** within the original *20-second* budget,
test reallocating roughly **5–8 seconds** to the proven-upper
count-probe (currently around 2–3 seconds on error-11), with a firm
global deadline and adequate exact-day validation reserve. Compare
repeated fresh outcomes on the difficult cases and a larger unbiased
matrix, without relaxing medical constraints or treating `UNKNOWN`
as proof of infeasibility. The proposal is **not yet implemented**.

If that fails to stabilize outcomes, the next architectural milestone
is an isolated **deep-search candidate** built from the same immutable
snapshot, retaining the *best independently audited* schedule across
seeds/budgets rather than accepting the latest result. Comparison order:
mandatory appointments, covered patients, exact worst-patient
fraction, then secondary comfort. No candidate is written to the
production calendar, and no stale snapshot is publishable.

The current production/default scheduling path, default 20-second
short-trial behavior and all hard clinical rules remain unchanged.
No background job has been created by this study.

## Reproduction, research only

```powershell
# Only from backend with the approved synthetic benchmark image,
# sufficient free host RAM, and a unique RunName on each invocation:
./optimizer/benchmark_hard15.ps1 -Profile peak-overload -Bounded50 -Indices 36,49 -WindowRepair 1 -SegmentSeed 2 -SegmentPartialCountTarget 1 -SegmentCountProbe 1 -SegmentTrace 1 -SegmentFairTiebreak 1 -ResearchBudgetSeconds 20 -ResearchMemoryMiB 1024 -RunName timing_repro_20
# Repeat with -ResearchBudgetSeconds 60 / -RunName timing_repro_60
# Repeat with -ResearchBudgetSeconds 120 / -RunName timing_repro_120
```

Check `TestBounded50SavedResults` with the corresponding synthetic input,
result directory and exact subset before considering any outcome verified.
Do not mix the frozen reference certificate with research inputs or hints.
