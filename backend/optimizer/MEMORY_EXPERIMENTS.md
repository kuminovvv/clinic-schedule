# CP-SAT memory experiment ledger

Branch: experiment/cpsat-scheduler. Updated 2026-12-04.
Keep this ledger across chat handoffs. Append new results with run IDs; never
overwrite old evidence. Production defaults stay unchanged.

## Decision rules

Priority: mandatory medically valid appointments, fairness, comfort, then
runtime/memory. Four workers, explicit 20-second budget, target 350–400 MiB
peak; 512 MiB test API cgroup. No real clinical DB. No witness hints.
An UNKNOWN/timeout/OOM is not proof of infeasibility.
Measure cgroup peak, sampled Python anonymous memory and file cache separately.
Savings across experiments are NOT additive or guaranteed to combine.
Compare against an equivalent fresh control; run heavy tests sequentially.

## Existing reference improvements (already in reference configuration)

- SegmentMemory=2: compact storage and allocator trim. Original 30-course
  20s matrix and repeat both 13236/13236, peak 399.50 and 401.85 MiB.
  Run IDs hard15_segment_memory_trim_short20_full15,
  independent15_segment_memory_trim_short20_full15,
  hard15_segment_memory_trim_short20_repeat15,
  independent15_segment_memory_trim_short20_repeat15.
- SegmentReuse=2, fixed/linked fixed, near-full repair and fixed-aware day
  quality are reference features; not independent memory savings to count again.
- HTTP admission=1 is test-only. It bounds simultaneous heavy requests,
  not memory of one solve. No production activation.
- HTTP memory series1 had peak 503.23 MiB, largely due to about 101 MiB
  charged file cache; later controls had ~11–12 MiB. Do not attribute
  this difference to an optimizer change or drop the OS cache artificially.

## Recent isolated HTTP experiments

All rows below use six repetitions of the same synthetic course (617 mandatory
appointments including protected ones), 3702/3702 final, audited, no OOM.
Values are measured, not general guarantees. Base controls are not all identical.
Run directories are under optimizer/hard15_results/.

| Option | Control run | Trial run | Control/trial peak MiB | Control/trial mean seconds | Control/trial final gap minutes | Decision |
|---|---|---|---|---|---|---|
| ReleaseRound | candidate_http_memory_release_control1 | candidate_http_memory_release_round1 | 410.891 / 402.527 | 11.363 / 12.279 | 25860 / 25860 | Combination candidate: -8.364 MiB, +8.06% time; independently retest |
| MergeAMO | candidate_http_memory_release_control1 | candidate_http_memory_merge_amo1 | 410.891 / 424.340 | 11.363 / 14.993 | 25860 / 22880 | Not a memory candidate: +13.449 MiB, slower; comfort better only here |
| CompactLinks | candidate_http_memory_release_control1 | candidate_http_memory_compact_links1 | 410.891 / 410.801 | 11.363 / 11.757 | 25860 / 25860 | Neutral; do not count 0.090 MiB as meaningful savings |
| CompactFrequency | candidate_http_memory_release_control1 | candidate_http_memory_compact_frequency1 | 410.891 / 425.969 | 11.363 / 15.658 | 25860 / 22080 | Not a memory candidate; more search/repair, slower |
| Portfolio quick | candidate_http_memory_portfolio_control1 | candidate_http_memory_portfolio_quick1 | 414.461 / 408.449 | 12.274 / 12.325 | 25910 / 25860 | Combination candidate: -6.012 MiB, +0.42% time; small effect |
| Portfolio lp-lite (cut_level=0) | candidate_http_memory_portfolio_control1 | candidate_http_memory_portfolio_lplite1 | 414.461 / 406.391 | 12.274 / 12.495 | 25910 / 25860 | Combination candidate: -8.070 MiB, +1.80% time; 24 master rounds, all 601/601 residual directly, max HTTP 13.347 s |

### Rejected worker reduction

Adaptive four-to-three-worker mode: 3929/3939 across six difficult cases
(independent-09 lost ten mandatory appointments); rejected even though memory
was lower. Earlier blanket three-worker tests also lost appointments.
Do not combine into reference or trade clinical completeness for memory.

## Combined HTTP experiment

Fresh matched series: candidate_http_memory_combined_control1 and
candidate_http_memory_combined_trial1. Six repeats each, 3702/3702 both,
independent clinical audit PASS, zero OOM.

- Portfolio combined explicitly requires ReleaseRound=1; each recreated
  master solver re-applies quick_restart portfolio and configured cut_level=0.
  24 actual four-worker searches, 18 after-release samples confirmed.
- API cgroup peak: 410.926 -> 399.066 MiB (-11.860 MiB, -2.89%).
  Mean sampled Python anon: 381.532 -> 369.326 MiB; file 11.814 -> 11.473 MiB.
- Mean HTTP: 11.783 -> 12.292 s; max 12.430 -> 13.246 s; final gap
  25860 -> 25860 min. All residual 601/601 directly, no repair.
- First combined candidate under 400 MiB on this six-request fixture.
  Do not assume savings sum, hard memory cap or cross-course generalization.
- Next: targeted fresh control/combined pairs on hard-15, independent-09,
  linked-protected-08/09, offline only; compare hashes and audit certificates.

## Combined targeted cross-course validation — rejected for promotion

Fresh offline pairs, four workers, 20 s, 512 MiB, network none. Run directories:
memory_combined_{hard,independent,linked}_{control,combined}1.

| Case | Control / combined placed | Control / combined seconds | Control / combined peak MiB | Control / combined gap minutes |
|---|---|---|---|---|
| hard-15 | 777 / 777 | 17.653 / 18.576 | 399.39 / 373.12 | 5540 / 6850 |
| independent-09 | 626 / 615 | 15.269 / 18.742 | 381.27 / 379.51 | 6600 / 21570 (unequal cardinality; not comparable) |
| linked-protected-08 | 469 / 469 | 12.754 / 13.078 | 275.80 / 267.24 | 1120 / 1120 |
| linked-protected-09 | 571 / 571 | 8.582 / 13.160 | 267.71 / 239.41 | 3460 / 3420 |

