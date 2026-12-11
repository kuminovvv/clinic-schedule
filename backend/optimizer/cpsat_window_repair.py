"""Optimize a calendar window, retaining all sessions outside it.

The input is the current course and an independently audited incumbent.
CP-SAT sees only the released dates; frozen sessions still count against demand,
rolling frequency and minimum spacing. The caller audits the reconstructed
schedule, including the frozen sessions.
"""
import copy
from datetime import date, timedelta
from datetime import datetime

from cpsat_compact import solve


def repair(data, first, width):
    if first < 0 or width <= 0:
        raise ValueError("invalid repair window")
    return repair_days(data, lambda n, d: first <= d < first + width)


def repair_days(data, release):
    """Release whole patient-days, possibly disjoint in the calendar.

    Only *generated* sessions are released. Independently protected
    same-course sessions remain immutable occupied slots, including on a
    released day. Linked protected prerequisites are deliberately excluded
    until their matching is modeled and independently checked.
    """
    start = date.fromisoformat(data["startDate"])
    course = data.get("courseKey") or data["startDate"]
    original = data.get("searchHint") or []
    if not original:
        raise ValueError("window repair requires a validated incumbent")
    scoped = copy.deepcopy(data)
    plans = {p["patientNumber"]: p for p in scoped["plans"]}
    occupied = scoped.get("occupied") or []
    # Explicit protected slots remain in occupied and are NOT added to the
    # generated candidate or subtracted from residual prescription counts.
    # The input plans must already represent the residual generated demand,
    # as in the Go preview payload. Unknown/ambiguous same-course slots fail
    # closed; the Go validator must audit the reconstructed complete course.
    for slot in occupied:
        n = slot.get("patientNumber")
        if n not in plans or slot.get("sourcePlanDate") not in ("", course):
            continue
        pid = slot.get("procedureId")
        proc = scoped["procedures"].get(pid)
        if slot.get("sourcePlanDate") != course or not proc:
            raise ValueError("ambiguous or unknown protected appointment")
        if (not slot.get("room") or
                slot["room"].strip().casefold() !=
                (proc.get("room") or "").strip().casefold()):
            raise ValueError("protected appointment has a different room")
        a, z = datetime.fromisoformat(slot["startAt"]), datetime.fromisoformat(slot["endAt"])
        if (a.date() != z.date() or not a < z or
                z-a != timedelta(minutes=proc["durationMinutes"] +
                                 proc.get("preparationMinutes", 0))):
            raise ValueError("invalid protected appointment interval")
        p = plans[n]
        choices = {target: {prep} for target, prep in
                   (p.get("procedurePrerequisites") or {}).items()}
        for target, alternatives in (p.get("procedurePrerequisiteAlternatives") or {}).items():
            choices.setdefault(target, set()).update(alternatives)
        if pid in choices or any(pid in preps for preps in choices.values()):
            raise ValueError("linked protected appointments are not supported")
    scoped["occupied"] = occupied
    frozen, released = [], []
    for row in original:
        n, pid = row["patientNumber"], row["procedureId"]
        offset = (date.fromisoformat(row["startAt"][:10]) - start).days
        if release(n, offset):
            released.append(row)
            continue
        plan = plans[n]
        plan["procedureCounts"][pid] -= 1
        if plan["procedureCounts"][pid] < 0:
            raise ValueError("incumbent exceeds prescription")
        frozen.append(row)
        occupied.append(dict(row, room=scoped["procedures"][pid].get("room", ""),
                             sourcePlanDate=course))
    # Keep original stay offsets and date boundaries. All dates outside
    # the released window are unavailable to new appointments.
    absences = scoped.get("absences") or {}
    scoped["absences"] = absences
    for n, plan in plans.items():
        unavailable = absences.setdefault(str(n), {})
        offset = plan.get("startOffset", 0)
        for d in range(offset, offset + plan["stayDays"]):
            if not release(n, d):
                unavailable[(start + timedelta(days=d)).isoformat()] = True
    scoped["searchHint"] = released
    # The compact model counts frozen same-course dates in its rolling
    # constraints. Room-only relaxation bounds are not needed in restricted search.
    result = solve(scoped)
    candidate = result["appointments"] + frozen
    candidate.sort(key=lambda r: (r["startAt"], r["patientNumber"], r["procedureId"]))
    total = sum(p["procedureCounts"][pid] for p in data["plans"] for pid in p["procedureIds"])
    result.update(appointments=candidate, scheduledCount=len(candidate),
                  unscheduledCount=total-len(candidate), searchPhase="window-repair",
                  frozenDates=len(frozen), frozenStarts=len(frozen),
                  # A local optimum is never a global cardinality bound.
                  bestObjectiveBound=0)
    return result
