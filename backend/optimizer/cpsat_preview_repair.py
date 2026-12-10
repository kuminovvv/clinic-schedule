"""Input-driven local CP-SAT repair of a validated preview incumbent.

Choose patients and dates from the *current input and residual deficits*,
never from benchmark identifiers or saved reference certificates. Frozen
appointments are immutable. Go independently validates the entire result.
Room caps are used only to prioritize searches, never as new constraints.
"""
import json
import os
import sys
import time
from collections import Counter, defaultdict
from datetime import date, timedelta
from fractions import Fraction

from cpsat_window_repair import repair_days


def _room(procedure):
    return (procedure.get("room") or "").strip().casefold()


def _deficits(data, appointments, room_caps):
    """Return unsatisfied series grouped by room and known room headroom.

    A proved room bound may already be saturated. Such a room cannot supply
    an additional appointment; unknown room bounds are never guessed.
    """
    procedures = data["procedures"]
    scheduled = Counter((row["patientNumber"], row["procedureId"])
                        for row in appointments)
    by_room = defaultdict(Counter)
    room_placed = Counter(_room(procedures[row["procedureId"]])
                          for row in appointments)
    caps = {str(room).strip().casefold(): cap for room, cap in room_caps.items()}
    for plan in data["plans"]:
        patient = plan["patientNumber"]
        for pid in plan["procedureIds"]:
            if procedures[pid].get("isOptional"):
                continue
            missing = plan["procedureCounts"][pid] - scheduled[patient, pid]
            if missing > 0:
                room = _room(procedures[pid])
                if room not in caps or room_placed[room] < caps[room]:
                    by_room[room][patient] += missing
    return by_room, room_placed


def rank_patient_scopes(data, appointments, room_caps=None):
    """Rank bounded whole-patient repairs without any known patient numbers.

    Multi-patient shortages sharing a room are tried first because moving a
    single patient may not unblock its room. Limit each model's size by the
    input patient count and a fixed search-budget cap, not a case identity.
    """
    by_room, room_placed = _deficits(data, appointments, room_caps or {})
    max_scope = min(6, len(data["plans"]))
    candidates = []
    for room, deficits in by_room.items():
        ordered = sorted(deficits, key=lambda p: (-deficits[p], p))
        selected = frozenset(ordered[:max_scope])
        if selected:
            candidates.append(((-len(selected), -sum(deficits.values()),
                                -room_placed[room], room), selected))
    candidates.sort(key=lambda row: row[0])
    scopes = []
    for _, patients in candidates:
        if patients not in scopes:
            scopes.append(patients)
    return scopes


def rank_resource_neighbor_scopes(data, appointments, room_caps=None):
    """Whole-patient scope including owners of competing room appointments.

    Protected external slots are deliberately excluded: they stay immutable
    occupied intervals. Rank from the actual current-room load and deficit,
    never a test identifier or manually selected patient number.
    """
    shortages, room_placed = _deficits(data, appointments, room_caps or {})
    procs = data["procedures"]
    active_patients = {plan["patientNumber"] for plan in data["plans"]}
    by_room = defaultdict(Counter)
    for row in appointments:
        n = row["patientNumber"]
        if n in active_patients:
            by_room[_room(procs[row["procedureId"]])][n] += 1
    candidates = []
    for room, deficits in shortages.items():
        if not deficits:
            continue
        needy = sorted(deficits, key=lambda n: (-deficits[n], n))[:3]
        owners = sorted(
            (n for n in by_room[room] if n not in deficits),
            key=lambda n: (-by_room[room][n], n))
        owners = owners[:max(0, 6-len(needy))]
        if not owners:
            continue
        group = frozenset(needy + owners)
        candidates.append(((-room_placed[room], -len(owners),
                            sum(deficits.values()), room), group))
    return [scope for _, scope in sorted(candidates)]


