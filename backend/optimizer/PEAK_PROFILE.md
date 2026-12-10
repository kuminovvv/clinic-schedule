# PEAK — selected full-feasibility profile

PEAK is the short name for the selected historical `v16-best-count` profile
with `DayQuality=1` and `FixedDayQuality=1`. The runner accepts
`-Profile peak`; it writes `profile: PEAK` while retaining
`preset: v16-best-count` in settings and certificates for compatibility with
the archived reference runs. Its companion `PEAK-OVERLOAD` profile uses the
same solver family and resource envelope, but enables `SegmentMaxPartial` and
the release portfolio for overprescribed courses.

## Frozen settings

- Adaptive solver, `v16-best-count` preset, packing enabled.
- 20-second preview budget; short-trial mode enabled.
- Four workers, 512 MiB memory and swap limit, network disabled, no database.
- `DayQuality=1`, `FixedDayQuality=1`, `ResidualComfort=1`.
- `SegmentDateTime=1`, `SegmentActivate=1`, `SegmentCompulsory=1`,
  `SegmentReuse=2`, `SegmentPartial=1`, `SegmentCheckpoint=1`.
- `SegmentMemory=2`, `SegmentProfile=1`, `SegmentFixed=1`,
  `SegmentLinkedFixed=1`, `FixedNearFull=1`, `NearFull=2`.
- `SegmentMaxPartial=0`, `SegmentPortfolio=off`,
  `SegmentAdaptiveWorkers=0`, `FinalComfort=0`, `HybridExact=0`.
- `ExtraCount=1`; linked search, exact cover and exact grid are disabled.

`SegmentPartial` is checkpoint recovery; it is not the overloaded-workload
`SegmentMaxPartial` mode. PEAK is selected for fully feasible courses. Comfort
is only established on full schedules for which the DayQuality stage is
accepted; partial overloaded schedules do not inherit that guarantee.

## Reproduction and stress test

Run the full 50-course synthetic overloaded matrix with the exact PEAK settings:

```powershell
./optimizer/benchmark_hard15.ps1 -Profile peak -Bounded50 -Indices (1..50) -RunName peak_bounded50_stress_20261204_01
```

For a workload-specific hybrid, run the fully feasible and overloaded halves
separately. `PEAK-OVERLOAD` is restricted to Bounded50 indices 26..50:

```powershell
./optimizer/benchmark_hard15.ps1 -Profile peak -Bounded50 -Indices (1..25) -RunName peak_full_20261204_01
./optimizer/benchmark_hard15.ps1 -Profile peak-overload -Bounded50 -Indices (26..50) -RunName peak_overload_20261204_01
```

`PEAK-OVERLOAD` freezes the historical resource envelope (4 CPUs, 512 MiB,
20 seconds), enables `SegmentMaxPartial=1` and the `release` portfolio, and
retains `DayQuality=1` / `FixedDayQuality=1`. The quality phase is accepted
only for full schedules; no comfort claim is made for partial overloads.

The runner automatically enables the historical FixedDayQuality comparison
guard for this matrix. It uses `bounded50_reference_v2`, independent upper
bounds, Go clinical validation and certificate output. The run is isolated in
Docker with 4 CPUs, 512 MiB, no network and no database. Results are written to
`optimizer/hard15_results/<RunName>/`; prior runs are never overwritten.

The 50-course matrix deliberately contains 25 fully feasible and 25
overprescribed courses. Report full-course cardinality and accepted comfort
results separately from the partial-course upper-bound gaps. Do not claim
comfort on partial schedules or 50/50 upper-bound attainment unless the fresh
certificates establish it.

### Fresh stress-test result — 2026-12-04

Artifacts: `optimizer/hard15_results/peak_bounded50_stress_20261204_01/`.

| Metric | PEAK result |
|---|---:|
| Scenarios completed and validated | 50/50 |
| Fully feasible courses at full demand and upper bound | 25/25 |
| All courses at independent upper bound | 34/50 |
| Mandatory placements | 19,871 / 20,066 |
| Sum of independent upper bounds | 19,976 |
| Unavoidable missing | 90 |
| Avoidable gap to upper bounds | 105 |
| Mean / median / P90 wall time | 10.563 / 9.328 / 17.746 s |
| Maximum wall time | 18.487 s |
| Maximum cgroup memory | 395.94 MiB |
| OOM / OOM-kill / memory.max events | 0 / 0 / 0 |

All 25 full-demand courses accepted `quality-times`; generated daily gap
minutes fell from 368,760 to 61,020 (-83.45%), with the existing no-worse
patient-day guard. No partial course accepted the quality phase. The 25
overprescribed courses include three patients with zero appointments, so PEAK
does not establish fairness or comfort for partial overloaded schedules.

All 50 input SHA-256 values match the earlier
`bounded50_fixeddayquality_first1` run. The repeated run again reached 34/50
upper bounds; placements differed by five (19,871 vs 19,876), showing small
search variation under identical inputs. Mean and maximum times were 10.563 s
and 18.487 s, versus 10.907 s and 19.363 s in the earlier run.

`TestBounded50SavedResults` independently reopened and audited all 50 result
certificates against the deterministic inputs and independent upper-bound
proofs. `go test ./... -count=1`, `go vet ./...` and `git diff --check` passed.

### PEAK + PEAK-OVERLOAD best-of reference

The overloaded half was repeated under the same settings. A best-per-case
collection was then selected across identical input hashes, maximizing placed
count first, then patient coverage and worst-patient completion. It is a
multi-run best-of reference, not one single 25-course batch. Every selected
certificate was independently reopened and audited.

| Workload | Placed | Independent upper | At upper | Accepted quality |
|---|---:|---:|---:|---:|
| 25 fully feasible courses — PEAK | 9,988 / 9,988 | 9,988 | 25/25 | 25/25 |
| 25 overprescribed courses — PEAK-OVERLOAD best-of | 9,985 / 10,078 | 9,988 | 24/25 | 0/25 (not applicable to partial schedules) |
| Combined workload-specific selection | 19,973 / 20,066 | 19,976 | 49/50 | 25 full-course checks |

The overload best-of has no patient with zero appointments. The three PEAK
zero-coverage cases were repaired: error-17 patient 14 went from 0/1 to 1/1;
error-19 patient 12 from 0/3 to 1/3; error-20 patient 17 from 0/5 to 3/5.
This is a coverage improvement, not a claim that every overloaded treatment
series is complete or comfortable.

The combined 3-appointment gap to the independent upper bound is confined to
error-24 (802/805). Other repeated runs of that case ranged from 796 to 802;
the remaining gap is unresolved search headroom, not a proof that 805 is
unattainable. Across the selected rows, maximum wall time is 18.734 s and peak
memory is 413.87 MiB; there were no OOM, OOM-kill or `memory.max` events.

Selected overloaded artifacts:
`optimizer/hard15_results/peak_overload_maxpartial_best_20261204_01/`.
The `selection.json` records the source run for each chosen case. The original
PEAK full-course artifacts remain in
`optimizer/hard15_results/peak_bounded50_stress_20261204_01/`.

For the 39-course fully feasible reference, the existing four-run collection
remains the baseline: 39/39 full courses, 39/39 accepted quality checks,
17,080/17,080 placements, 96,590 generated waiting minutes, 18.295 s maximum
wall time and 418.50 MiB peak memory. It is a saved four-run collection, not a
single 39-course batch.

PEAK is a synthetic experiment profile only. It does not change production
defaults or authorize use of real clinical data.
