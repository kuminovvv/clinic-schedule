#!/usr/bin/env bash
# Opt-in local capacity exercise. Uses existing candidate images and only a
# synthetic fixture, a new private network, and disposable containers/volumes.
# Never run on the VPS or against the production Docker context.
set -Eeuo pipefail
backend_image=${1:?Pass local backend image}
frontend_image=${2:?Pass local frontend image}
root=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && (pwd -W 2>/dev/null || pwd))
prefix="clinic-capacity-$$-$RANDOM"
net="$prefix-net"
db="$prefix-db"
api="$prefix-api"
front="$prefix-front"
proxy="$prefix-proxy"
work=$(mktemp -d)
cleanup() {
  docker rm -fv "$proxy" "$front" "$api" "$db" >/dev/null 2>&1 || true
  docker network rm "$net" >/dev/null 2>&1 || true
  rm -f "$work/preview.log" "$work/stats.log"
  rmdir "$work" || true
}
trap cleanup EXIT
docker network create --internal "$net" >/dev/null
docker run -d --name "$db" --network "$net" --network-alias db --cpus=.5 --memory=192m --memory-swap=192m --shm-size=128m \
  -e POSTGRES_USER=clinic_test -e POSTGRES_PASSWORD=capacity_only -e POSTGRES_DB=clinic_capacity postgres:17-alpine >/dev/null
for ((i=0;i<40;i++)); do
  if docker exec "$db" pg_isready -h 127.0.0.1 -U clinic_test -d clinic_capacity >/dev/null 2>&1; then break; fi
  sleep 1
done
docker exec "$db" pg_isready -h 127.0.0.1 -U clinic_test -d clinic_capacity >/dev/null
start_api() {
  docker run -d --name "$api" --network "$net" --network-alias backend --init --cpus=3 --memory=768m --memory-swap=768m \
    -e DATABASE_URL=postgres://clinic_test:capacity_only@db:5432/clinic_capacity?sslmode=disable \
    -e CLINIC_SCHEDULE_OPTIMIZER=adaptive-cp-sat -e CLINIC_TIMEZONE=Asia/Omsk -e TZ=Asia/Omsk -e LISTEN_ADDR=0.0.0.0:8080 \
    -v "$root/backend/optimizer/bounded50_reference_v2/inputs/bounded50-error-12.json:/fixture.json:ro" "$backend_image" >/dev/null
  for ((i=0;i<40;i++)); do
    if docker exec "$api" python3 -c "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8080/healthz',timeout=2).close()" >/dev/null 2>&1; then return; fi
    sleep 1
  done
  docker logs "$api"; return 1
}
start_front() {
  docker run -d --name "$front" --network "$net" --network-alias frontend --cpus=.4 --memory=192m --memory-swap=192m \
    -e NODE_ENV=production -e PORT=3000 -e HOSTNAME=0.0.0.0 -e BACKEND_INTERNAL_URL=http://backend:8080 "$frontend_image" >/dev/null
  for ((i=0;i<40;i++)); do
    if docker exec "$front" node -e "fetch('http://127.0.0.1:3000/schedule').then(r=>process.exit(r.ok?0:1)).catch(()=>process.exit(1))" >/dev/null 2>&1; then return; fi
    sleep 1
  done
  docker logs "$front"; return 1
}
start_api
start_front
hash=$(docker run --rm --network none caddy:2.10-alpine caddy hash-password --plaintext capacity-only)
docker run -d --name "$proxy" --network "$net" --network-alias proxy --cpus=.1 --memory=64m --memory-swap=64m \
  -e APP_DOMAIN=http://proxy -e ACME_EMAIL=capacity@example.invalid -e BASIC_AUTH_USER=capacity -e "BASIC_AUTH_HASH=$hash" \
  -v "$root/deploy/Caddyfile:/etc/caddy/Caddyfile:ro" --entrypoint sh caddy:2.10-alpine \
  -c 'touch /etc/caddy/basic-auth-users.caddy; exec caddy run --config /etc/caddy/Caddyfile --adapter caddyfile' >/dev/null

