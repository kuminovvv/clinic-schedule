# Input-driven Window Repair (experimental)

## Purpose

Improve a clinically validated incomplete schedule without encoding a
specific Bounded50 case, patient number, procedure ID, room name or date in
the search logic.

The general repair entry point is **`optimizer/cpsat_preview_repair.py`**.
It reads the current input plans, procedure metadata, occupied intervals,
absences and the solver's current `searchHint` incumbent. It does not open
any saved reference certificate or test metadata.

The separate research-only `cpsat_focused_segment_repair.py` has also been
generalized: its former one-course demand, quota table and fixed success
threshold are now derived from the input. Its existing restrictions on
external occupied intervals and the requirement for an independently
validated incumbent still apply.

## Dynamic selection

1. Count completed sessions per patient and procedure, then compare with the
   input prescription.
2. Group residual deficits by normalized room name. Prefer rooms with
   shortages for several patients, breaking ties using demand and load.
3. Treat an independently proven, already saturated room cap as a search
   ranking exclusion only. Never enforce caps in the repair CP-SAT model.
4. Release a bounded group of affected patients across their input-defined
   stay, preserving all other patients' scheduled sessions as frozen occupancy.
   If this does not help, try input-derived date windows.
5. Accept only strictly larger candidates that leave **every already served
   patient with at least as many sessions** as before. The Go caller also
   independently checks all clinical, room, frequency and fairness rules.

The search limits (up to six patients in one repair group, up to eight attempts)
are complexity controls, **not patient IDs or case-dependent constants**.

## How to enable

Window Repair is **off by default**. Only an explicit offline `shortTrial`
experiment may activate it. The benchmark runner exposes `-WindowRepair 1`:

```powershell
./optimizer/benchmark_hard15.ps1 -Profile peak-overload -Bounded50 -Indices 49 -WindowRepair 1 -RunName new_isolated_window_trial
```

The existing global 20-second time budget, 4-CPU container limit, 512-MiB
memory limit and independent Go validation remain in effect. Production
preview does **not** enable this path.

The safe opt-in currently requires a valid workweek, no fixed same-course
sessions and a supported non-optional prescription. This is a limitation of
the existing compact repair model, not a baked-in test case. Fixed/protected
clinical sessions must remain on the already validated path until a
generalized model can handle them safely.

### Adaptive search-time allocation

The original experimental endgame often left less than two seconds for
Window Repair. A 5-second reserve can restore the missing sessions but harms
some globally difficult cases. The new opt-in Go policy reserves up to five
seconds **only if the existing validated incumbent is within two sessions or
three percent of the diagnostic upper bound**; if the gap is larger, the
global exact solve receives its previous budget. This criterion depends on
the current input and incumbent, not the case name or any stored certificate.
If the model later gets sufficiently close to the bound, input-driven repair
may still run without any up-front reservation. All phases share the same
20-second request deadline; ordinary production behavior is unchanged.

## Current experimental evidence

- Replaying the independently audited 802-session `bounded50-error-24`
  incumbent, without preselected patients, produced **805/805** in an isolated
  container; independent `TestBounded50CandidateAudit` returned PASS with a
  60.0% worst-patient completion ratio. The certificate's SHA-256 matched
  the prior 805/805 reference byte-for-byte.
- The dynamic selector derived the relevant patient group from input room
  shortages; the historical manual wrapper is retained solely for
  reproducibility of its original experiment.
- Repeating that offline repair after the final environment-isolation change
  still returned 805/805; the independent audit again passed. Its certificate
  SHA-256 matches the frozen 805 reference. The final measured CP-SAT
  invocation used 2.02 seconds and 104,812,544 peak cgroup bytes.
- An independent `bounded50-error-05` short-trial run with the feature
  enabled **improved its fresh incumbent from 661 to 662** and reached the
  662/662 upper bound within 20 seconds and 512 MiB. This is a second input
  where the dynamic repair phase actively improved a candidate.
- Fresh `bounded50-error-24` single-run experiments returned 802/805 and
  801/805. In the second, the dynamic repair improved its live incumbent
  from 800 to 801. The 805 reference is **not** yet reproduced reliably
  from scratch by one time-limited run.
- Fresh end-to-end runs can return a different first incumbent. Their results
  must be compared case by case with the independently audited reference.
  Successful standalone repair **does not prove** that a single 20-second
  run will reliably reach all 50 upper bounds.
- The experiment's full-course comfort guarantee has not been established
  for partial/overloaded schedules.

See the `error24_dynamic_repair_trial_20261205_02` result directory and
the separately named `error24_dynamic_window_pilot_20261205_*` trials.

## Fresh all-50 benchmark, 2026-12-05

Two **create-only** runs used the same 20-second, 4-CPU, 512-MiB and no-network
limits for every case, without feeding any reference certificate to the
optimizer. Workload profiles are deliberately distinct: PEAK for the 25
full-demand cases and PEAK-OVERLOAD for 25 overloaded cases. All 50 saved
certificates were independently reopened and audited via
`TestBounded50SavedResults` (two explicit 25-case subsets).

| Metric | Fresh experimental selection | Frozen canonical reference |
|---|---:|---:|
| Cases at their independent upper bound | **47/50** | 50/50 |
| Full-demand placements | 9,988/9,988 | 9,988/9,988 |
| Overloaded placements | 9,970/9,988 | 9,988/9,988 |
| Total placements relative to upper bound | **19,958/19,976** | 19,976/19,976 |
| Avoidable missing | **18** | 0 |
| Cases matching reference cardinality **and worst-patient fairness** | **46/50** | 50/50 |
| Maximum per-case wall time | 19.27 s | Different saved-run selection |
| Maximum cgroup peak memory | 397.06 MiB | Different saved-run selection |
| OOM/OOM-kill | 0/0 | No OOM in reference audit |

