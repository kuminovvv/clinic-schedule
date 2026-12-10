# Bounded50 reference suite — verified v2

Created 2026-12-04. Synthetic data only. Test-only generator in
`cmd/api/course_bounded50_reference_test.go`. No scheduler calls were used
to construct the input, witness, or mathematical bound. No clinical DB.

25 independently seeded base workloads, each with a feasible and an
overprescribed counterpart. 50 distinct input SHA256 fingerprints. Each
pair differs only in the requested quantities; the medical constraints,
patient admission windows, absences and occupancy are identical.
The core workload generator reuses the established planted construction
and external-room pressure. New bottlenecks are deliberately controlled
to make their exact capacity provable. Some bottleneck rooms are separate
from the core; this is a bounded diagnostic suite, not a random sample of
clinical errors or 50 unrelated courses.

| Group | Cases | Requested | Exact maximum | Unavoidable missing |
|---|---:|---:|---:|---:|
| Full | 25 | 9988 | 9988 | 0 |
| Overprescribed | 25 | 10078 | 9988 | 90 |
| Total | 50 | 20066 | 19976 | 90 |

9–21 patients per course; 120–813 requested mandatory appointments.
Three pairs include immutable protected sessions. Preparation bottlenecks
include distinct same-day earlier alternative preparations, with enough
prescribed preparations to pass the plan prerequisite-count validator.
Optional requests are not included in the mandatory upper bound.

## Proof

For each course, upperBound = total mandatory demand - affected group
demand + independently computed group upper bound. The saved audited
witness has exactly upperBound mandatory sessions, including protected
appointments; therefore the lower and upper bounds coincide.

- Pairs 01–05: rolling weekly frequency; exhaustive date subsets.
- Pairs 06–10: minimum spacing; exhaustive date subsets.
- Pairs 11–15: absences and open calendar days; exhaustive date subsets.
- Pairs 16–20: room capacity; free work minutes after the union of
  immutable bookings, divided by shortest session duration.
- Pairs 21–25: preparation room capacity plus one-to-one distinct
  matching to earlier preparation sessions.

The unavoidable deficit is 1–10 sessions in an overprescribed case.
This certifies maximum cardinality, not optimal fairness or waiting time.
Do not treat every possible placement of the unavoidable deficit as equal
in quality.

## Files and verification

`manifest.json`: all 50 course IDs, input fingerprints, requested
mandatory counts, exact upper bounds, witness counts, unavoidable missing,
protected counts and proof details.
`inputs/`: 50 plain optimizer payloads, with no searchHint or answer metadata.
`certificates/`: 50 independently audited schedules of newly generated
appointments (protected appointments are in metadata).
`metadata/`: proof record, original full plans and protected appointments.
Only the course inputs, never the answers or bound-specific hints, are to
be supplied to an optimizer trial. The actual solver must derive its
own bound or return a valid result; test expectations stay external.

On Windows PowerShell, from backend:

```powershell
$env:GOMEMLIMIT='256MiB'
$env:GOGC='40'
$env:GOFLAGS='-p=1'
$env:CLINIC_BOUNDED50_VERIFY_DIR=Join-Path (Resolve-Path optimizer).Path 'bounded50_reference_v2'
go test ./cmd/api -run '^TestBounded50Verify$' -v -count=1
```

For a new export, set CLINIC_BOUNDED50_EXPORT_DIR to a new nonexistent
directory and run TestBounded50Export. Existing files are never overwritten.
v1 is an incomplete attempt, retained separately: the base generator's
single protected session could leave an invalid residual prerequisite count.
v2 avoids single-session protection on linked base courses. Three other
pairs retain protected sessions. No medical rule or production code changed.

Verified: TestBounded50Export PASS (50), TestBounded50Verify PASS (50)
in a separate process, all upper bounds recomputed from exported payloads,
all saved witnesses re-opened and audited. Independent pair comparison:
only quantities differ, no searchHint. No optimizer speed, memory or
attainment test has been performed on these 50 courses yet. For future
ReleaseRound evaluation, keep 20 s and 400 MiB observed peak targets,
judge completeness against upperBound (not impossible full demand),
and report fairness/comfort separately.