Control 2443/2443, 4/4 full; combined 2432/2443, 3/4 full.
All four input hash pairs match; all 16 saved certificates independently
revalidated; no OOM. The initial PowerShell hash comparison incorrectly
treated a JSON array as one row; corrected comparison confirms matching hashes.
Worst residual patient on independent-09: 94.5946%, vs 100% control.
Exact phase placed 615 after two master rounds, hinted phase did not improve;
this is incomplete search, not proven infeasibility. No individual option
has been identified as the cause. The 3 equal-cardinality cases have total
generated gap 10120 -> 11390 min, so comfort is not uniformly preserved.
Combined memory savings are real on these observed runs, but completeness
and comfort regressions outweigh savings. Do not promote combined. Retain
opt-in modes and all results; production defaults unchanged.
Recommended next diagnostic: independent-09 matched control and each of the
three options individually, then only compatible promising pairs if justified.
Do not use scenario ID-specific selection; no clinical restriction changes.

## Independent-09 isolation and pairwise diagnostic

Fresh targeted offline runs, same 20 s budget, four workers and 512 MiB
cgroup, network none. Run directories under optimizer/hard15_results/:
memory_independent09_isolate_<mode>1. Each row is a single fresh solve,
not an average or a reproducibility guarantee.

| Mode | Placed | Wall seconds | Peak MiB | Final gap minutes |
|---|---:|---:|---:|---:|
| control | 626/626 | 16.302 | 418.65 | 8940 |
| release | 626/626 | 15.201 | 366.08 | 6600 |
| quick | 626/626 | 14.673 | 378.84 | 6600 |
| lp-lite | 626/626 | 14.553 | 377.28 | 6600 |
| release-quick | 626/626 | 14.907 | 370.04 | 6600 |
| release-lp | 626/626 | 14.691 | 368.04 | 6600 |
| quick-lp | 626/626 | 14.470 | 371.83 | 6600 |
| combined_repeat | 626/626 | 14.806 | 359.07 | 6600 |

All eight fresh runs: 5008/5008, 8/8 complete, worst patient 100%,
exact phase directly placed 626 each, no OOM. All 16 certificates passed
independent revalidation; identical input SHA256 c0369e3a231d5399ad75ded96c17d7b146774e545d8361038962d81172650de7.
Telemetry confirms three master rounds of four workers in each run, expected
portfolio, configured cut levels, and two releases where requested.

The earlier combined result 615/626 remains valid evidence of a regression;
its fresh repeat 626/626 does not erase it. No single option or pair has
been shown to cause the loss. Search variability and option interaction
remain possible, not proven explanations. The fresh control peak 418.65 MiB
also differs from the earlier 381.27 MiB, so do not interpret peak deltas
as stable causal savings. Release alone is the lowest-memory single option
in this diagnostic; combined repeat has the lowest observed peak overall.
Keep all opt-in, no promotion. Next recommended test: repeated matched
control/release/combined on independent-09 and then diverse hard courses;
assess completeness and worst patient before comfort, runtime and memory.

## Five-reference-course fresh comparison

Selected before execution: hard-10, hard-15, independent-09,
independent-15, linked-protected-06. Three configurations, one fresh
offline solve per case/configuration, 15 runs total. Four workers,
20 s budget, 512 MiB cgroup, network none. Run directories:
memory_five_reference_{hard,independent,linked}_{control,release,combined}1.

| Case | Mandatory | Control / release / combined seconds | Control / release / combined peak MiB | Control / release / combined generated gap min |
|---|---:|---|---|---|
| hard-10 | 777/777 in all | 18.126 / 18.155 / 18.179 | 376.21 / 321.07 / 315.59 | 7510 / 7620 / 7580 |
| hard-15 | 777/777 in all | 17.705 / 18.665 / 18.722 | 382.98 / 369.59 / 364.90 | 20900 / 6860 / 6860 |
| independent-09 | 626/626 in all | 15.597 / 15.004 / 15.083 | 380.77 / 366.61 / 357.55 | 6600 / 6600 / 6600 |
| independent-15 | 673/673 in all | 18.265 / 18.243 / 18.214 | 372.36 / 340.50 / 360.40 | 2330 / 2330 / 2370 |
| linked-protected-06 | 617/617 in all | 11.438 / 12.933 / 11.871 | 403.92 / 393.40 / 385.25 | 3900 / 3900 / 3900 |

Each configuration 3470/3470, 5/5 full; total 10410/10410, 15/15 full,
worst patient 100% in every run, no OOM kills. All five input hash groups
match; all 30 reference/result certificates passed saved-certificate audit.

| Mode | Mean seconds | Max seconds | Mean peak MiB | Max peak MiB | Generated gap min |
|---|---:|---:|---:|---:|---:|
| control | 16.226 | 18.265 | 383.248 | 403.92 | 41240 |
| release | 16.600 | 18.665 | 358.234 | 393.40 | 27310 |
| combined | 16.414 | 18.722 | 356.738 | 385.25 | 27310 |

Both trials reduced observed peak on all five cases, stayed below 400 MiB,
and improved aggregate gap by 33.78%, mostly hard-15. Not a per-patient
or per-course comfort guarantee: hard-10 gap rose by 110/70 min (release/
combined); combined independent-15 rose by 40 min. Near-full recovery
remained necessary on hard-10, hard-15 and independent-15 in all modes.
Release and combined each had 23 before-master samples and 18 matching
after-release events. Recorded portfolios match requested settings and
four workers. One fewer actual search log than before-master samples on
release independent-15 and combined hard-10; reason not established.
Initial simplistic release-count vs search-log-count assertion failed;
corrected check against actual before-master round IDs passed. Do not
claim every master invocation emitted an actual portfolio log.