The 18 avoidable misses occur in `bounded50-error-04` (14), `error-08` (1),
and `error-11` (3). `error-24` reached **805/805** in this fresh matrix,
after also reaching 805/805 in a separate 18.14-second pilot; other repeats
of the same test reached only 801–802. A previously tested fixed 5-second
reserve achieved only 21/25 overloaded upper bounds, compared with 22/25
using the input-based near-bound policy. Search-result variability remains.

All 25 full-demand cases achieved **100%** patient completion. There were no
patients with zero appointments in the overloaded selection. Nevertheless,
`bounded50-error-20` showed a **fairness regression even at its 582/582 upper
bound**: worst-patient completion dropped from the reference's 33.3% to 25%.
Thus 47/50 upper bounds **does not imply** 47/50 acceptable reference matches.

Run directories:

- `optimizer/hard15_results/bounded50_full_dynamic_neargap_20261205_01/`
- `optimizer/hard15_results/bounded50_overload_dynamic_neargap_20261205_01/`
- Post-run comparison: `optimizer/hard15_results/bounded50_overload_dynamic_neargap_20261205_01/reference_comparison.json`

The comparison program `optimizer/compare_bounded50_runs.py` is deliberately
offline and read-only; it checks input fingerprints, independent upper bounds,
minimum patient completion, coverage, memory and time against the frozen
reference. Its own report **does not replace** the independent Go certificate
audit. Use it only *after* new runs have finished.

**Decision:** keep this search strategy experimental. Do **not** replace
the canonical 50/50 reference, enable the mode in production, or claim a
reproducible 50/50 single-run optimizer. Remaining work is robust global
CP-SAT search on the difficult overloaded inputs, stronger fairness at fixed
cardinality, repeatability and protected-session handling.

## Search variability and safety checks (additional experiments)

All results below were generated from the current deterministic inputs with
the same 20-second / 4-CPU / 512-MiB container limits. Only the experimental
CP-SAT seed or search portfolio changed; no certificate was used as an input
hint to any *fresh* benchmark run.

| Experiment | Overloaded cases at upper bound | Cardinality gap | Strict full-matrix reference matches including fairness |
|---|---:|---:|---:|
| Original adaptive near-bound, seed 1 | 22/25 | 18 | 46/50 |
| Adaptive near-bound, seed 2 | **23/25** | **3** | 46/50 |
| Frozen per-case reference | 25/25 | 0 | 50/50 |

The seed-2 experiment is at
`hard15_results/bounded50_overload_dynamic_neargap_seed2_20261205_01/`.
Its independent 25-certificate Go audit passed. Alongside the previously
audited 25 full-demand runs, it reached **48/50** independent case bounds,
19,973/19,976 maximum assignable appointments. The remaining gaps were two
appointments in `error-11` and one in `error-24`. The offline comparator
identified worse worst-patient completion for `error-17` and `error-20`.
It therefore **cannot** be promoted as the new universal reference despite
the improved cardinality. There were no OOMs or budget violations.

The smaller three-case seed-2 run did reach all three previously difficult
bounds (including `error-11`), proving that the full-series miss is search
variability, not a new clinical impossibility. An alternate `release-quick`
portfolio performed worse across a four-case control sample and was rejected.

The input-derived repair was also replayed on a *freshly saved* seed-2
incumbent of 804 appointments for `error-24`: the compact model retained
804 within four seconds. Changing the ranker to prioritize the smallest
residual room shortage did **not** improve that replay or the fresh short
trial. That unproven change was reverted; the original multi-patient-first
heuristic remains in the experimental source. Replaying the older 802-session
incumbent still reached 805/805 in 1.77 seconds with no OOM.

`error-11` includes protected same-course appointments. The standalone
compact Window Repair correctly rejects such input rather than risking a
modification of protected sessions; the main Go preview also excludes it from
this repair path. Extending this capability requires a separately audited
fixed-session-aware model, not removing the guard.

For fairness at fixed total count, improving one patient's completed fraction
necessarily reduces another patient's count. Because the current acceptance
rule forbids taking away appointments from other patients merely to improve
percentages, a post-hoc transfer is **not** enabled. Future fairness work
should examine how to choose balanced assignments during the initial search,
preserving the primary cardinality objective and auditing the resulting
distribution, rather than silently redistributing completed schedules.

## Guarded protected-session and resource-neighbor trial

The experimental window repair now accepts **explicitly attributed, unlinked
same-course protected sessions** in the immutable `occupied` list. Such rows
must have their actual course source date, known procedure, matching room and
duration. Unknown, ambiguous or prerequisite-linked protected sessions are
rejected instead of silently moved. Only generated appointments enter the
solver's output; protected sessions are neither released nor deducted twice
from the residual prescription. The independent Go course/metadata audit is
still mandatory.

The Go coordinator offers this branch only in the explicitly enabled
20-second short trial with the already guarded fixed-segment eligibility;
ordinary preview and production remain unchanged. Python has tests covering
immutable protected sessions, invalid source metadata, protected prerequisite
links and the residual rolling-frequency rules.

**Successful isolated certificate:** the saved `error-11` incumbent had 545
generated appointments and one protected slot, 546 total. A four-second
input-derived local repair found 547 generated appointments in **1.67 seconds**.
Together with the unchanged protected slot, the independent
`TestBounded50CandidateAudit` verified **548/548**, worst-patient completion
**75%**. Peak cgroup memory was **85,577,728 bytes** and OOM events were zero.
The new candidate and separate certificate are in
`hard15_results/window_repair_protected11_20261205_01/`.
This is a feasible witness for the already proven bound, **not** a claim that
every fresh full search returns 548.