def rank_resource_neighbor_windows(data, appointments, room_caps=None):
    """Short patient/day neighborhoods centered on a room with unmet demand.

    The candidate patient must have an unmet procedure and an available day.
    Release the strongest competing *generated* room users in that window;
    immutable external/protected bookings are never among the released rows.
    """
    shortages, room_placed = _deficits(data, appointments, room_caps or {})
    procs = data["procedures"]
    start = date.fromisoformat(data["startDate"])
    open_weekdays = {row["weekday"] for row in data["settings"]["workWeek"]
                     if row["open"]}
    by_room_day = defaultdict(Counter)
    assigned = Counter((a["patientNumber"], a["procedureId"]) for a in appointments)
    series_days = {(a["patientNumber"], a["procedureId"], a["startAt"][:10])
                   for a in appointments}
    for a in appointments:
        d = (date.fromisoformat(a["startAt"][:10]) - start).days
        by_room_day[_room(procs[a["procedureId"]]), d][a["patientNumber"]] += 1
    ranked = []
    for plan in data["plans"]:
        n = plan["patientNumber"]
        offset = plan.get("startOffset", 0)
        for pid in plan["procedureIds"]:
            room = _room(procs[pid])
            if n not in shortages.get(room, {}) or (
                    plan["procedureCounts"][pid] <= assigned[n, pid]):
                continue
            for width in (3, 7):
                possibilities = []
                for d in range(offset, offset + plan["stayDays"]):
                    day = start + timedelta(days=d)
                    daystr = day.isoformat()
                    if (day.isoweekday() not in open_weekdays or
                            (data.get("absences") or {}).get(str(n), {}).get(daystr) or
                            (n, pid, daystr) in series_days):
                        continue
                    lo = max(offset, d - width // 2)
                    # Include nearby occupied resource days without releasing
                    # unrelated patient-days elsewhere in a long course.
                    users = Counter()
                    for k in range(lo, lo + width):
                        users.update(by_room_day[room, k])
                    owners = [owner for owner, count in
                              sorted(users.items(), key=lambda it: (-it[1], it[0]))
                              if owner != n][:3]
                    if not owners:
                        continue
                    scope = frozenset([n] + owners)
                    score = (sum(users.values()), users.get(n, 0))
                    possibilities.append(((-score[0], -score[1], lo), (scope, lo, width)))
                # Avoid spending all repair attempts on almost identical
                # overlapping windows of the same patient/room.
                used = []
                for _, candidate in sorted(possibilities):
                    _, lo, _ = candidate
                    if any(abs(lo - previous) < width for previous in used):
                        continue
                    ranked.append(((-room_placed[room], -len(candidate[0]),
                                    width, lo, room, n), candidate))
                    used.append(lo)
                    if len(used) == 2:
                        break
    unique, seen = [], set()
    for _, candidate in sorted(ranked, key=lambda item: item[0]):
        if candidate not in seen:
            seen.add(candidate)
            unique.append(candidate)
    return unique


def _date_scores(data, appointments, room_caps):
    start = date.fromisoformat(data["startDate"])
    by_room, _ = _deficits(data, appointments, room_caps)
    if not by_room:
        return Counter()
    procedures = data["procedures"]
    counts = Counter((r["patientNumber"], r["procedureId"]) for r in appointments)
    keys = {(r["patientNumber"], r["procedureId"], r["startAt"][:10])
            for r in appointments}
    scores = Counter()
    for plan in data["plans"]:
        patient = plan["patientNumber"]
        for pid in plan["procedureIds"]:
            if procedures[pid].get("isOptional"):
                continue
            missing = plan["procedureCounts"][pid] - counts[patient, pid]
            room = _room(procedures[pid])
            if missing <= 0 or patient not in by_room[room]:
                continue
            offset = plan.get("startOffset", 0)
            for d in range(offset, offset + plan["stayDays"]):
                day = (start + timedelta(days=d)).isoformat()
                if not (data.get("absences") or {}).get(str(patient), {}).get(day) and \
                        (patient, pid, day) not in keys:
                    scores[d] += missing
    return scores


def _patient_counts(appointments):
    return Counter(row["patientNumber"] for row in appointments)


def _no_fairness_regression(data, before, after):
    """Compare full-course patient coverage and exact worst completion.

    Unlike the default per-patient monotonicity guard, this permits one
    already-served patient to yield a session when the total increases and
    neither patient coverage nor the worst completed fraction decreases.
    Protected appointments remain in occupied and count toward both demand
    and completion. The Go caller still independently audits all rules.
    """
    plans = {p["patientNumber"]: p for p in data["plans"]}
    fixed = Counter()
    course = data.get("courseKey") or data["startDate"]
    for row in data.get("occupied") or []:
        n = row.get("patientNumber")
        pid = row.get("procedureId")
        if (n in plans and row.get("sourcePlanDate", "") in ("", course)
                and pid in plans[n]["procedureIds"]
                and not data["procedures"][pid].get("isOptional")):
            fixed[n] += 1

    def score(rows):
        generated = _patient_counts(rows)
        ratios = []
        covered = 0
        for n, p in plans.items():
            demand = sum(p["procedureCounts"][pid]
                         for pid in p["procedureIds"]
                         if not data["procedures"][pid].get("isOptional")) + fixed[n]
            if demand:
                count = generated[n] + fixed[n]
                covered += count > 0
                ratios.append(Fraction(count, demand))
        return covered, min(ratios) if ratios else Fraction(1)

    a, b = score(before), score(after)
    return b[0] >= a[0] and b[1] >= a[1]


def _solve_repair(scoped, release, seconds):
    """Set local CP-SAT options only during this one solve, then restore."""
    options = dict(CLINIC_CP_SEARCH_FULL_ONLY="0", CLINIC_CP_SEARCH_MAX_ONLY="1",
                   CLINIC_CP_SEARCH_ROOM_BOUNDS="0", CLINIC_CP_SEARCH_DATE_TIME="0",
                   CLINIC_CP_SEARCH_CACHED_ROOM_CAPS="",
                   CLINIC_CP_SEARCH_NEIGHBORHOOD="",
                   CLINIC_CP_SECONDS=str(seconds))
    previous = {key: os.environ.get(key) for key in options}
    try:
        os.environ.update(options)
        return repair_days(scoped, release)
    finally:
        for key, value in previous.items():
            if value is None:
                os.environ.pop(key, None)
            else:
                os.environ[key] = value


def repair(data, seconds):
    if not 0 < seconds <= 60:
        raise ValueError("invalid preview repair budget")
    started = time.monotonic()
    deadline = started + seconds
    wall_deadline = os.environ.get("CLINIC_CP_PREVIEW_REPAIR_DEADLINE_MS")
    if wall_deadline:
        deadline = min(deadline, started + int(wall_deadline) / 1000 - time.time())
    original = data.get("searchHint") or []
    if not original:
        raise ValueError("preview repair needs an incumbent")
    total = sum(plan["procedureCounts"][pid] for plan in data["plans"]
                for pid in plan["procedureIds"]
                if not data["procedures"][pid].get("isOptional"))
    caps = json.loads(os.environ.get("CLINIC_CP_SEARCH_CACHED_ROOM_CAPS") or "{}")
    best = list(original)
    tried = set()

    for attempt in range(8):
        remaining = deadline - time.monotonic()
        # In a 20-second preview the post-master budget can be well under
        # two seconds. Do not discard that time solely because it is <1s;
        # Go already maintains a separate deadline for independent auditing.
        if remaining < .35 or len(best) >= total:
            break
        candidates = []
        if os.environ.get("CLINIC_CP_PREVIEW_REPAIR_NEIGHBORS") == "1":
            candidates.extend(("room-days", scope)
                              for scope in rank_resource_neighbor_windows(data, best, caps))
            candidates.extend(("neighbors", scope)
                              for scope in rank_resource_neighbor_scopes(data, best, caps))
        candidates.extend(("patients", scope) for scope in rank_patient_scopes(data, best, caps))
        scores = _date_scores(data, best, caps)
        width = 3 if attempt % 3 != 2 else 7
        windows = sorted((d for d in scores),
                         key=lambda d: (-sum(scores[i] for i in range(d, d + width)), d))
        candidates.extend(("dates", (d, width)) for d in windows)
        kind, scope = next(((kind, scope) for kind, scope in candidates
                            if (kind, tuple(sorted(scope)) if kind in ("patients", "neighbors") else scope)
                            not in tried), (None, None))
        if kind is None:
            break
        key = (kind, tuple(sorted(scope)) if kind in ("patients", "neighbors") else scope)
        tried.add(key)
        model_seconds = min(1.25, max(.1, remaining - .20))
        scoped = dict(data, searchHint=best)
        try:
            if kind in ("patients", "neighbors"):
                candidate = _solve_repair(
                    scoped, lambda patient, day: patient in scope, model_seconds)
            elif kind == "room-days":
                patients, lo, width = scope
                candidate = _solve_repair(
                    scoped, lambda patient, day: patient in patients and
                    lo <= day < lo + width, model_seconds)
            else:
                lo, width = scope
                candidate = _solve_repair(
                    scoped, lambda patient, day: lo <= day < lo + width, model_seconds)
        except RuntimeError:
            continue
        # Default: every patient keeps their prior sessions. Optional
        # neighbor trial: allow strictly larger count with a transfer only
        # when actual patient coverage and exact worst ratio are preserved.
        # Never weaken clinical constraints; Go audits the complete result.
        if candidate["scheduledCount"] > len(best):
            before = _patient_counts(best)
            after = _patient_counts(candidate["appointments"])
            if (all(after[p] >= count for p, count in before.items()) or
                    (os.environ.get("CLINIC_CP_PREVIEW_REPAIR_NEIGHBORS") == "1"
                     and _no_fairness_regression(data, best, candidate["appointments"]))):
                best = candidate["appointments"]
    return dict(appointments=best, scheduledCount=len(best),
                unscheduledCount=total - len(best),
                optimizerStatus="IMPROVED" if len(best) > len(original) else "RETAINED",
                searchPhase="preview-window", solveSeconds=time.monotonic() - started)


if __name__ == "__main__":
    json.dump(repair(json.load(sys.stdin), float(os.environ.get("CLINIC_CP_SECONDS", "5"))), sys.stdout)
    print()
