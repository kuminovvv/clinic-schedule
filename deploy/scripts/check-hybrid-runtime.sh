#!/usr/bin/env bash
# Real production image, real HTTP and a disposable, isolated PostgreSQL.
# Never attach to the live compose network or publish any ports.
set -Eeuo pipefail
image=${1:?Pass the locally built backend image}
prefix="clinic-hybrid-smoke-$$-$RANDOM"
network="$prefix-net"
db="$prefix-db"
api="$prefix-api"
cleanup() {
  docker rm -fv "$api" "$db" >/dev/null 2>&1 || true
  docker network rm "$network" >/dev/null 2>&1 || true
}
trap cleanup EXIT
docker network create --internal "$network" >/dev/null
docker run -d --name "$db" --network "$network" --network-alias db \
  -e POSTGRES_DB=clinic_hybrid_smoke -e POSTGRES_USER=clinic_test -e POSTGRES_PASSWORD=test_only_password postgres:17-alpine >/dev/null
for ((i=0;i<40;i++)); do
  if docker exec "$db" pg_isready -h 127.0.0.1 -U clinic_test -d clinic_hybrid_smoke >/dev/null 2>&1; then break; fi
  sleep 1
done
docker exec "$db" pg_isready -h 127.0.0.1 -U clinic_test -d clinic_hybrid_smoke >/dev/null
docker run -d --name "$api" --network "$network" --init --cpus=4 --memory=1g --memory-swap=1g \
  --cap-drop ALL --security-opt no-new-privileges \
  -e DATABASE_URL=postgres://clinic_test:test_only_password@db:5432/clinic_hybrid_smoke?sslmode=disable \
  -e LISTEN_ADDR=0.0.0.0:8080 -e CLINIC_TIMEZONE=Asia/Omsk \
  -e CLINIC_SCHEDULE_OPTIMIZER=adaptive-cp-sat "$image" >/dev/null
for ((i=0;i<40;i++)); do
  if docker exec "$api" python3 -c "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8080/healthz',timeout=2).close()" >/dev/null 2>&1; then break; fi
  if [[ $(docker inspect --format '{{.State.Running}}' "$api") != true ]]; then docker logs "$api"; exit 1; fi
  sleep 1
done
docker exec -i "$api" python3 - <<'PY'
import json
import time
import urllib.request
import urllib.error
from pathlib import Path
import ortools

assert ortools.__version__ == '9.15.6755'
assert Path('/app/migrations').is_dir()
assert not list(Path('/app/optimizer').glob('test_*'))

def request(method, path, body=None, expected=200, headers=None):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request('http://127.0.0.1:8080' + path, data=data, method=method,
                                 headers={'Content-Type': 'application/json', **(headers or {})})
    try:
        response = urllib.request.urlopen(req, timeout=30)
    except urllib.error.HTTPError as exc:
        response = exc
    with response:
        raw = response.read()
        assert response.status == expected, (path, response.status, raw)
        return json.loads(raw) if raw else None, response.headers

request('GET', '/healthz', expected=204)
_, headers = request('GET', '/v1/procedures')
request('PUT', '/v1/procedures', [dict(id='smoke-treatment', name='Synthetic procedure', durationMinutes=30,
        preparationMinutes=0, minIntervalDays=1, defaultWeeklyCount=7, defaultSessionCount=2, room='smoke-room')],
        headers={'If-Match': headers['ETag']})
plan, _ = request('POST', '/v1/day-plans', dict(date='2099-08-03', name='Synthetic hybrid smoke'), expected=201)
plan['plans'] = [dict(patientNumber=71, severity='medium', stayDays=5, arrivalDate='2099-08-03',
                      departureDate='2099-08-07', procedureIds=['smoke-treatment'], procedureCounts={'smoke-treatment': 1})]