An additional opt-in `-WindowRepairNeighbors 1` (requiring
`-WindowRepair 1` and short-trial mode) explores competing owners of the
same room and short 3-/7-day patient windows, all derived from the current
input, workweek and appointment deficits. Protected sessions are excluded
from the movable group. Candidates are retained only if total cardinality
increases, every incumbent patient keeps at least as many assignments, and
the Go validator approves the entire course. The mode is **off by default**.

The measured results do **not** justify promoting this extra neighborhood:

| Experiment | error-11 (total incl. protected) | error-24 | Outcome |
|---|---:|---:|---|
| Protected-aware offline repair from saved incumbent | **548/548** | — | Independently audited |
| Protected-aware fresh full 20s, seed 2 | 542/548 | — | Acceptable, but weak initial incumbent |
| Resource-neighbor fresh 20s, seed 2 | 541/548 | 802/805 | Both independently audited; no improvement |
| Resource-neighbor offline from 804 generated error-24 | — | 804/805 | No improvement after 4s |

Fresh paired-run results are at
`hard15_results/bounded50_protected_neighbor_control2_20261205_01/`.
Independent `TestBounded50SavedResults` passed for both; there were no
OOMs or budget violations. The experiment illustrates the remaining
limitation: finding a strong **initial** CP-SAT incumbent consistently is as
important as having a capable local repair. Neither the canonical 50/50
reference nor production was modified.

## Initial CP-SAT target-mode control (2026-12-06)

The `peak-overload` benchmark preset previously overwrote both explicitly
supplied `-SegmentPartialTarget` and `-SegmentPartialCountTarget` flags with
zero. It now preserves explicit opt-in values (both still default to zero).
The Python model, protected-session checks, production preview defaults, and
the frozen universal reference were not changed for this control.

With the same seed 2, release portfolio, input-derived bounds, 20-second
budget, 4-CPU and 512-MiB container limits, and `-WindowRepair 1`:

| Experiment | error-11 including 1 protected | error-24 | Interpretation |
|---|---:|---:|---|
| Earlier plain partial-max, seed 2 | 546/548 | 804/805 | Historical comparison, not a paired repeat |
| `-SegmentPartialCountTarget 1` | **548/548** | **798/805** | Inconsistent: 11 improves, 24 regresses by 6 |
| `-SegmentPartialTarget 1` | **521/548** | Not run | Strong regression on 11; host RAM preflight blocked 24 |

For Count-Target the first `partial-exact` phase produced 547 sessions on
`error-11` including its protected appointment and the Go follow-up reached
548 in 16.35 seconds (223.8 MiB peak). `error-24` left the targeted stage
without a full-day-valid upper-bound candidate, recovered 798/805 and
finished in 17.03 seconds (338.8 MiB peak). PartialTarget's initial exact
candidate was rejected on `error-11`; the Go fallback produced 521/548 in
18.95 seconds (271.8 MiB peak). The target-mode search can spend a large
fraction of its remaining deadline before giving the weighted maximizer a
chance; forcing the relaxation bound is not a universal improvement.

The read-only independent Go `TestBounded50SavedResults` passed for both
Count-Target certificates and the PartialTarget `error-11` certificate.
This verifies clinical validity, **not** achievement of a reference bound.
The PartialTarget run was interrupted before `error-24` by the existing host
free-RAM safeguard (below 3,500,000 KiB); do not interpret the missing case
as a failed solve or disable the safeguard. Both modes remain experimental
and off by default; neither is ready for a 25/50-case promotion.

### Short Count-Target probe implementation (2026-12-06)

An additional **off-by-default** `-SegmentCountProbe 1` flag (requiring
`-SegmentPartialCountTarget 1` in `peak-overload`) now limits the target-count
stage to **20% of the solver's remaining search window at model build time**.
The deadline is global across all master/day rounds. At expiry, assumptions
are cleared and the normal appointment-count-first weighted objective is
restored. All existing clinical constraints, accumulated daily conflict cuts,
validated partial checkpoints and protected-session rules remain in force.
Both the ordinary target mode and the production path are unchanged. The
Python phase identifiers distinguish `segment-count-probe-count`,
`segment-count-probe-optimize` and recovery variants from the previous
unbounded target experiment. The benchmark forwards the opt-in through the
Go coordinator only on short-trial partial-exact search.

The new unit test observes the first CP-SAT master time limit, checks that an
attainable upper bound is accepted, and checks fallback for an unattainable
relaxation bound. The Go suite and `go vet` passed; 123 Python CP-SAT tests
passed in a network-disabled container with the original CPU/memory limits.

The first attempted run, `bounded50_short_countprobe_control2_20261206_01`,
was stopped by the host free-RAM guard *before starting any case*; no results
should be imputed to that run. With sufficient free RAM, two separate fresh
seed-2 runs (20 seconds, 4 CPUs, 512 MiB, with Window Repair) were audited:

| Short probe, before fallback release fix | error-11, including protected | error-24 |
|---|---:|---:|
| `bounded50_short_countprobe_pilot2_20261206_02` | 542/548 | 805/805 |
| `bounded50_short_countprobe_repeat2_20261206_01` | 545/548 | 799/805 |

Both runs passed independent read-only Go certificate audits. Identical seed
and flags plainly did **not** establish stable cardinality. Phase-level memory
samples exposed a specific problem: if the count-probe timed out without a
successful master round (`rounds=0`), the normal-optimizer fallback skipped
the existing `release_round` native solver teardown. The next optimizing
master then inherited the previous solver's memory footprint. The first
`error-11` run peaked at 452.4 MiB, near the 512-MiB cgroup limit.

