"""Shared input validation and time-grid helpers for CP-SAT modules.

This module contains no solver model, benchmark runner, fixtures or CLI.
"""
from __future__ import annotations

from collections import defaultdict
from datetime import date, datetime, timedelta


STEP = 10  # Application default for callers that do not persist a time step.
STAMP = "%Y-%m-%dT%H:%M"


def require(condition, reason):
    if not condition:
        raise ValueError("grid-exact input: " + reason)


def clock(value):
    h, m = map(int, value.split(":"))
    require(0 <= h <= 24 and 0 <= m < 60 and h * 60 + m <= 1440,
            "invalid work clock")
    return h * 60 + m


def workday_origins(data):
    """Return each weekday's opening minute, the origin of the Go time grid."""
    return {w["weekday"]: clock(w["start"]) for w in data["settings"]["workWeek"]}


def validated_input(data, step=None, workday_relative_grid=False):
    """Reject inputs outside the proof's deliberately restricted semantics."""
    start = date.fromisoformat(data["startDate"])
    course = data.get("courseKey") or data["startDate"]
    require(not data.get("searchHint"), "no incumbent restriction or hint")
    cfg = data["settings"]
    step = step or cfg.get("timeStepMinutes") or STEP
    require(type(step) is int and 1 <= step <= 120, "valid configured time step required")
    week = cfg["workWeek"]
    require(len(week) == 7 and {w["weekday"] for w in week} == set(range(1, 8)),
            "explicit seven-day work week required")
    origins = workday_origins(data)
    work = {}
    for w in week:
        wd = w["weekday"]
        begin, end = clock(w["start"]), clock(w["end"])
        blocks = sorted((clock(b["start"]), clock(b["end"])) for b in w.get("breaks") or [])
        require(begin < end, "valid work window required")
        origin = begin if workday_relative_grid else 0
        cursor = begin
        segments = []
        for lo, hi in blocks:
            require(begin <= lo < hi <= end and lo >= cursor,
                    "breaks must be valid and non-overlapping")
            if w["open"] and cursor < lo:
                segments.append(((cursor - origin + step - 1) // step, (lo - origin) // step))
            cursor = hi
        if w["open"] and cursor < end:
            segments.append(((cursor - origin + step - 1) // step, (end - origin) // step))
        work[wd] = segments if w["open"] else []

    plans = data["plans"]
    procedures = data["procedures"]
    patients = {p["patientNumber"] for p in plans}
    require(len(patients) == len(plans) and all(n > 0 for n in patients),
            "unique positive patient numbers required")
    # Use exact raw room names. The Go harness verifies raw equality against
    # strings.EqualFold/TrimSpace on every catalog and occupied room pair.
    # Also reject collisions under Python's casefold in this independent model.
    rooms = set()
    durations = {}
    for pid, p in procedures.items():
        room = p.get("room", "") or ""
        require(room.strip() == room, "room names must be canonical")
        if room:
            rooms.add(room)
        duration = p["durationMinutes"] + p.get("preparationMinutes", 0)
        require(not p.get("isOptional") and 0 < duration <= 420 and duration % step == 0,
                "positive mandatory combined duration divisible by step required")
        require(1 <= p["minIntervalDays"] <= 365 and 1 <= p["defaultWeeklyCount"] <= 7,
                "explicit valid spacing and weekly limit required")
        durations[pid] = duration // step
    require(len({r.casefold() for r in rooms}) == len(rooms), "room normalization collision")

    horizon = 0
    demand = 0
    for plan in plans:
        n = plan["patientNumber"]
        offset, stay = plan.get("startOffset", 0), plan["stayDays"]
        require(0 <= offset and 1 <= stay <= 365, "invalid stay")
        horizon = max(horizon, offset + stay)
        require(plan["arrivalDate"] == (start + timedelta(days=offset)).isoformat()
                and plan["departureDate"] == (start + timedelta(days=offset + stay - 1)).isoformat(),
                "stay dates must agree with offsets")
        require(plan["severity"] in ("high", "medium", "low"), "unexpected severity")
        ids = plan["procedureIds"]
        counts = plan["procedureCounts"]
        require(len(set(ids)) == len(ids) and set(ids) == set(counts)
                and set(ids) <= procedures.keys(), "explicit requested series required")
        require(all(1 <= counts[pid] <= 365 for pid in ids), "positive session counts required")
        demand += sum(counts.values())
        require(not plan.get("procedurePrerequisiteOverrides")
                and not plan.get("procedurePrerequisiteAlternatives"), "unsupported prerequisite form")
        prep_counts = defaultdict(int)
        for target, prep in (plan.get("procedurePrerequisites") or {}).items():
            require(plan["severity"] == "high" and target in ids and prep in ids
                    and not procedures[target]["isRelaxing"] and procedures[prep]["isRelaxing"],
                    "prerequisites must be selected distinct relaxing preparations")
            prep_counts[prep] += counts[target]
        require(all(counts[prep] >= required for prep, required in prep_counts.items()),
                "insufficient prescribed preparation count")
    require(0 < demand <= 3000 and horizon <= 365, "course limits")
    days = [start + timedelta(days=d) for d in range(horizon)]
    absences = data.get("absences") or {}
    require(set(absences) <= {str(n) for n in patients}, "unknown absent patient")
    for plan in plans:
        offset = plan.get("startOffset", 0)
        valid_dates = {d.isoformat() for d in days[offset:offset + plan["stayDays"]]}
        require(all(day in valid_dates and value is True
                    for day, value in absences.get(str(plan["patientNumber"]), {}).items()),
                "invalid absence")

    # Fixed appointments from this course are excluded by the caller. External
    # occupancy remains immutable and is applied to its room or globally.
    busy = defaultdict(list)
    for row in data.get("occupied") or []:
        require(row.get("patientNumber") not in patients and row.get("sourcePlanDate") != course,
                "same-course occupancy must be represented as a fixed appointment")
        room = row.get("room", "") or ""
        patient = row.get("patientNumber")
        # Go treats an appointment without a patient as a global closure,
        # regardless of whether the record also names a room.
        if patient is None:
            busy_room = ""
        elif room and room in rooms:
            busy_room = room
        else:
            continue
        a, z = datetime.fromisoformat(row["startAt"]), datetime.fromisoformat(row["endAt"])
        require(a.tzinfo is None and z.tzinfo is None and a.second == a.microsecond == z.second == z.microsecond == 0
                and a.date() == z.date() and a < z, "single-day minute occupancy required")
        d = (a.date() - start).days
        require(0 <= d < horizon, "occupancy outside course")
        origin = origins[days[d].isoweekday()] if workday_relative_grid else 0
        lo, hi = a.hour * 60 + a.minute - origin, z.hour * 60 + z.minute - origin
        # Keep endpoints in workday-relative minutes, so even an off-grid
        # closure is not rounded when excluding exact grid start options.
        busy[busy_room, d].append((lo, hi))
    return days, work, durations, busy, absences, demand
