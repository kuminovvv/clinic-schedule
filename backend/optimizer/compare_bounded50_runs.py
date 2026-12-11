"""Offline, read-only comparison of fresh Bounded50 runs to an audited reference.

This script is NOT used by any solver. It can only inspect saved results after
the runs have completed. Clinical correctness still requires the independent
Go TestBounded50SavedResults audit of each certificate.
"""

import argparse
import json
import math
from pathlib import Path


def _rows(path):
    rows = json.loads(Path(path).read_text(encoding="utf-8-sig"))
    if not isinstance(rows, list):
        raise ValueError(f"expected an array in {path}")
    by_case = {}
    for row in rows:
        name = row["case"]
        if name in by_case:
            raise ValueError(f"duplicate case: {name}")
        by_case[name] = row
    return by_case


def compare(reference_path, full_results_path, overload_results_path):
    reference = _rows(reference_path)
    full = _rows(full_results_path)
    overload = _rows(overload_results_path)
    if set(full) & set(overload):
        raise ValueError("case occurs in both fresh runs")
    results = dict(full, **overload)
    if set(results) != set(reference):
        missing = sorted(set(reference) - set(results))
        unexpected = sorted(set(results) - set(reference))
        raise ValueError(f"case set differs: missing={missing}, unexpected={unexpected}")
    if not reference:
        raise ValueError("empty reference")

    comparisons = []
    for name in sorted(reference):
        ref, row = reference[name], results[name]
        if row.get("validated") is not True:
            raise ValueError(f"result is not reported validated: {name}")
        for key in ("inputSHA256", "upperBound", "mandatory"):
            if row[key] != ref[key]:
                raise ValueError(f"{name}: {key} does not match reference")
        placed = row["placed"]
        upper = row["upperBound"]
        worst = row["worstPatientPercent"]
        if (not isinstance(placed, int) or not 0 <= placed <= upper or
                not isinstance(worst, (int, float)) or
                not math.isfinite(worst) or not 0 <= worst <= 100):
            raise ValueError(f"invalid placed/fairness values: {name}")
        patients = row["fairness"]["patients"]
        if len(patients) != ref["patientCount"]:
            raise ValueError(f"missing patient fairness measurements: {name}")
        covered = sum(p["placed"] > 0 for p in patients)
        if any(p["placed"] < 0 or p["placed"] > p["demand"] for p in patients):
            raise ValueError(f"invalid patient fairness data: {name}")
        fair_regression = worst + 1e-7 < ref["worstPatientPercent"]
        coverage_regression = covered < ref["coveredPatients"]
        maxed = placed == upper
        oom = row.get("memory_oom", 0)
        oom_kill = row.get("memory_oom_kill", 0)
        wall = row["wallSeconds"]
        peak = row["peakMiB"]
        if (not isinstance(wall, (int, float)) or not math.isfinite(wall) or wall < 0 or
                not isinstance(peak, (int, float)) or not math.isfinite(peak) or peak < 0):
            raise ValueError(f"invalid time/memory metrics: {name}")
        budget_ok = wall <= 20 and peak <= 512 and not oom and not oom_kill
        comparisons.append(dict(
            case=name, placed=placed, referencePlaced=ref["placed"],
            upperBound=upper, avoidableMissing=upper - placed,
            worstPatientPercent=worst,
            referenceWorstPatientPercent=ref["worstPatientPercent"],
            fairnessRegression=fair_regression,
            coveredPatients=covered, referenceCoveredPatients=ref["coveredPatients"],
            coverageRegression=coverage_regression,
            wallSeconds=wall, peakMiB=peak,
            memoryOOM=oom, memoryOOMKill=oom_kill,
            budgetMet=budget_ok,
            meetsReference=maxed and not fair_regression and not coverage_regression
            and budget_ok
        ))

    return dict(
        scope="post-run Bounded50 reference comparison (not an independent clinical audit)",
        cases=len(comparisons),
        atUpperBound=sum(c["placed"] == c["upperBound"] for c in comparisons),
        meetsReferenceCases=sum(c["meetsReference"] for c in comparisons),
        totalPlaced=sum(c["placed"] for c in comparisons),
        totalReferencePlaced=sum(c["referencePlaced"] for c in comparisons),
        sumUpperBounds=sum(c["upperBound"] for c in comparisons),
        avoidableMissing=sum(c["avoidableMissing"] for c in comparisons),
        fairnessRegressions=[c["case"] for c in comparisons if c["fairnessRegression"]],
        coverageRegressions=[c["case"] for c in comparisons if c["coverageRegression"]],
        maxWallSeconds=max(c["wallSeconds"] for c in comparisons),
        maxPeakMiB=max(c["peakMiB"] for c in comparisons),
        oomCases=[c["case"] for c in comparisons if c["memoryOOM"] or c["memoryOOMKill"]],
        budgetViolations=[c["case"] for c in comparisons if not c["budgetMet"]],
        comparisons=comparisons
    )


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--reference", required=True)
    parser.add_argument("--full-results", required=True)
    parser.add_argument("--overload-results", required=True)
    parser.add_argument("--output", help="create a new JSON report; never overwrite")
    args = parser.parse_args()
    report = compare(args.reference, args.full_results, args.overload_results)
    raw = json.dumps(report, ensure_ascii=False, indent=2) + "\n"
    if args.output:
        with open(args.output, "x", encoding="utf-8") as f:
            f.write(raw)
        print(f"BOUNDED50_COMPARISON {report['atUpperBound']}/{report['cases']} at upper; "
              f"{report['meetsReferenceCases']}/{report['cases']} meet reference including fairness; "
              f"avoidable={report['avoidableMissing']}; report={args.output}")
    else:
        print(raw, end="")