# Seed only the isolated DB via public API; no solver certificates are loaded.
docker exec -i "$api" python3 - <<'PY'
import json, urllib.request, urllib.error
d=json.load(open('/fixture.json'))
def req(method,path,body=None,headers=None):
    r=urllib.request.Request('http://127.0.0.1:8080'+path,method=method,data=json.dumps(body).encode() if body is not None else None,headers={'Content-Type':'application/json',**(headers or {})})
    try:
        with urllib.request.urlopen(r,timeout=15) as res:
            raw=res.read(); return (json.loads(raw) if raw else None),res.headers
    except urllib.error.HTTPError as e:
        raise RuntimeError(f'{path}: {e.code} {e.read().decode()}') from e
procs=list(d['procedures'].values())
for p in procs: p.setdefault('defaultSessionCount',1)
_,h=req('GET','/v1/procedures'); req('PUT','/v1/procedures',procs,{'If-Match':h['ETag']})
cfg=d['settings']; cfg.update(displayStartHour=8,displayEndHour=18); req('PUT','/v1/calendar-settings',cfg)
for p in d['plans']:
    alternatives=p.get('procedurePrerequisiteAlternatives',{})
    for target,choices in list(alternatives.items()):
        choices=[x for x in choices if p['procedureCounts'].get(x,0)>0]
        assert choices
        if len(choices)==1:
            p.setdefault('procedurePrerequisites',{})[target]=choices[0]; del alternatives[target]
        else: alternatives[target]=choices
plan,_=req('PUT','/v1/day-plans',{'date':d['startDate'],'plans':d['plans']})
print('Synthetic plan seeded',len(d['plans']))
PY
# Preserve fixture occupancy and absences using the dedicated database only.
docker exec "$api" python3 -c 'import json; d=json.load(open("/fixture.json")); q=lambda s:"\x27"+str(s).replace("\x27","\x27\x27")+"\x27"; print("BEGIN;"); [print("INSERT INTO appointments(id,title,start_at,end_at,color,status,patient_number,room) VALUES("+",".join([q("cap-external-"+str(i)),q("Synthetic occupancy"),q(a["startAt"]),q(a["endAt"]),q("blue"),q("scheduled"),str(a["patientNumber"]),q(a["room"])])+");") for i,a in enumerate(d["occupied"])]; [print("INSERT INTO patient_absences(schedule_date,patient_number,from_date,to_date,reason) VALUES("+",".join([q(d["startDate"]),str(n),q(date),q(date),q("other")])+");") for n,dates in d["absences"].items() for date,absent in dates.items() if absent]; print("COMMIT;")' \
  | docker exec -i "$db" psql -Xq -v ON_ERROR_STOP=1 -U clinic_test -d clinic_capacity

# Preview through the real Caddy/Next/Go chain while page and health requests
# continue and the database is backed up. All four services together have
# 1216 MiB and 4 CPU of hard quotas (no swap). This is a conservative container
# envelope, not a whole-host VM or a production traffic simulation.
docker exec -i "$api" python3 -u - > "$work/preview.log" 2>&1 <<'PY' &
import base64, concurrent.futures, json, time, urllib.request
auth='Basic '+base64.b64encode(b'capacity:capacity-only').decode()
def req(path,body=None):
    t=time.monotonic()
    r=urllib.request.Request('http://proxy'+path,data=json.dumps(body).encode() if body else None,headers={'Authorization':auth,'Content-Type':'application/json'})
    with urllib.request.urlopen(r,timeout=30) as response:
        raw=response.read(); return response.status,raw,time.monotonic()-t