### Native solver release on probe fallback (2026-12-06)

In the existing opt-in release-round branch, the count-probe-to-optimize
transition now also rebuilds the `CpSolver` and trims the allocator even when
`rounds=0`. It does **not** reset the model, alter clinical constraints,
discard any valid daily conflicts, load a reference certificate, or change
production/default behavior. A regression test simulates an `UNKNOWN` result
before any valid master assignment, verifies that a **different solver
instance** performs the ordinary fallback, and ensures the maximum count is
still recovered. The old count-target and unmodified maximum-partial tests
continue to run.

New fresh runs with exactly the same seed 2 and resource limits:

| Run | error-11 | error-17 | error-20 | error-24 |
|---|---:|---:|---:|---:|
| `bounded50_short_countprobe_release2_20261206_01` | **548/548** | — | — | 804/805 |
| `bounded50_short_countprobe_release_controls4_20261206_01` | **548/548** | **280/280** | 581/582 | **805/805** |
| Reference worst-patient completion | 75% | 50% | 33.3% | 60% |
| Control-run worst-patient completion | 75% | **33.3%** | 33.3% | 60% |

All six new post-fix certificates (two from the first run and four from the
controls) passed `TestBounded50SavedResults`. All four control cases had full
patient coverage, wall times below 20 seconds, no OOM kills and peak memory
at most 395.9 MiB. For the post-fix `error-11` example, cgroup memory after
the initial master fell from 128 to 93.7 MiB at `after-release`; the peak
was 313.6 MiB versus 452.4 MiB in the earlier first pilot. Different runs
cannot establish a causal size of the gain, but the release transition is
directly visible in the recorded memory samples.

**Not ready for promotion.** `error-24` still varied between 804 and 805;
`error-17` met the count upper bound while falling from 50% reference fairness
to 33.3%; `error-20` improved worst-patient completion relative to the prior
seed-2 baseline but missed one appointment. Neither a lucky 805 nor two
successive 548 results proves repeatability across inputs. Next work should
evaluate cardinality-first, *global* fairness tie-breaking without stealing
already committed appointments or reducing the primary objective, then use
fresh repeated controls before any 25-/50-case matrix. Preserve the same
host-RAM safeguard and immutable WR-805 reference.

## Remaining acceptance gates

### Mathematical count-first, post-optimum fairness experiment (2026-12-06)

The original standalone `cpsat_fairness.py` is scoped to its restricted
`cpsat_grid_exact.validated_input` contract, not every Bounded50 input. For
example it rejects noncanonical room strings, and some otherwise valid
courses include `low` severity. Broadening that solver without proving the
missing clinical semantics is **not** a safe universal fairness fix.

Instead, the optional `-SegmentFairTiebreak 1` mode requires
`-SegmentPartialCountTarget 1 -SegmentCountProbe 1`. It leaves the usual
cardinality-first/count-target master objective and hard constraints intact.
**Only after exact daily validation of a schedule reaching the input-derived
`partial_upper`**, and with at least 2.5 seconds left in the search window,
the Python master adds `total_selected == partial_upper`, clears target
assumptions, and runs a secondary master for up to two seconds. Its objective
maximizes patient coverage, then the minimum of the exact patient completion
fractions, using the integer scale `D^2 + 1` for maximum demand D. Fixed
mandatory sessions are included in both numerator and denominator. The
incumbent is preserved and a candidate replaces it only if the complete
daily model validates it and its fairness is strictly better at the same
appointment count. Timeout or no improvement returns the earlier verified
candidate. No reference certificate, patient identifier, case number or
historic witness is used by the search. The option is OFF by default and
does not enable the CP-SAT production path.

An initially tried fairness-augmented **primary** master increased solve
complexity despite lexicographically correct coefficients: `error-11` fell
to 542/548 in a fresh trial. That scheme was replaced, not promoted, by
the post-optimum second stage. A read-only repeat of `error-11` with the
fairness flag OFF also got 542/548, confirming the pre-existing cardinality
instability was not created solely by the post-optimum secondary stage.

Fresh post-optimum trials under the unchanged 20s/4CPU/512MiB guard:

| Source run | Cases at independently proven count upper | Fairness details |
|---|---:|---|
| `bounded50_fair_secondstage_controls4_20261206_01` | 3/4 | `error-17` 280/280, 50%; `error-20` 582/582, 50%; `error-24` 805/805, 60%; `error-11` **541/548**, 75% |
| `bounded50_fair_secondstage_holdout8_20261206_01` | 7/8 | `error-04` **396/397**, 20%; errors 08/12/15/16/21/22/25 all at upper, no reference fairness regression |

An earlier pilot `bounded50_fairtiebreak_pilot2_20261206_01` (before the
post-optimum refinement) hit 280/280 and 582/582 at 50% worst-patient
completion, but its primary-objective complexity could regress other
cases. These results are **not** evidence that the post-optimum design
solves cardinality stability. The saved reference still has 50/50 proven
certificates, whereas fresh short-run optimization remains variable. All
12 post-optimum certificates passed the independent Go
`TestBounded50SavedResults` clinical audit. The new unit tests cover the
lexicographic integer weights, protected appointments, the second-stage
gate after an attained upper bound, and the absence of any fairness
restriction when that upper bound was not attained. There is no automatic
claim of global fairness optimality from a time-limited CP-SAT result.