Combined has slightly better mean and worst observed memory than release
on this sample, but release wins memory on independent-15. Previous
combined 615/626 failure remains evidence; these fresh successes do not
prove repeatability or justify replacing the reference. Keep opt-in.
Recommended next: broader diverse matrix or repeated matched comparison,
with completeness/fairness first and per-patient comfort review. No solver
source changes in this comparison. Docker clean; git diff --check PASS.

## Full 39-course comparison: ReleaseRound and Combined

78 fresh offline solves, 39 cases per mode (15 Hard, 15 Independent, 9
LinkedProtected). Four workers, explicit 20 s budget, 512 MiB cgroup,
network none, no database. Artifacts: memory_full39_{hard,independent,linked}_{release,combined}1.
Historical reference is a collection of four completed runs, NOT a new
matched control: hard15_short20_fixed_dayquality_regression15,
independent15_short20_fixed_dayquality_regression15,
linked_protected_short20_fixed_dayquality6 and
linked_protected_short20_fixed_dayquality_holdout_repeat3. Comparable
baseline settings and all 39 groups of input hashes match.

| Mode | Mandatory | Full | Mean / max seconds | Mean / max peak MiB | Generated gap min | Above 400 MiB |
|---|---:|---:|---|---|---:|---:|
| Historical reference | 17080/17080 | 39/39 | 5.990 / 18.295 | 189.594 / 418.50 | 96590 | 2 |
| release | 17080/17080 | 39/39 | 6.482 / 18.348 | 183.831 / 392.87 | 101670 | 0 |
| combined | 17080/17080 | 39/39 | 6.168 / 18.718 | 179.494 / 392.43 | 118410 | 0 |

Release suite peaks Hard 381.84, Independent 371.68, Linked 392.87 MiB;
suite generated gaps 30990, 40380, 30300 min. Combined peaks 356.05,
367.02, 392.43 MiB; gaps 30930, 56440, 31040 min. Both modes have
worst patient 100% in every case, zero OOM, all 156 reference/result
certificates independently revalidated, all 39 input hash groups match.
Release 109 before-master samples, 108 actual portfolio logs, 71 releases;
combined 108 before-master, 107 actual portfolio logs, 70 releases.
Release counts match round IDs; recorded portfolios match four workers
and requested strategy/cut configuration. Missing actual search logs on
release linked-protected-09 and combined hard-10 remain a telemetry limit.
Independent-09 full again in both modes (release 371.68, combined 367.02
MiB); previous combined 615/626 remains valid evidence.

Comfort regression relative to historical reference: release +5080 min,
combined +21820 min. Independent-15 accounts for 15970 min of combined
regression: exact 671, near-full-room OPTIMAL 673, first full at 17.714 s;
no quality-times phase in that run. Reference and release both had a
quality-times phase reducing 18300 -> 2330 min, first full at 17.343 and
17.325 s. This supports investigating time left for quality, not claiming
proof of a specific gating cause. Both trials also have cross-run comfort
regressions on hard-10/hard-15 and independent-14; no per-patient guarantee.
Do not trade comfort for the 0.44 MiB difference in worst-case peak.
Release is preferred candidate for further validation, not promoted;
combined remains experimental given comfort regression and previous loss.
Next: inspect quality-stage budget gating and target comfort preservation
without losing mandatory sessions; compare fresh matched cases before
broader repeat. No source changes during this matrix, no production changes.
Docker clean; git diff --check PASS (existing LF/CRLF warnings).

## Final bounded acceptance target

Selected candidate: ReleaseRound, original automatic portfolio, 4 workers,
20 s. No further memory optimization for its own sake.
One targeted change, then one full matrix only if targeted gate passes.
Acceptance on all 39 reference cases: 17080/17080 mandatory, 39/39 complete,
worst patient 100%, wall <=20 s, cgroup peak <=400 MiB, total generated
gap <=96590 min (historical reference), all certificates valid, matching
input hashes, no OOM. Preserve the same daily assignments and no increase
in any patient-day gap in the quality stage, including protected sessions.
These are observed test criteria, not guarantees on arbitrary future inputs.
Targeted gate: hard-10/15, independent-14/15, linked-protected-09, selected
before execution. Same hard criteria; aggregate gap strictly below the
prior release subset (25860 min). No fresh retries to select best outcomes.
If gate fails, stop and document; if full acceptance passes, stop optimizing.
Keep experimental opt-in; production rollout is a separate decision.

### FinalComfort targeted gate — failed, stop

One opt-in candidate: `FinalComfort=1` with ReleaseRound. It uses only residual
time after all mandatory appointments are found, permits a fractional budget
of up to four seconds, and retains the existing independent acceptance guard.
No change to the mandatory search or medical constraints. Focused Go tests PASS.
Runs: memory_finalcomfort_target_{hard,independent,linked}1.

| Case | Mandatory | Wall seconds | Peak MiB | Prior release / trial generated gap min |
|---|---:|---:|---:|---|
| hard-10 | 777/777 | 18.912 | 408.28 | 7890 / 6760 |
| hard-15 | 777/777 | 18.989 | 341.32 | 6780 / 6340 |
| independent-14 | 354/354 | 4.274 | 173.47 | 5040 / 5040 |
| independent-15 | 673/673 | 18.312 | 334.89 | 2330 / 2300 |
| linked-protected-09 | 571/571 | 14.389 | 274.45 | 3820 / 3100 |

3152/3152, 5/5 complete, worst patient 100%, all input hashes match,
saved certificates revalidated, zero OOM. Generated gap 25860 -> 23540
min (-8.97%). Hard-10 exceeds the predeclared 400 MiB gate by 8.28 MiB;
the peak is a whole-container observation, not proof that the quality phase
caused the increase. The gate failed, so no further trials and no full
39-course FinalComfort matrix. Do not select only favorable repeats.