fixture=json.load(open('/fixture.json'))
assert req('/schedule')[0]==200
print('CAPACITY_PREVIEW_START',flush=True)
with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
    future=pool.submit(req,'/api/backend/v1/schedules/generate',{'date':fixture['startDate'],'preview':True})
    latencies=[]
    while not future.done():
        for path in ['/schedule','/api/backend/healthz']:
            status,_,elapsed=req(path); assert status in (200,204); latencies.append(elapsed)
        time.sleep(.3)
    status,raw,elapsed=future.result(); p=json.loads(raw)
    assert status==200 and p['optimizerMode']=='adaptive-cp-sat' and p['optimizerOutcome']=='cp-sat-evaluated'
    assert p['scheduledCount']+p['unscheduledCount']==789 and latencies
    print(f'PREVIEW_HTTP={status} SECONDS={elapsed:.3f} PLACED={p["scheduledCount"]} MISSING={p["unscheduledCount"]} MAX_OTHER_HTTP_SECONDS={max(latencies,default=0):.3f} OTHER_REQUESTS={len(latencies)}')
PY
preview_pid=$!
for ((i=0;i<40;i++)); do
  if grep -q CAPACITY_PREVIEW_START "$work/preview.log"; then break; fi
  if ! kill -0 "$preview_pid" 2>/dev/null; then cat "$work/preview.log"; wait "$preview_pid"; exit 1; fi
  sleep .25
done
grep -q CAPACITY_PREVIEW_START "$work/preview.log"
backup() {
  docker exec "$db" sh -ec 'pg_dump -U clinic_test -d clinic_capacity --no-owner --no-acl > /tmp/capacity.sql; test -s /tmp/capacity.sql; gzip -9 -c /tmp/capacity.sql > /tmp/capacity.sql.gz; gzip -t /tmp/capacity.sql.gz; wc -c /tmp/capacity.sql /tmp/capacity.sql.gz; rm /tmp/capacity.sql'
}
backup & backup_pid=$!
while kill -0 "$preview_pid" 2>/dev/null; do
  docker stats --no-stream --format '{{.Name}} {{.CPUPerc}} {{.MemUsage}}' "$api" "$db" "$front" "$proxy" >> "$work/stats.log"
done
wait "$backup_pid"
wait "$preview_pid" || { cat "$work/preview.log"; exit 1; }
cat "$work/preview.log" "$work/stats.log"
for c in "$api" "$db" "$front" "$proxy"; do
  echo "RESOURCE $c"
  docker exec "$c" sh -c 'cat /sys/fs/cgroup/memory.peak; cat /sys/fs/cgroup/memory.events'
  docker exec "$c" sh -ec 'awk '\''$1=="oom" || $1=="oom_kill" {if ($2!=0) exit 1}'\'' /sys/fs/cgroup/memory.events'
  oom=$(docker inspect --format '{{.State.OOMKilled}}' "$c")
  echo "OOMKilled=$oom"
  [[ "$oom" == false ]]
done
# Match the deployment downtime sequence: stop both writers, backup, validate
# restoration into a separate disposable database, recreate both app containers.
docker rm -fv "$front" "$api" >/dev/null
backup
docker exec "$db" sh -ec 'createdb -U clinic_test clinic_capacity_restore; gzip -dc /tmp/capacity.sql.gz > /tmp/capacity-restore.sql; psql -Xq -v ON_ERROR_STOP=1 -U clinic_test -d clinic_capacity_restore -f /tmp/capacity-restore.sql; query="SELECT (SELECT count(*) FROM appointments),(SELECT count(*) FROM day_plan_patients)"; original=$(psql -XAt -U clinic_test -d clinic_capacity -c "$query"); restored=$(psql -XAt -U clinic_test -d clinic_capacity_restore -c "$query"); printf "%s\n%s\n" "$original" "$restored"; test "$original" = "78|21"; test "$original" = "$restored"; rm /tmp/capacity-restore.sql /tmp/capacity.sql.gz'
start_api
start_front
docker exec "$api" python3 -c 'import urllib.request,base64; r=urllib.request.Request("http://proxy/api/backend/healthz",headers={"Authorization":"Basic "+base64.b64encode(b"capacity:capacity-only").decode()}); status=urllib.request.urlopen(r,timeout=10).status; print("RECREATED_STACK_HEALTH",status); assert status==204'
echo 'VPS capacity exercise PASS'