The fairness-stage transition also explicitly switches the target-stage
state to `fairness`, preventing a later expiration of the *old* count-probe
deadline from overwriting the fixed-count fairness objective. The
`bounded50_fair_secondstage_guardfix2_20261206_01` read-only repeat passed
the clinical audit for both `error-17` (280/280, worst 50%) and `error-20`
(582/582, **worst 20%**). This is an important counterexample to claiming
end-to-end fairness stability: on `error-20`, the initial exact CP-SAT phase
had only 581 sessions, then the Go `room-target` follow-up obtained 582.
Because the CP-SAT fairness gate requires the upper bound *within that
phase*, it never ran, and the final incumbent was worse in fairness than
the earlier post-optimum run (50%) despite equal cardinality. The Go audit
verifies clinical validity, **not** the desired fair reference ratio.

Thus the end-to-end requirement is still open: fairness must be improved
at the final attained count even when that count is discovered in a later
phase, without sacrificing the cardinality search or extending the 20s
wall budget. Do not promote this mode on the basis of the favorable
`error-17`/`error-20` pilots alone.

### Bounded final-slot fairness after late Go count gains (2026-12-06)

The `-SegmentFairTiebreak 1` opt-in now also enables a **local Go terminal
fairness step** (`fairness-final-slots`) after the final count-improvement
round, including when `room-target` first attains the upper bound. It does
not start another Python solver. It only transfers an already scheduled
mandatory appointment to a different eligible patient, keeping the count,
procedure, start/end timestamps and room identical. Every proposed transfer
is independently checked by `validateGeneratedCourse`, including the
existing room/occupied calendar, stays, absences, spacing, weekly caps,
high-severity ordering and linked prerequisites. It ranks complete patient
coverage first, then sorted **exact** completion fractions; an accepted
transfer must strictly improve that ordered score. The fixed patient slots
remain immutable and are counted in the denominators and numerators.
Patient-level unscheduled summaries are rebuilt after an improvement.
The appointment display title is also regenerated from the new patient
number and unchanged catalog procedure name, preventing stale patient
identity text in the returned schedule.

The local step runs only after `best.ScheduledCount == upper`, with at most
900 ms of optional residual time, at least 700 ms of Go deadline reserve,
and hard caps on patients, appointments, validations and accepted transfers.
It is an **incumbent-improvement neighborhood**, not proof of global
fairness optimality. The restrictive standalone CP30 `cpsat_fairness.py`
call is bypassed only in this new explicit opt-in mode; all default paths
are unchanged. No reference solution is ever used to create a transfer.

Independent read-only post-processing audits using *saved fresh* incumbent
certificates, never the reference as a search hint:

| Input certificate (fresh run) | Before | After | Count | Local processing |
|---|---:|---:|---:|---:|
| `bounded50_fair_secondstage_guardfix2_20261206_01`, error-20 | 20% | **50%** | 582/582 | 0.046 s |
| `bounded50_fair_secondstage_controls4_20261206_01`, error-24 | 60% | 60% | 805/805 | 0.030 s |
| `bounded50_fair_secondstage_controls4_20261206_01`, error-11 | 75% | 75% | 541/548 including protected | 0.040 s |
| `bounded50_fair_secondstage_holdout8_20261206_01`, error-04 | 20% | 20% | 396/397 | 0.016 s |

The independent `bounded50AuditResult` validates both sides of each of these
tests, including full plans and protected bookings. There are also isolated
Go tests for exact-fraction ordering, unchanged inventory/count, correct
unscheduled patient lists, protected/absence handling, and inability to
transfer a linked treatment without mandatory high-severity preparation.
One fresh two-case benchmark with the final step completed `error-17`
(280/280, worst 50%; `fairness-final-slots` RETAINED), but the 3,500,000-KiB
host RAM guard stopped the run *before* `error-20`. A subsequent direct
single-case benchmark was also skipped by the guard. Thus the 20% -> 50%
saved-incumbent demonstration is **not** yet an end-to-end repeatability
result; fresh post-change `error-20` and full-matrix evidence are still
needed. Never disable the host-RAM safeguard to obtain them.

A further fresh run `bounded50_fullprep_cardinality4_20261206_01` started
with sufficient host RAM and solved `bounded50-error-04` to the input-derived
**397/397** upper (worst patient 20%, wall 17.87 s, cgroup peak 301.3 MiB).
The exact segment stage produced 395 and the subsequent **input-driven
`hinted` repair improved it to 397**; the final slot-fairness pass retained
the complete result. The independent read-only Go Bounded50 audit passed.
The host guard then stopped the script before the next requested `error-11`
case, so the same run gives **no measurements** for `error-11`, `error-20`
or `error-24`. The improved `error-04` outcome is a single fresh sample,
not an established repeatable 50/50 profile and not a basis for changing
the release settings or primary search objective.
An additional deterministic Python regression now injects a daily `UNKNOWN`
after a successful target master assignment and advances the virtual clock
beyond the *global* Count-Probe deadline. It verifies that the assumption is
cleared, normal cardinality optimization resumes, and the maximum legal
count is still recovered. This test requires the existing partial-retention
mode and does not change solver runtime behavior.

### Bounded balanced-count repair pilot (2026-12-06)

Review of the fresh `error-11`/`error-24` phase traces showed that the
time-limited segment search can return fewer appointments than the input
bound, while 1-3 seconds of `hinted` may or may not add the residual count.
Trying the *existing* `-WindowRepairNeighbors 1` option without any code
change gave **541/548** (`error-11`) and **801/805** (`error-24`) in
`bounded50_neighbors_compare2_20261206_01`; both independent Go audits
passed. Merely releasing a wider patient/room neighborhood was insufficient.