**Stop decision:** retain original ReleaseRound as the preferred tested
candidate, with FinalComfort disabled. Combined remains experimental.
Original ReleaseRound achieved 39/39, 17080/17080, worst patient 100%,
18.348 s max, 392.87 MiB max, but generated gap 101670 min exceeds the
historical target 96590 by 5080 min (+5.26%). Thus full acceptance criteria
are NOT met; no production promotion or change. No further optimization
within this task. All results preserved; Docker clean, diff check PASS.

## New Bounded50 acceptance workloads (generation only)

Verified suite: `optimizer/bounded50_reference_v2/` (manifest, input
payloads, metadata, certificates and README). 25 new deterministic base
workloads paired with 25 overprescribed variants; 50 unique hashes.
Full demand/upper 9988/9988; overloaded demand/upper 10078/9988;
90 unavoidable missing. Five cases per cause (weekly frequency, minimum
spacing, absences, room capacity, distinct preparation capacity).
All 50 upper bounds equal independently audited achievable witnesses.
Export and separate saved-input/saved-certificate verification PASS.
Pair comparison confirms only counts differ and no witness hints exist.
Three protected pairs. v1 retained incomplete; v2 fixed synthetic
generation of single protected preparation entries, not medical rules.
No solver benchmark on this suite yet, no production changes.
Future tests should compare against the exact per-course upper bound,
not the impossible requested counts; fairness and comfort are separate
criteria. Keep the existing 20 s / 400 MiB targets and ReleaseRound
candidate; no new model optimization implied by this data creation.

## Bounded50 — first blind ReleaseRound evaluation

Run: `optimizer/hard15_results/bounded50_release_first1/`.
50 fresh sequential isolated solves, four workers, 20 s preview budget,
512 MiB container limit, no network/DB. Original selected ReleaseRound
configuration, no FinalComfort, no new model changes. Runner supports
`-Bounded50`; new test `course_bounded50_preview_test.go` reads only
the exported optimizer input before invoking preview. The exact bounds,
metadata and reference certificates are not supplied as hints or targets.
The test reads metadata only after search, measures full-course fairness
and waiting including protected sessions, checks the bound and clinical
validity, and saves the result. Wall time excludes the post-search audit;
container peak covers the whole test process, including that audit.

| Group | Reached exact maximum | Requested | Exact maximum | Placed | Avoidable missing | Unavoidable missing | Mean / max seconds | Mean / max peak MiB |
|---|---:|---:|---:|---:|---:|---:|---|---|
| Full | 25/25 | 9988 | 9988 | 9988 | 0 | 0 | 6.506 / 18.188 | 177.06 / 379.17 |
| Overprescribed | 10/25 | 10078 | 9988 | 9892 | 96 | 90 | 14.436 / 18.372 | 148.38 / 247.55 |
| Total | 35/50 | 20066 | 19976 | 19880 | 96 | 90 | 10.471 / 18.372 | max 379.17 |

| Cause | Reached | Maximum | Placed | Avoidable missing |
|---|---:|---:|---:|---:|
| Weekly | 2/5 | 1829 | 1813 | 16 |
| Spacing | 1/5 | 1797 | 1779 | 18 |
| Absence | 3/5 | 2769 | 2752 | 17 |
| Room | 2/5 | 1614 | 1589 | 25 |
| Preparation | 2/5 | 1979 | 1959 | 20 |

All 50 result certificates independently re-opened (TestBounded50SavedResults
PASS), all input hashes match the manifest; no medical violations, OOM or
memory.max events. Docker clean, diff check PASS. Full courses worst
patient 100%; overloaded worst 0%. Three zero-session patients on
error-17/19/20, whose valid maximum-cardinality reference witnesses
provide 1/2/3 sessions respectively. Fairness optimality not established.
Waiting totals 59820 / 283300 minutes for full / overloaded respectively;
these are measurements, not directly comparable at different cardinalities.

Diagnostic: exact phase called on 25/25 full cases and only 1/25
overprescribed cases. The existing preview exact-stage gate requires
upper==total and no capacity-proof message; the segmented search also
requires exact requested quantities. A proof that full demand cannot fit
is NOT a proof of the best partial count. Internal upper bound already
equals the independent maximum in 18/25 overloaded cases; for 7 cases it
is loose (06,11,21–25). SearchStatus: 16 infeasible (full demand), 9
search_exhausted, not a certificate of partial optimality.
Acceptance fails on 15 overloaded cases and avoidable zero-session
patients, while time/memory and full cases pass. Do not promote.
No retries or additional optimization during this benchmark. Next
possible bounded task, only on approval: design cardinality-aware partial
search using independently computed safe bounds, not reference answers;
retain full-demand fast path and fairness acceptance.

## Candidate combination plan

1. LP-lite measured separately: preserve four workers, original model and
   automatic portfolio; only cut_level=0. Python and Go focused tests PASS.
   Mean sampled Python anon 381.917 -> 376.781 MiB; file 11.678 -> 11.548 MiB.
   Source: OR-Tools v9.15 sat_parameters.proto (cut_level).
2. Select only independently promising options: ReleaseRound, Portfolio quick,
   and lp-lite (all modest and only one repeated fixture so far). Quick and
   lp-lite are currently mutually exclusive mode strings; a combined mode
   requires explicit implementation and telemetry, not setting both strings.
3. Explicitly enable compatible combinations: existing guards currently
   intentionally prevent concurrent experimental modes. Do not silently
   bypass guards; preserve identical solver parameters when a solver is
   recreated between rounds. Verify actual portfolio telemetry each round.
4. Compare a combined run to a fresh matched control, measure both anonymous
   memory and file cache; no summing individual savings as a forecast.
5. If promising, run diverse hard/independent/protected holdouts and
   completeness/fairness/comfort audit before even considering promotion.
   Never promote solely from six repetitions of a single fixture.

## Segmented maximum-cardinality partial search — Bounded50 gate 1

