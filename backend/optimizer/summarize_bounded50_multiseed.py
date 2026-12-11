"""Offline, create-only summary for three independently audited Bounded50 runs.

Reads each fresh 25+25 synthetic result set, verifies the known reference
fingerprints/bounds and exact resource settings, and compares all seeds.
The independent Go certificate audit MUST be run separately before citing the
report as clinically validated. This script never reads production data.
"""

from __future__ import annotations

import argparse
import csv
import json
import math
from pathlib import Path
from statistics import mean, median

from compare_bounded50_runs import compare


def quantile90(values: list[float]) -> float:
    ordered = sorted(values)
    return ordered[max(0, math.ceil(len(ordered) * 0.9) - 1)]


def rounded(value: float) -> float:
    return round(value, 3)


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--results-root", type=Path, required=True)
    parser.add_argument("--reference", type=Path, required=True)
    parser.add_argument("--run-suffix", default="20261210")
    parser.add_argument("--seeds", type=int, nargs="+", default=[1, 2, 3])
    parser.add_argument("--output-prefix", type=Path, required=True)
    args = parser.parse_args()
    if len(args.seeds) != len(set(args.seeds)) or not args.seeds:
        raise ValueError("provide unique positive seeds")
    if any(s <= 0 for s in args.seeds):
        raise ValueError("seed must be positive")

    all_rows: list[dict] = []
    per_seed: list[dict] = []
    ref = json.loads(args.reference.read_text(encoding="utf-8-sig"))
    if len(ref) != 50 or len({r["case"] for r in ref}) != 50:
        raise ValueError("expected all 50 unique reference cases")
    for seed in args.seeds:
        folders = {
            kind: args.results_root / f"ref50_repeat_s{seed}_{kind}_20s_{args.run_suffix}"
            for kind in ("full", "overload")
        }
        fresh: dict[str, list[dict]] = {}
        for kind, directory in folders.items():
            settings = json.loads((directory / "settings.json").read_text(encoding="utf-8-sig"))
            expected_indices = list(range(1, 26)) if kind == "full" else list(range(26, 51))
            expected_profile = "PEAK" if kind == "full" else "PEAK-OVERLOAD"
            for key, expected in {
                "runName": directory.name, "profile": expected_profile,
                "segmentSeed": seed, "previewBudgetSeconds": 20,
                "cpus": 4, "memoryMiB": 512, "bounded50": True,
                "shortTrial": 1, "segmentWorkers": 4, "indices": expected_indices,
            }.items():
                if settings.get(key) != expected:
                    raise ValueError(f"{directory.name}: {key}={settings.get(key)!r} != {expected!r}")
            rows = json.loads((directory / "results.json").read_text(encoding="utf-8-sig"))
            if len(rows) != 25 or len({r["case"] for r in rows}) != 25:
                raise ValueError(f"{directory.name}: expected 25 unique result rows")
            if any(r["case"].startswith("bounded50-" + ("full" if kind == "full" else "error") + "-") is False for r in rows):
                raise ValueError(f"{directory.name}: incorrect workload type")
            fresh[kind] = rows

        comparison = compare(
            args.reference,
            folders["full"] / "results.json",
            folders["overload"] / "results.json",
        )
        if comparison["cases"] != 50:
            raise ValueError(f"seed {seed}: incomplete reference comparison")
        case_map = {r["case"]: r for values in fresh.values() for r in values}
        for entry in comparison["comparisons"]:
            original = case_map[entry["case"]]
            all_rows.append({
                "seed": seed, "case": entry["case"],
                "workload": "full" if "-full-" in entry["case"] else "overloaded",
                "mandatory": original["mandatory"], "placed": entry["placed"],
                "upperBound": entry["upperBound"],
                "avoidableMissing": entry["avoidableMissing"],
                "exactMaximum": entry["placed"] == entry["upperBound"],
                "coveredPatients": entry["coveredPatients"],
                "coverageRegression": entry["coverageRegression"],
                "worstPatientPercent": entry["worstPatientPercent"],
                "fairnessRegression": entry["fairnessRegression"],
                "wallSeconds": entry["wallSeconds"],
                "peakMiB": entry["peakMiB"],
                "budgetMet": entry["budgetMet"],
                "oom": entry["memoryOOM"],
                "oomKill": entry["memoryOOMKill"],
                "auditedBySolverTest": original["validated"],
                "fallbackPlaced": original["preview"]["fallbackPlaced"] + original["protected"],
                "afterGoPlaced": original["preview"]["goImprovedPlaced"] + original["protected"],
            })

        times = [r["wallSeconds"] for r in case_map.values()]
        peaks = [r["peakMiB"] for r in case_map.values()]
        per_seed.append({
            "seed": seed,
            "courses": comparison["cases"],
            "atUpper": comparison["atUpperBound"],
            "atUpperFull": sum(r["case"].startswith("bounded50-full-") and r["placed"] == r["upperBound"] for r in case_map.values()),
            "atUpperOverload": sum(r["case"].startswith("bounded50-error-") and r["placed"] == r["upperBound"] for r in case_map.values()),
            "meetsReferenceIncludingFairness": comparison["meetsReferenceCases"],
            "placed": comparison["totalPlaced"],
            "upper": comparison["sumUpperBounds"],
            "avoidableMissing": comparison["avoidableMissing"],
            "fairnessRegressions": comparison["fairnessRegressions"],
            "coverageRegressions": comparison["coverageRegressions"],
            "budgetViolations": comparison["budgetViolations"],
            "oomCases": comparison["oomCases"],
            "meanSeconds": rounded(mean(times)),
            "medianSeconds": rounded(median(times)),
            "p90Seconds": rounded(quantile90(times)),
            "maxSeconds": rounded(max(times)),
            "maxPeakMiB": rounded(max(peaks)),
            "zeroCoveredPatients": sum(
                not r["placed"] for case in case_map.values() for r in case["fairness"]["patients"]
            ),
        })

    by_case = {}
    for row in all_rows:
        by_case.setdefault(row["case"], []).append(row)
    unstable = [
        {
            "case": name,
            "atUpperSeeds": [r["seed"] for r in rows if r["exactMaximum"]],
            "notAtUpperSeeds": [r["seed"] for r in rows if not r["exactMaximum"]],
            "minPlaced": min(r["placed"] for r in rows),
            "maxPlaced": max(r["placed"] for r in rows),
            "upperBound": rows[0]["upperBound"],
        }
        for name, rows in sorted(by_case.items())
        if len(rows) != len(args.seeds) or not all(r["exactMaximum"] for r in rows)
    ]
    report = {
        "scope": "three fresh seed repetitions; synthetic Bounded50 exact count reference",
        "seeds": args.seeds,
        "limits": {"perCaseBudgetSeconds": 20, "cpus": 4, "memoryMiB": 512},
        "cases": 50,
        "trials": len(all_rows),
        "atUpperTrials": sum(r["exactMaximum"] for r in all_rows),
        "alwaysAtUpperCases": 50 - len(unstable),
        "unstableOrBelowUpperCases": unstable,
        "totalAvoidableMissing": sum(r["avoidableMissing"] for r in all_rows),
        "totalFairnessRegressions": sum(r["fairnessRegression"] for r in all_rows),
        "totalCoverageRegressions": sum(r["coverageRegression"] for r in all_rows),
        "totalBudgetViolations": sum(not r["budgetMet"] for r in all_rows),
        "totalOOMEvents": sum(bool(r["oom"] or r["oomKill"]) for r in all_rows),
        "perSeed": per_seed,
        "independentGoAuditRequired": True,
    }
    json_path = args.output_prefix.with_suffix(".json")
    csv_path = args.output_prefix.with_suffix(".csv")
    md_path = args.output_prefix.with_suffix(".md")
    if any(p.exists() for p in (json_path, csv_path, md_path)):
        raise FileExistsError("all output paths must be new (create-only)")
    json_path.write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    with csv_path.open("x", encoding="utf-8-sig", newline="") as file:
        writer = csv.DictWriter(file, fieldnames=list(all_rows[0]))
        writer.writeheader()
        writer.writerows(sorted(all_rows, key=lambda x: (x["seed"], x["case"])))
    lines = [
        "# Проверка воспроизводимости Bounded50 v2 — три seed",
        "",
        "**Синтетические эталоны. Production не изменён.** Лимит каждого курса: 20 с, 4 CPU, 512 MiB, без сети и БД. PEAK — полностью выполнимые, PEAK-OVERLOAD — перегруженные.",
        "",
        "| Seed | Доказанный максимум | Назначено | Лишний дефицит | Среднее, с | P90, с | Максимум, с | Пик MiB |",
        "|---:|---:|---:|---:|---:|---:|---:|---:|",
    ]
    for s in per_seed:
        lines.append(f'| {s["seed"]} | {s["atUpper"]}/50 | {s["placed"]}/{s["upper"]} | {s["avoidableMissing"]} | {s["meanSeconds"]} | {s["p90Seconds"]} | {s["maxSeconds"]} | {s["maxPeakMiB"]} |')
    lines.extend(["", f'**Итог:** доказанный максимум в {report["atUpperTrials"]}/{report["trials"]} независимых запусках. Устойчивое достижение максимума всеми seed: {report["alwaysAtUpperCases"]}/50 курсов.', ""])
    if unstable:
        lines.extend(["## Недостигнутые максимумы", "", "| Курс | Максимум | Min | Max | Seed ниже максимума |", "|---|---:|---:|---:|---|"])
        for c in unstable:
            lines.append(f'| {c["case"]} | {c["upperBound"]} | {c["minPlaced"]} | {c["maxPlaced"]} | {", ".join(map(str, c["notAtUpperSeeds"]))} |')
    else:
        lines.append("**Ни один курс не оказался ниже доказанной верхней границы в трёх запусках.**")
    lines.extend(["", f'Регрессии относительно канонического эталона по fairness: {report["totalFairnessRegressions"]}; охвату пациентов: {report["totalCoverageRegressions"]}; превышениям лимита 20 с/512 MiB или событиям OOM: {report["totalBudgetViolations"]}/{report["totalOOMEvents"]}.', "", "Достижение верхней границы доказывает только максимум числа обязательных процедур. Для доказательства независимой клинической правильности следует дополнительно выполнить `TestBounded50SavedResults` для всех шести наборов сертификатов (50 эталонов × 3 seed).", ""])
    md_path.write_text("\n".join(lines), encoding="utf-8")
    print(f'MULTISEED_SUMMARY {report["atUpperTrials"]}/{report["trials"]} upper; always={report["alwaysAtUpperCases"]}/50; avoidable={report["totalAvoidableMissing"]}; report={md_path}')


if __name__ == "__main__":
    main()