One overly strict filter in `cpsat_preview_repair.py` was then isolated:
it rejected a candidate increasing the **total** number of appointments if
*any* previously treated patient lost a session. This conflicts with the
intended cardinality-first search even when patient coverage and the exact
minimum full-course completion ratio are preserved. The strict rule remains
unchanged for the regular Window Repair path. **Only** with the already
explicit `-WindowRepairNeighbors 1` opt-in may a higher-count candidate with
a transfer pass if coverage does not decrease and the exact minimum patient
completion fraction does not decrease. Immutable protected appointments
are included in both numerator and denominator; any candidate still has
to pass the complete independent Go clinical audit. Tests cover permitted
count-improving transfers, rejected worse-minimum transfers, fixed sessions,
and unchanged strict default behavior.

| Fresh run with balanced neighbor acceptance | error-11 | error-24 |
|---|---:|---:|
| `bounded50_neighbors_balanced_count2_20261206_01` | **548/548** (75%, 16.27s) | 802/805 (60%, 16.35s) |
| `bounded50_neighbors_balanced_repeat24_20261206_01` | not run | 800/805 (60%, 18.69s) |

All three fresh certificates passed `TestBounded50SavedResults` under
20s/4CPU/512MiB limits. The 548/548 result on `error-11` came **before**
the hinted stage: CP-SAT returned 547 generated appointments plus one
protected; the hinted stage RETAINED. Hence the new guard cannot be credited
with that improvement. On `error-24`, the new guard did not demonstrate a
reproducible gain. The option remains research-only and **off by default**;
do not promote it or claim a new full-suite success rate. The remaining
problem is unstable *initial* cardinality search, not an unvalidated
clinical restriction or a proven local-neighborhood deficit.

### Primary CP-SAT master/day diagnosis with safe aggregate traces (2026-12-06)

The benchmark now supports a separate, **trace-only**, short-trial opt-in
`-SegmentTrace 1`, requiring `-SegmentCountProbe 1`. Go accepts only a bounded
set of typed numeric events from the private Python subprocess: model size,
master status and time budget, selected count, independently validated rows,
failed day count and conflict cuts. The decoder rejects unknown fields,
including patient identifiers, and **never forwards raw stderr**. The
Python/Go clinical model and default search do not change when the trace is
enabled. The intended controlled invocation uses `-Profile peak-overload
-Bounded50 -WindowRepair 1 -SegmentPartialCountTarget 1 -SegmentCountProbe 1
-SegmentTrace 1 -SegmentFairTiebreak 1 -SegmentSeed 2` with the existing
20s/4CPU/512MiB limits and host RAM guard.

The fresh `bounded50_primary_safe_trace2_20261206_01` run demonstrated a
specific gap between the relaxed **master** and exact **per-day** feasibility:

| Case | Master selection at proved generated upper | Exact day-verified rows | Failed days | Subsequent master | Final audited |
|---|---:|---:|---:|---|---:|
| error-11 | 547/547 generated (plus 1 immutable protected) | 469 | 4 | FEASIBLE count 423 | 546/548, worst 75% |
| error-24 | 805/805 | 716 | 4 | UNKNOWN at deadline | 804/805, worst 60% |

Both full candidates passed independent Go `TestBounded50SavedResults`.
The master can optimize an input-derived **upper** and still select day/segment
combinations the exact clinical timing submodels cannot realize. The
infeasible-day cores correctly create cuts; those cuts need further master
search time. This is **not** evidence that the upper is unattainable (the
frozen 50/50 certificates already prove otherwise). A separate fresh
`bounded50_primary_trace24_20261206_01` trial reached 805/805 by improving
the 802-row CP-SAT incumbent to 805 via the existing hinted repair, also
independently audited. That variation is why a single sample cannot
establish stability or causation.

Two tightly scoped opt-in hypotheses were tested and **rolled back**:

* A day-validation reserve up to 2.5 seconds yielded error-11 **542/548**
  and error-24 **803/805** (`bounded50_dayreserve_pilot2_20261206_01`).
  Reallocating time alone did not solve the deficit; neither the flag nor
  search-time modification remains active in the code.
* Stopping the optimizing master as soon as it selected its proven count
  upper was valid on synthetic regression tests but **never triggered** in
  the fresh difficult `bounded50_earlyupper_pilot2_20261206_01` runs:
  the first optimizing master was FEASIBLE with only 542/547 generated on
  error-11 and 800/805 on error-24; the final audited totals were **543/548**
  and **800/805**. The optional callback and flag were removed rather than
  promoted on an unsupported claim of improvement.

**Established diagnosis:** there are at least two bottlenecks, sometimes
even with identical seed and CPU/memory limits: (1) the initial optimizing
master does not find the bound before its wall budget; (2) a master that
does reach that bound may need several expensive rounds of exact-day
validation and conflict cuts. Neither reducing master time nor ending it
at a rarely reached bound is a universal fix. Any next mathematical change
should strengthen safe necessary day/segment feasibility or the selected
search portfolio **without** changing clinical constraints, embedding
benchmark-specific patients, using reference certificates as solver hints,
or claiming a new 50/50 rate before repeated independent audits.

### Rejected early room-pair incompatibility pilot (2026-12-06)

For two options sharing a room, with nonempty allowed starts A, B and
lengths a, b, pairwise feasibility on that room alone is equivalent to
min(A)+a <= max(B) or min(B)+b <= max(A). Otherwise an at_most_one
clause is necessary. The rejected experiment checked 63,504 start/duration
combinations and an integration case, skipped groups larger than 180,
and capped additional clauses at 3000.