Opt-in only: `SegmentMaxPartial=1` / `CLINIC_CP_PREVIEW_SEGMENT_MAX_PARTIAL=1`,
short trial, four-worker ReleaseRound, memory=2, reuse=2. Separate from
SegmentPartial checkpoint recovery. Default off; no production activation.
The partial master permits each residual series to select at most its
prescription, maximizes total count first and patient coverage second, and
uses actual selected volume rather than prescribed volume for packing
lower bounds. Calendar-only per-series capacity, aggregate distinct
preparation matching and proven room caps provide upper relaxations.
Daily exact scheduling, assumption cores, activation, all existing
medical constraints and independent Go audit remain in place. The
ordinary full-demand path remains available. Grid-model bounds and
statuses do not become general clinical infeasibility proofs.

Focused Go tests PASS (including opt-in isolation and count-first
acceptance); five Python tests PASS, including exhaustive 5120 calendar /
spacing / weekly combinations (four prescription caps each), room
capacity and soft coverage, fixed sessions and distinct preparation,
and existing ReleaseRound and portfolio checks. Added explicit subset
verification to the saved-results audit; default still requires all 50.

Predefined gate: indices 9,24,27,31,34,36,42,44,45,48,49; one fresh
run, no best-of retries. Exact maxima on all eleven, zero patients
without treatment, <=20 seconds, <=400 MiB, valid schedules required
before a full 50-course run.

Run: `hard15_results/bounded50_release_maxpartial_gate1/`.
Baseline: same eleven cases from `bounded50_release_first1`.
All eleven input hashes match. All result certificates independently
re-opened: TestBounded50SavedResults PASS (explicit subset).

| Metric | Baseline subset | MaxPartial gate |
|---|---:|---:|
| Full courses at demand | 2/2 | 2/2 |
| Overloaded cases at independent maximum | 0/9 | 6/9 |
| Mandatory appointments | 5499/5572 | 5558/5572 |
| Avoidable missing | 73 | 14 |
| Unavoidable missing | 33 | 33 |
| Patients with zero treatment | 3 | 0 |
| Mean wall s | 16.940 | 14.282 |
| Max wall s | 18.372 | 19.397 |
| Peak cgroup MiB | 330.80 | 403.95 |
| OOM / memory.max events | 0 / 0 | 0 / 0 |

| Case | Baseline placed | Gate placed | Proven maximum | Gate peak MiB |
|---|---:|---:|---:|---:|
| full-09 | 687 | 687 | 687 | 316.77 |
| full-24 | 805 | 805 | 805 | 317.59 |
| error-02 | 252 | 256 | 256 | 151.79 |
| error-06 | 188 | 190 | 190 | 127.88 |
| error-09 | 677 | 687 | 687 | 331.17 |
| error-11 | 535 | 542 | 548 | 391.15 |
| error-17 | 275 | 280 | 280 | 135.05 |
| error-19 | 347 | 352 | 356 | 220.26 |
| error-20 | 571 | 582 | 582 | 281.43 |
| error-23 | 367 | 376 | 376 | 187.01 |
| error-24 | 795 | 801 | 805 | 403.95 |

All nine overloaded cases invoked partial-exact. Six returned OPTIMAL
for their grid model; error-11/19/24 returned FEASIBLE, with residual
grid upper / placed respectively 547/541 (plus one protected),
356/352, 805/801. No optimality claim for these three. Error-06 also
has one protected appointment (189 residual). Existing outer upper is
looser than the new grid upper on some cases; error-06 and error-23
continued through redundant no-improvement neighborhoods. Do not treat
these grid upper values as universal off-grid bounds.

Worst patient ratios for error-17/19/20 rose from 0% to
33.33%/33.33%/20%; no zero-treatment patients on the gate. Other
case-level worst ratios unchanged. This establishes improvement, not
globally optimal fairness. The secondary objective is coverage; full
fairness metrics are independently audited, including protected rows.
Do not compare waiting totals across changed cardinalities.

Decision: FAIL predefined gate, despite 59 recovered appointments
(80.82% of avoidable baseline loss), all medical audits passing and
all wall times within budget. Remaining gaps 6+4+4 and peak 403.95
MiB on error-24 violate acceptance. Stop this bounded experiment,
retain source/results, keep flag off, no full Bounded50 rerun, no
production promotion. No further tuning or favorable retries.
Future work, only as a separate approved task: investigate stronger
count-first search/relaxations and budget use on the three residual
failures, without using reference maxima as solver targets or
sacrificing coverage. Full validation still required.

## Partial target-first satisfaction — three-case gate

Separate opt-in `SegmentPartialTarget=1` (requires SegmentMaxPartial),
default off. Try the input-derived count relaxation upper with all
eligible patients covered, using reversible assumptions and a
satisfaction master. On UNKNOWN/INFEASIBLE remove coverage assumptions
first; if necessary remove the count target and restore the weighted
count-first objective. No UNKNOWN is interpreted as a proof. Daily
medical checks, four workers and ReleaseRound unchanged. Each target
attempt uses at most 75% of remaining master search budget to leave a
fallback opportunity. No reference targets supplied to the solver.
Go focused tests and four Python tests PASS (tight/loose upper,
impossible coverage, protected preparation and prior modes).

Predefined gate: indices 36,44,49 only; independent maxima 548,356,805,
zero untreated patients, <=20 seconds, <=400 MiB, medical audits.
One fresh run: `hard15_results/bounded50_release_partialtarget_gate1/`.
Comparator: same three from bounded50_release_maxpartial_gate1.

| Case | Previous placed | Target-first placed | Maximum | Previous peak MiB | Target peak MiB | Target wall s |
|---|---:|---:|---:|---:|---:|---:|
| error-11 | 542 | 521 | 548 | 391.15 | 179.67 | 18.522 |
| error-19 | 352 | 343 | 356 | 220.26 | 156.01 | 18.963 |
| error-24 | 801 | 800 | 805 | 403.95 | 394.54 | 16.756 |

