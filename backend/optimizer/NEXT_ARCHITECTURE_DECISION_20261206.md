# Decision after failed Master/Day micro-optimizations (2026-12-06)

**Decision: stop unmeasured Master/Day tweak-and-revert loops.**
Do not promote the experimental CP-SAT optimizer to production at this
point. The unchanged existing scheduler remains authoritative.

## Problem: two incompatible expectations without proof

- A 20-second solver budget is imposed in the current *test*
  `TestBounded50Preview`, in the `peak-overload` benchmark profile,
  and by the exact phase coordinator
  (`seconds = min(20, ...)`). Raising a container memory cap does
  not extend the actual solving time.
- Current fresh Bounded50 witnesses are clinically valid but the difficult
  cases do **not** attain their input-derived proven upper on every run.
  Repeated `error-11` results have ranged from 540 to 548 (upper 548)
  and `error-24` from 801 to 805 (upper 805). A frozen reference
  certificate is a feasibility proof, **not** proof that fresh runs
  can reproduce it within 20 seconds.
- SQL SELECT-only synthetic preflight and HTTP crash/cancellation tests
  passed. However, approved real-data shadow comparison, production
  request admission and a reviewed release patch are still outstanding.

## Proposed design: fast safe result + deeper optimization

1. **Fast preview (bounded response, not a claimed optimum).**
   Within the original latency target, return the best independently
   validated incumbent. If CP-SAT returns UNKNOWN, times out, crashes or
   cannot improve the incumbent, retain the valid fallback. Do not label
   a merely feasible candidate OPTIMAL. Return metadata containing
   validation status, proven bound *only where actually proven*,
   count, covered patients, worst-patient fraction and remaining gap.
2. **Optional deeper search outside the synchronous response.**
   Operate on a separately authorized immutable/de-identified snapshot
   with an explicit longer budget, reproducible input hash, separate
   worker admission and cancellation. Try bounded, independently seeded
   restarts/CP-SAT portfolios or a strengthened exact formulation,
   retaining **only independently audited** improvements. These
   are design requirements, **not an already implemented background job**.
3. **Strict selection and human-controlled publication.**
   Compare candidates lexicographically: mandatory count, covered
   patients, exact rational worst-patient completion, then waiting and
   patient-day comfort. Never trade a mandatory placement for a fairness
   gain. A clinical audit must also re-check immutable/protected slots,
   distinct preparation witnesses, precedence, frequency, absences,
   patient/room time conflicts and legacy occupied sessions.
   Before using a candidate, compare input/snapshot version and protected
   event versions. Stale candidates are rejected and recomputed.
   Production publishing requires the existing authorized UI/workflow,
   human review where required and atomic write/rollback safeguards;
   the shadow worker itself must **not** write clinical schedules.
4. **Failure isolation.** Rate-limit concurrent solves in the *actual*
   server or worker (the tested HTTP limiter is test-only), bound CPU
   and configured container RAM, audit timeouts/OOM and cancellation,
   and preserve the existing generation path as the rollback target.

## Next single decisive experiment (synthetic-only)

Instead of another change to the Master, compare **actual solver time**
on the same hard synthetic inputs at different budgets.

- Add a strictly gated *test-only* research budget (20 / 60 / 120
  seconds) through `TestBounded50Preview`, its offline benchmark
  harness, and the Go exact-phase allocation. Do **not** silently
  remove the production 20-second limit. A change only to Docker
  `--memory` or an outer Go timeout is **not** a valid time-budget
  experiment; the internal `min(20, ...)` would remain.
- Run at least `error-04`, `error-11`, `error-24` (then expand
  to all Bounded50); repeat each budget with multiple explicitly
  recorded solver seeds and fresh starts. Honor the same 4 CPU per
  single solve, independent Go clinical audit, strict fairness
  comparison, OOM monitoring, and host RAM guard. Preserve the
  frozen reference and forbid its use as a solver hint.
- Report: target vs actual exact CP-SAT seconds; verified mandatory
  count; input-derived count upper and gap; max-min fraction as exact
  rational; number of Master rounds / daily INFEASIBLE cuts /
  daily UNKNOWN / days skipped at deadline; fallback/repair gains;
  resource usage. Aggregate tracing must not include patient IDs.
- **Decision from experiment**: If more time achieves consistent upper
  bounds without fairness regressions, prototype the two-stage
  offline workflow. If even long runs remain unstable, redesign the
  decomposition or try a fully integrated exact model for difficult
  rooms/days, rather than making further minor timing/activation changes.

## Release gates (separate quality from safety)

**Quality gate (synthetic):** no independently invalid candidates,
no unfair comparison that sacrifices cardinality, and a measured
reproducible improvement over current fresh baseline. If full
50/50-under-20s remains a product requirement, treat it as **unmet**,
not as a reason to mislabel an approximate result optimal.

**Shadow gate (approved real-data environment):** explicitly approved
scope/retention, separate SELECT-only role, isolated `preview-only`
process startup, route/SQL write-denial, snapshots including protected
and off-grid occupancy, independent clinical audits, DST/locale
coverage, fallback comparison and resource/concurrency metrics.
Do not use the real clinic DB before authorization.

**Production gate:** reviewed deployable diff and migration/rollback
plan, production admission/monitoring (not test-only), authorized
publication workflow, clinical sign-off and controlled feature-flag
rollout. All production flags remain unchanged today.

**Scope of this decision:** research architecture and test design only;
no new worker, database table, production API, release flag or solver
behavior was deployed or changed by this decision.

**Research update (2026-12-06):** The 20/60/120-second experiment has
been implemented as an isolated synthetic-only test path and executed
on error-11 and error-24; see `BOUNDED50_TIME_BUDGET_20261206.md`.
Extended search can reach the upper, but the 20-second control sometimes
already does. On error-11, two independent 60-second-budget runs
reached 548/548 in under 20 seconds of actual wall time because the
initial target-count probe was allotted more time. Before building a
new background/worker architecture, test that narrower within-20-second
allocation hypothesis. Production is still NO-GO.