The initial attempt was blocked by the host RAM guard; the subsequent
fresh pilot bounded50_roompairs_pilot2_20261206_01 completed within
20s/4CPU/512MiB. Error-11 attained 544/548 (fairness 75%, 17.51s,
319.7 MiB); error-24 attained 800/805 (fairness 60%, 17.13s, 375.0 MiB).
Both added 3000 clauses and both certificates passed independent Go
clinical audit. Neither reached the upper bound. No improvement over
the historical fresh baseline was demonstrated despite mathematical
correctness. The experimental code, flag, trace event and dedicated
tests were removed; results are retained. Production defaults are unchanged.

### Rejected count-probe satisfaction-only trial (2026-12-06)

The opt-in Count-Probe normally fixes the input-derived cardinality upper
and maximizes coverage. A bounded trial temporarily removed that objective
to make the probe a pure satisfaction search, keeping fallback optimization
and clinical constraints unchanged. Four targeted regression tests passed.
Fresh bounded50_countprobe_sat_pilot2_20261206_01 reached 547/548 on error-11
(75% worst-patient fairness) and 804/805 on error-24 (60%). Both certificates
passed independent Go clinical audit, but both initial count probes still
returned UNKNOWN and neither case reached its bound. Compared to the existing
fresh controls, a repeatable gain was not demonstrated, so the code and
test-only changes were reverted. The two pilot certificates remain for audit.


### Rejected activation-off control (2026-12-06)

The peak-overload profile normally activates the exact daily model in the
master after a failed day. A temporary benchmark-harness-only override
tested the already existing activation-off option, with the same seed,
count probe, fairness tie-break, 20s/4CPU/512MiB limits and host RAM guard.
In the fresh `bounded50_noactivate_control2_20261206_01` run, error-11
reached 548/548 (worst-patient fairness 75%, 16.70s, 345.9 MiB) but
error-24 reached 804/805 (fairness 60%, 16.51s, 400.0 MiB).
Both certificates passed independent Go clinical audit. The initial count
probe remained UNKNOWN and the first master selection still required exact
day cuts; on error-24, 13 days failed the first validation. This small
control does not establish a repeatable benefit or a stable 50/50 rate.
The temporary benchmark override was removed; the standard peak-overload
configuration again forces activation on. Neither the solver nor production
defaults were changed. Pilot evidence is retained for comparison.

### Rejected energetic-window master cuts (2026-12-06)

With appointment count prioritized over memory minimization, an isolated
`-SegmentEnergetic 1` Bounded50 trial strengthened the Master with
necessary room/patient occupancy on shorter time windows. For every
selected option and interval `[a,b)`, its minimal overlap over all
allowed starts is at least the minimum of its two extreme-start
overlaps. Therefore `sum(selected * minimal_overlap) <= b-a` is
necessary for any feasible nonoverlapping daily schedule. A bounded
600-constraint budget per resource type selected strongly violated
windows. Exhaustive small-domain tests and a deterministic case
confirmed the inequality did not cut feasible schedules and avoided
one unnecessary exact-day conflict.

Two fresh 20s/4CPU/512MiB pilots with the same seed-2 Count Probe and
fairness tie-break:

| Run | error-11 (upper 548) | error-24 (upper 805) |
|---|---|---|
| `bounded50_energetic_pilot_20261206_01` | 545/548, fairness 75%, 17.03s, peak 330.41 MiB | 804/805, fairness 60%, 16.85s, peak 349.65 MiB |
| `bounded50_energetic_repeat_20261206_01` | **548/548**, fairness 75%, 16.89s, peak 337.27 MiB | 804/805, fairness 60%, 16.88s, peak 354.90 MiB |

All four certificates passed independent Go `TestBounded50SavedResults`
and none had OOM. The same-profile existing controls
`bounded50_release_gate_{a,b}_20261206_01` had error-11 counts
544/548 and 540/548, and error-24 counts 801/805 and 805/805.
The new constraints occasionally hit the proven upper, but do **not**
provide repeatable full attainment on either hard scenario or a
consistent error-24 improvement. The small sample cannot attribute
the error-11 difference to the extra cuts instead of CP-SAT
stochasticity. The opt-in solver/harness/Go bridge and dedicated tests
were **completely reverted**; no solver or production default change
was promoted. Keep both fresh pilot certificates for audit.

The observed cgroup peaks were below 355 MiB, well under the
historical artificial 512 MiB test cap: increasing RAM alone would
not directly resolve these missed upper bounds. The next candidate
should target *reuse of proven exact-day conflict information* in
subsequent Master rounds, with bounded incremental overhead and
explicit protection of the time available to optimize cardinality.

### Rejected proof-only daily activation (2026-12-06)

An isolated `-SegmentProofOnlyActivate 1` trial distinguished
daily CP-SAT `INFEASIBLE` from `UNKNOWN` more explicitly. It kept
the original sound unsat-core Master cut and exact-day activation
for `INFEASIBLE`, but skipped activation when the daily subsolver
returned `UNKNOWN` (no proof). It did not change either hard
clinical constraint or accepted output validation. A deterministic
unit test injected one daily UNKNOWN and confirmed no cut was added,
activation was skipped only in the opt-in mode, and a fully valid
solution was still recovered.

Fresh seed-2 Bounded50 peak-overload experiments, still 20 s / 4 CPU /
512 MiB, with the standard Count Probe, trace and fairness tie-break:

| Run | error-11 (upper 548) | error-24 (upper 805) |
|---|---|---|
| `bounded50_proofonly_pilot_20261206_01` | 543/548, 75% fairness, 18.33 s, 355.48 MiB | 801/805, 60% fairness, 17.19 s, 400.91 MiB |
| `bounded50_proofonly_repeat_20261206_01` | 547/548, 75% fairness, 17.41 s, 299.54 MiB | 804/805, 60% fairness, 17.04 s, 386.38 MiB |