Total 1695 -> 1664 / 1709, avoidable losses 14 -> 45, regression
31 appointments. Zero untreated patients on all three, worst patient
ratios unchanged (75%,33.33%,60%). All three saved certificates
independently re-opened: PASS. Input hashes identical to previous run;
zero OOM and memory.max events. Git diff --check PASS, Docker clean.
The reduced memory is NOT an acceptable optimization: cardinality
regressed. Error-11 partial-exact rejected, ordinary fallback returned
520 generated + one protected. Error-19 and error-24 returned
segment-target-recovery-optimize, not successful target satisfaction.
Error-24 also took the full exact attempt first and had a looser
residual grid upper (811 versus 805 previously); run-to-run room-bound
and dispatch variation confounds attribution. No claim that all
regression is caused solely by the new search strategy.

Decision: FAIL. Keep both flags off by default; do not select
SegmentPartialTarget, do not rerun or launch full Bounded50. Prefer the
previous measured MaxPartial candidate (it too remains unaccepted).
Preserve failed experiment and source for reproducibility. No production
changes. Further work requires a separately scoped approval.

## Historical FixedDayQuality configuration — Bounded50 comparison

Run: `hard15_results/bounded50_fixeddayquality_first1/`.
One fresh run on all 50 synthetic Bounded50 cases. Historical settings
verified against the four archived FixedDayQuality runs; current source
with later experimental modes disabled, not a historical source checkout.
Explicit runner switch `-HistoricalFixedDayQuality` enforces the recorded
configuration: four workers, 20 s, memory=2, reuse=2, activation,
compulsory cells, partial checkpoints, fixed/linked-fixed, near-full=2,
fixed near-full, DayQuality and FixedDayQuality, ExtraCount and
ResidualComfort; portfolio off, ReleaseRound/MaxPartial/Target-first/
FinalComfort/HybridExact/AdaptiveWorkers off. No database or network.

| Metric | Historical FixedDayQuality | ReleaseRound previous |
|---|---:|---:|
| Full courses at maximum | 25/25 | 25/25 |
| Overloaded at maximum | 9/25 | 10/25 |
| All placements | 19876/19976 | 19880/19976 |
| Avoidable missing | 100 | 96 |
| Unavoidable missing | 90 | 90 |
| Patients without treatment | 3 | 3 |
| Mean wall seconds | 10.907 | 10.471 |
| Max wall seconds | 19.363 | 18.372 |
| Peak MiB | 396.36 | 379.17 |
| Courses above 400 MiB | 0 | 0 |
| Full-course waiting minutes | 61580 | 59820 |
| Equal-count overloaded waiting (14 paired cases) | 119920 | 119550 |

All 50 input hashes match the previous ReleaseRound run; all 50 saved
certificates independently re-opened and verified (PASS). No OOM or
memory.max events. Docker clean, git diff --check PASS (existing CRLF
warnings). Full cases: 9988/9988 and every patient 100%; overloaded:
9888/9988, zero-treatment cases 17/19/20. Compared to ReleaseRound,
3 cases gained placements, 8 lost placements, 39 tied; per-case worst
patient ratios unchanged. Full-case waiting 1760 min higher (+2.94%);
equal-count overloaded waiting 370 min higher. No comparison of overall
waiting across unequal appointment counts. One run per configuration,
not a deterministic guarantee; differences include run-to-run variation.

Decision: historical settings do not restore all acceptance criteria on
Bounded50. ReleaseRound is the better observed full-matrix comparator;
MaxPartial remains promising on its limited 11-case gate but is not
validated on the entire matrix. No configuration promoted or activated.

## SegmentPartialCountTarget — three-case gate, failed

Separate opt-in `SegmentPartialCountTarget=1`, requiring `SegmentMaxPartial`.
Unlike the prior `SegmentPartialTarget`, it does not assume every patient is
covered while testing the count upper. It first targets the independently
solved count-relaxation upper only when that relaxation returns OPTIMAL;
with count fixed it maximizes patient coverage. If the target is infeasible or
unknown, it removes the assumption and restores the lexicographic
count-then-coverage objective. The target phase receives 60% of its remaining
master budget to leave time for fallback. Production defaults remain off.

Focused count-target tests PASS, including an attainable target and a loose
relaxation target that must fall back. Full Python optimizer suite: 109/109
PASS. Go API tests PASS.

Predefined gate: Bounded50 error-11/19/24 (indices 36,44,49), one fresh
sequential run, four workers, 20 s per preview, 512 MiB cgroup, network none;
no retries or best-of selection. Run:
`hard15_results/bounded50_release_counttarget_gate1/`.

| Case | Prior MaxPartial | CountTarget placed / independent maximum | Avoidable missing | Worst patient | Waiting min | Wall s | Peak MiB |
|---|---:|---:|---:|---:|---:|---:|---:|
| error-11 | 542 | 548/548 | 0 | 75% | 18510 | 13.758 | 167.11 |
| error-19 | 352 | 356/356 | 0 | 50% | 5550 | 15.190 | 166.81 |
| error-24 | 801 | 798/805 | 7 | 60% | 28070 | 19.226 | 400.25 |

All three result certificates independently re-opened and verified; all
medical audits PASS, hashes match, and no OOM or memory.max events. Error-11
and error-19 attain their independently audited maxima. Error-24 does not:
its count relaxation upper was 811 while the independent maximum is 805;
the partial-exact phase ended in target-recovery-optimize and returned 798.
Its peak exceeds the 400 MiB acceptance limit by 0.25 MiB. Runtime stayed
within 20 s on all three.

Decision: FAIL the predefined gate. Two courses reach maximum, but error-24
has seven avoidable missing appointments and exceeds the memory target.
Do not launch the full 50-course matrix, do not promote or activate this mode,
and do not run favorable retries. Preserve this opt-in experiment and its
results; any further work requires a separately scoped approval.