path = '/v1/day-plans/' + plan['planId']
plan, _ = request('PUT', path, plan)
scope = dict(planId=plan['planId'])
calendar = '/v1/appointments?from=2099-08-03&to=2099-08-08'

def preview_apply(operation, count):
    endpoint = '/v1/schedules/' + operation
    before, _ = request('GET', calendar)
    start = time.monotonic()
    preview, _ = request('POST', endpoint, dict(**scope, preview=True))
    assert preview['optimizerMode'] == 'adaptive-cp-sat' and preview['unscheduledCount'] == 0
    assert preview['addedCount'] == count and preview['removedCount'] == 0
    assert request('GET', calendar)[0] == before
    confirmation = dict(**scope, snapshotToken=preview['snapshotToken'], preserveAppointmentIds=preview['preserveAppointmentIds'])
    applied, _ = request('POST', endpoint, confirmation)
    assert applied['appointments'] == preview['appointments']
    rows, _ = request('GET', calendar)
    by_id = {row['id']: row for row in rows}
    for row in before:
        assert by_id[row['id']] == row
    for row in preview['appointments']:
        for key in ('id', 'startAt', 'endAt', 'sourcePlanId', 'sourceCourseId'):
            assert by_id[row['id']][key] == row[key]
    request('POST', endpoint, confirmation, expected=409)
    print(f'HTTP {operation}: exact confirmed appointments={count}, elapsed={time.monotonic()-start:.3f}s')

preview_apply('generate', 1)
plan['plans'][0]['procedureCounts']['smoke-treatment'] = 2
plan, _ = request('PUT', path, plan)
preview_apply('supplement', 1)
print('Production hybrid HTTP smoke PASS; OR-Tools', ortools.__version__)
PY
docker exec "$api" sh -c 'if [ -r /sys/fs/cgroup/memory.peak ]; then echo memory_peak_bytes; cat /sys/fs/cgroup/memory.peak; cat /sys/fs/cgroup/memory.events; fi'

# An operator can deliberately return to Fast Go without changing the database
# or relying on the Python executable. Do not silently fall back from hybrid.
docker rm -fv "$api" >/dev/null
docker run -d --name "$api" --network "$network" --init --cpus=4 --memory=1g --memory-swap=1g \
  --cap-drop ALL --security-opt no-new-privileges \
  -e DATABASE_URL=postgres://clinic_test:test_only_password@db:5432/clinic_hybrid_smoke?sslmode=disable \
  -e LISTEN_ADDR=0.0.0.0:8080 -e CLINIC_TIMEZONE=Asia/Omsk \
  -e CLINIC_SCHEDULE_OPTIMIZER=fast -e CLINIC_OPTIMIZER_PYTHON=/not-present "$image" >/dev/null
for ((i=0;i<40;i++)); do
  if docker exec "$api" python3 -c "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8080/healthz',timeout=2).close()" >/dev/null 2>&1; then break; fi
  if [[ $(docker inspect --format '{{.State.Running}}' "$api") != true ]]; then docker logs "$api"; exit 1; fi
  sleep 1
done
docker exec -i "$api" python3 - <<'PY'
import json
import urllib.request

base = 'http://127.0.0.1:8080'
calendar = '/v1/appointments?from=2099-08-03&to=2099-08-08'
def request(path, body=None):
    req = urllib.request.Request(base + path, data=json.dumps(body).encode() if body is not None else None,
                                 headers={'Content-Type': 'application/json'})
    with urllib.request.urlopen(req, timeout=30) as response:
        return json.load(response)

before = request(calendar)
assert len(before) == 2
preview = request('/v1/schedules/supplement', dict(planId=before[0]['sourcePlanId'], preview=True))
assert preview['optimizerMode'] == 'fast' and preview['unscheduledCount'] == 0
assert preview['addedCount'] == 0 and preview['preservedCount'] == 2 and preview['removedCount'] == 0
assert request(calendar) == before
print('Explicit Fast Go switch PASS; existing appointments unchanged')
PY