All four fresh certificates passed the independent Go
`TestBounded50SavedResults` clinical audit; no OOM events occurred.
Neither case reached the input-derived bound in these two trials.
The comparable saved baseline `bounded50_release_gate_{a,b}_20261206_01`
reached error-11 544/548 and 540/548, error-24 801/805 and 805/805.
The new mode cannot be credited with a reproducible increase.

Important diagnostic distinction: a day marked *failed* with no
increment to `dateCuts` is not necessarily a daily CP-SAT `UNKNOWN`;
the daily validation loop also records an unverified day when its
shared search deadline expires **before** solving that day. In the
first proof-only pilot error-11's optimizing Master was already
`FEASIBLE` at 14.12 s, with six failed validation days and no cuts;
error-24's Master was `FEASIBLE` at 8.33 s, with 17 failed days
and only one cut. This experiment did not address the dominant
slow initial Master search or insufficient exact-day validation time.

The experimental solver toggle, Go environment bridge, benchmark
option and dedicated test were **all reverted**; no change to
production/default scheduling was promoted. Pilot evidence remains
for audit. The next hypothesis should be tested against the
**initial Master count deficit** and separately against *proven*
daily conflict-core propagation, rather than treating every
nonvalidated day as an unsat core.

### Rejected fixed larger count-probe share within 20 seconds (2026-12-06)

The 20/60/120 budget study (`BOUNDED50_TIME_BUDGET_20261206.md`) found
that error-11 could attain 548/548 under a nominal 60-second budget
*in under 20 seconds of actual wall time*, because the initial
target-count Master probe was allocated approximately 10.9 seconds
instead of ~2.9 seconds. This prompted a strictly opt-in, synthetic
Bounded50 count-probe share experiment, retaining the **20-second
total response limit** and the same 4 CPU/1024 MiB cap for all runs.
The existing baseline allocates 20% of the remaining exact search
window to its initial count probe; research modes allocated 40% or
50%. The necessary daily medical constraints, proof-only core cuts,
validated fallback and fairness comparison remained unchanged.

| Probe fraction | Seed | error-11 / upper 548 | error-24 / upper 805 |
|---|---:|---|---|
| 20% baseline | 2 | 543/548 | **805/805** |
| 20% baseline | 3 | 543/548 | not measured under the same test matrix |
| 40% opt-in | 2 | **548/548**, 16.30 s | 804/805, 16.42 s |
| 40% opt-in | 3 | 542/548, 18.28 s | 802/805, 17.05 s |
| 50% opt-in | 2 | **548/548**, 17.76 s | **798/805**, 17.16 s |
| 50% opt-in | 3 | **548/548**, 16.28 s | not run |

Worst-patient completion remained **75%** for error-11 and **60%**
for error-24. All **seven** fresh opt-in saved certificates passed
independent Go `TestBounded50SavedResults` clinical audit, with
no OOM. The saved run names are:
`bounded50_probe40_seed2_20261206_01`,
`bounded50_probe40_seed3_20261206_01`,
`bounded50_probe50_seed2_20261206_01` (only the error-11 certificate:
the next case was blocked by host RAM guard),
`bounded50_probe50_seed3_error11_20261206_01` and
`bounded50_probe50_seed2_error24_20261206_01`.

The experiments distinguish two bottlenecks: for error-11 under 50%,
the count-probe Master obtained `OPTIMAL` after roughly **6–7 seconds**,
which allowed the validated final result to reach 548 on two seeds.
For error-24, however, even 50% returned `UNKNOWN` after a longer
attempt and starved the subsequent Master/Day search, leaving
798/805. With 40%, the second seed for error-11 also returned
`UNKNOWN` and finished at 542/548. This **rules out any blanket
increase to a fixed 40% or 50%** as a reliable all-case improvement.
The sample is too small to make a statistical promise for even error-11.
No scenario-specific hardcoding or relaxation of clinical rules is
acceptable.

The research flag, Python probe-share helper, Go environment bridge,
PowerShell switch and dedicated unit test were **all reverted**.
The original 20% default is retained, and no production configuration
was changed. A further attempt should address adaptive *early
search progress* and the exact-day verification reserve rather than
globally stealing time from Master optimization. If that cannot be
shown to outperform across a varied fresh cohort, use a separate
deep-search candidate on an immutable snapshot, audited before any
proposed replacement.

**Remaining mathematical blockers:** reproducibly attain the proven cardinality
bound on overload cases including errors 04/11/24, without taking time from
the primary search or weakening hard constraints; prove fresh, repeated
end-to-end fairness after late count gains. A full 50-case production
promotion, live database rollout and comfort claims remain gated on
fresh repeated 50/50 cardinality, no fairness regressions, per-patient
clinical audit, mixed real-data read-only checks and concurrency/resource
measurements. Do not disable the host memory guard or change defaults.

**Priority clarification (2026-12-06):** The deployment server has ample
physical RAM, per operator. Do not sacrifice appointment cardinality or
max-min fairness to reduce memory footprint. The historical 512 MiB
Docker setting is a **test cgroup limit**, not a measured server capacity
limit. Wider-memory experiments may use a separately recorded limit
once explicitly configured; retain peak/OOM monitoring and the existing
host-memory guard. No production container or optimizer defaults changed.

Before enabling this for normal traffic, validate the new mode on multiple
fresh deterministic inputs and workload variations, measure per-patient
coverage, cardinality, waiting time, end-to-end latency, cgroup peak memory
and failures, test protected/occupied scenarios when supported, then carry
out read-only real-data checks. Keep all old case certificates untouched.