## Error-24 focused follow-up — room pressure and worker profiles

This is the separately approved Error-24 investigation. The case metadata
proves a maximum of 805/813: patient 18 needs 10 linked targets and 10
distinct same-day preparations, while the shared preparation room has only
300 free minutes; the shortest preparation consumes 50 minutes, so at most
six preparations and six linked targets fit (12/20). The count relaxation
can also prove 805 when it receives that room cap.

Root cause of the earlier loose target: the bounded room diagnostic sorted
rooms by absolute requested work volume. `Кабинет 5` (188 sessions) was
visited first and consumed the short diagnostic budget before the tiny but
severely overloaded `bound50-24-room` (10 sessions) was examined. A generic
pressure priority, demand minutes divided by free room minutes, is now an
opt-in search-order heuristic for MaxPartial. It does not constrain a room;
only an OPTIMAL room CP-SAT result is passed as a cap. A focused 2.5-second
diagnostic now finds `bound50-24-room maximum=6` first. Added regression test
for pressure ordering. This tightened the partial count relaxation to 805,
but did not by itself make the segmented master find the witness in 20 s.

Additional single-run Error-24 experiments, all on the same input hash,
20-second preview, four-CPU/512-MiB container, no network/database, and
independent medical validation:

| Variant | Placed / maximum | Avoidable missing | Wall s | Peak MiB | Result |
|---|---:|---:|---:|---:|---|
| CountTarget, pressure priority | 799/805 | 6 | 19.122 | 360.62 | Fail count |
| CountTarget, stop after first shortage, 75% target budget | 795/805 | 10 | 19.164 | 345.30 | Fail count |
| MaxPartial, adaptive workers, pressure priority | 800/805 | 5 | 16.646 | 424.05 | Fail memory |
| MaxPartial, fixed 3 workers, pressure priority | 798/805 | 7 | 16.604 | 353.93 | Fail count |

The adaptive-worker trial did not downgrade: the master completed in one
round, so telemetry showed workers=4 for its only solve; the 4-worker native
model peaked at 424.05 MiB. Fixed 3 workers met memory and latency, but lost
three appointments versus the previous 4-worker ReleaseRound MaxPartial
result (801/805, 403.95 MiB). The 75% target allocation was worse than the
original 60% allocation, so the count-target fraction was restored to 60%;
the stop-on-shortage shortcut was removed. Pressure priority remains
experimental and is only used in the opt-in partial-search path.

The previous ReleaseRound MaxPartial result remains the highest observed
Error-24 count (801/805) but exceeds the 400-MiB acceptance ceiling by 3.95
MiB. No tested configuration simultaneously reaches 805 and stays at or
below 400 MiB. All tested result certificates are independently validated;
the focused 3-worker certificate is also re-opened by
`TestBounded50SavedResults`. Python and Go focused tests pass.

Decision: FAIL. Keep all modes opt-in/off by default; do not launch the full
50-course matrix or promote any configuration. Preserve the focused runs
and source for reproducibility. Further work should focus on a lower-memory
search strategy that retains the 4-worker cardinality result, not on further
increasing target-first budget or repeating favorable seeds.

## Final Bounded50 MaxPartial reference — user-approved memory envelope

The previous Error-24-only stop decision above was superseded by explicit
approval to accept a peak around 408 MiB. A fresh full 50-course MaxPartial
matrix was then run once, sequentially, with the unchanged 4-worker
ReleaseRound profile and the opt-in pressure-priority ordering for exact room
diagnostics. The 400 MiB gate is retired for this reference; the isolated
container remains capped at 512 MiB.

Run: `hard15_results/bounded50_maxpartial_final_reference1/`.
Frozen summary and reproduction: `optimizer/BOUNDED50_FINAL_REFERENCE.md`.

| Metric | Final full matrix |
|---|---:|
| Courses completed | 50/50 |
| Full-demand cases | 25/25 |
| Overprescribed cases at independent maximum | 23/25 |
| All cases at independent maximum | 48/50 |
| Mandatory placed | 19971/20066 |
| Sum of independent upper bounds | 19976 |
| Unavoidable / avoidable missing | 90 / 5 |
| Zero-treatment patients | 0 |
| Minimum worst-patient completion | 20% |
| Maximum wall | 19.09 s |
| Maximum cgroup peak | 427.52 MiB |
| OOM / memory.max events | 0 / 0 |

Only `bounded50-error-05` (661/662) and `bounded50-error-24` (801/805) are
below their independent upper bounds. Compared with the prior fresh
ReleaseRound full matrix, this run places 91 more mandatory appointments,
reduces avoidable missing from 96 to 5, improves exact-maximum courses from
35/50 to 48/50 and removes all three zero-treatment patients. Wall remains
under 20 s; peak memory is higher but below the 512 MiB cgroup cap.

All 50 saved certificates were reopened and independently audited; input
hashes, upper-bound proofs, protected sessions and clinical constraints
passed. Python 111/111, full Go suite, `go vet`, 15 planted certificates,
15 user certificates and 7 frozen CP references passed. Disposable
PostgreSQL/HTTP integration, overload/retry/cancellation, live child-process
cleanup, checkpoint recovery and six-run memory-series tests passed. The
memory series returned the Python child count to zero after each run; its
peak was 435.92 MiB with no OOM events.

Decision: freeze this as the current synthetic reference profile. Do not
reduce to three workers for memory savings. Keep MaxPartial opt-in and do not
change production defaults: real clinical data validation remains explicitly
unauthorized and unexecuted. See `BOUNDED50_FINAL_REFERENCE.md` for the
complete configuration, detailed metrics and reproduction commands.

## Final reconciliation: historical 39-course comfort reference

The remembered full-cardinality/comfort profile is the saved four-run
collection `hard15_short20_fixed_dayquality_regression15` (15),
`independent15_short20_fixed_dayquality_regression15` (15),
`linked_protected_short20_fixed_dayquality6` (6), and
`linked_protected_short20_fixed_dayquality_holdout_repeat3` (3). The 39 rows
sum to 17,080/17,080 mandatory placements, 39/39 full courses, 100% minimum
worst-patient completion, and 96,590 final generated waiting minutes. Maximum
wall time was 18.295 s, peak memory 418.50 MiB, protected appointments 155,
and OOM/OOM-kill counts zero. All 39 saved result rows are marked validated;
all 39 logs contain the quality phase. This is a collection of four existing
runs, not a new one-shot 39-course execution.

The historical profile predates ReleaseRound and MaxPartial. It used four
workers, 20 seconds, DayQuality and FixedDayQuality. On the same 39 input hash
groups, the later fresh ReleaseRound comparison also achieved 17,080/17,080
and 39/39, but observed 101,670 generated waiting minutes (+5,080, +5.26%),
18.348 s maximum and 392.87 MiB peak. This is an observed cross-run difference,
not proof that ReleaseRound alone caused the comfort change. Under the updated
user-approved 512 MiB limit, the historical 418.50 MiB peak is acceptable;
the old 400 MiB gate is retired.

Selection for the fully feasible workload: use **PEAK**, the historical
`v16-best-count` profile with DayQuality and FixedDayQuality, as the primary
reference. The 39
input SHA-256 values match ReleaseRound exactly, and both profiles achieved
39/39 full courses and 39/39 accepted quality results. Historical timing was
better at every reported quantile: mean 5.990 vs 6.482 s (-7.6%), median 4.105
vs 4.334 s (-5.3%), P90 15.087 vs 15.795 s (-4.5%), and max 18.295 vs 18.348 s
(-0.3%). It also reduced waiting by 5,080 minutes (-5.0%). The combined
portfolio is ineligible: it accepted quality on only 38/39 courses and had
118,410 waiting minutes. Keep four workers; do not enable ReleaseRound or
SegmentMaxPartial for this selected full-feasibility profile. `SegmentPartial`
is still the checkpoint-recovery path and is not MaxPartial.

Bounded50 MaxPartial is a distinct overloaded-workload reference. Its 25
full-demand courses all have accepted quality results: 368,760 -> 61,470
generated gap minutes (-83.33%) with unchanged daily assignments and no
patient-day worsening. None of its 25 overprescribed courses has an accepted
quality result. DayQuality requires a full date-fixed incumbent, and the
20-second ShortTrial path skips residual comfort for partial schedules.
Therefore Bounded50 establishes the historical comfort criterion for its
25 full-demand cases only; comfort on partial MaxPartial schedules remains
unverified. Do not compare its 284,260 total waiting minutes with the 39-course
historical 96,590: the matrices and scheduled cardinalities differ.

Decision: retain two separate synthetic references with explicit scope — the
39-course historical full-feasibility/comfort reference and the 50-course
MaxPartial overloaded-cardinality reference. Do not merge their metrics or
claim that one configuration has passed both suites. A workload-specific
selection may use PEAK for full courses and PEAK-OVERLOAD for overprescribed
courses, but keep their comfort and cardinality evidence separate. No further
full-matrix run is justified by this audit; production defaults remain unchanged.

PEAK is the selected primary model when all courses are fully feasible. It has
the best observed time among the saved 39-course profiles that passed every
comfort check. PEAK itself is not the overloaded-workload choice; use the
separate PEAK-OVERLOAD / MaxPartial profile there. Its historical 50-case
reference reached 48/50 upper bounds; the later workload-specific best-of
collection reached 49/50 without establishing comfort on partial schedules.

Fresh PEAK overload stress run `peak_bounded50_stress_20261204_01` completed
and validated all 50 deterministic inputs (same 50 SHA-256 values as
`bounded50_fixeddayquality_first1`). It placed 19,871/20,066 mandatory
appointments, attained 34/50 independent upper bounds, with 105 avoidable and
90 unavoidable missing. All 25 full-demand courses were at upper bound and
accepted DayQuality: generated daily gaps fell 368,760 -> 61,020 (-83.45%).
No partial schedule accepted quality; three patients across overloaded cases
received zero appointments. Mean/median/P90/max wall were 10.563/9.328/17.746/
18.487 s, peak memory 395.94 MiB, with zero memory.max/OOM/OOM-kill events.
This repeated same-input run differed from the prior historical run by five
placements (19,871 vs 19,876) but retained 34/50 upper-bound attainment.
`TestBounded50SavedResults` independently audited all 50 certificates;
`go test ./... -count=1` and `go vet ./...` passed. Keep PEAK for fully feasible
courses and MaxPartial as the separate overloaded-cardinality profile; do not
claim comfort for partial schedules or combine their metrics.

Workload-specific follow-up: the runner now names the overload counterpart
`PEAK-OVERLOAD` (`-Profile peak-overload`, Bounded50 indices 26..50). A fresh
25-case MaxPartial run placed 9,984/10,078, attained 23/25 upper bounds and
left no patient at zero; targeted repeats raised error-05 to 662/662 and
error-09 to 687/687. The best-per-case selection across identical input hashes
placed 9,985/10,078, attained 24/25 upper bounds, and left zero patients
uncovered. The only remaining gap is error-24 at 802/805; repeated runs ranged
from 796 to 802, so the three-place gap is unresolved search headroom, not a
proof of infeasibility.

Combined with the unchanged PEAK full-feasibility half (9,988/9,988 and
25/25 accepted quality checks), the workload-specific best-of reference is
19,973/20,066 against an independent upper bound of 19,976 (49/50 cases at
upper bound). Full-course generated daily gaps remain 368,760 -> 61,020
(-83.45%); no comfort claim is made for partial schedules. Maximum selected
case wall time is 18.734 s, peak memory 413.87 MiB, with no OOM or OOM-kill.
The best-of collection is multi-run, not a single batch, and its 25 selected
certificates passed `TestBounded50SavedResults` independently.
