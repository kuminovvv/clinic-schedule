#!/usr/bin/env bash
# Run the full synthetic preview/apply regression using the packaged Go/Python
# executable. Only temporary resources on an isolated network are used.
set -Eeuo pipefail
image=${1:?Pass the locally built production backend image}
root=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
prefix="clinic-hybrid-full-$$-$RANDOM"
network="$prefix-net"
db="$prefix-db"
bin="$prefix-bin"
cleanup() {
  docker rm -fv "$db" >/dev/null 2>&1 || true
  docker network rm "$network" >/dev/null 2>&1 || true
  docker volume rm "$bin" >/dev/null 2>&1 || true
}
trap cleanup EXIT
docker volume create "$bin" >/dev/null
docker run --rm -v "$root/backend:/src:ro" -v "$bin:/out" -w /src \
  -e CGO_ENABLED=0 golang:1.25-alpine go test -c -o /out/api.test ./cmd/api
docker network create --internal "$network" >/dev/null
docker run -d --name "$db" --network "$network" --network-alias clinic-cpsat-unit-db \
  -e POSTGRES_USER=clinic_test -e POSTGRES_PASSWORD=test_only_password \
  -e POSTGRES_DB=clinic_cpsat_preview postgres:17-alpine >/dev/null
for ((i=0;i<40;i++)); do
  if docker exec "$db" pg_isready -h 127.0.0.1 -U clinic_test -d clinic_cpsat_preview >/dev/null 2>&1; then break; fi
  sleep 1
done
docker exec "$db" pg_isready -h 127.0.0.1 -U clinic_test -d clinic_cpsat_preview >/dev/null
docker run --rm --network "$network" --cpus=4 --memory=1g --memory-swap=1g \
  --cap-drop ALL --security-opt no-new-privileges --init \
  -v "$root/backend:/src:ro" -v "$bin:/out:ro" -w /src/cmd/api \
  -e CLINIC_TEST_DATABASE_URL=postgres://clinic_test:test_only_password@clinic-cpsat-unit-db:5432/clinic_cpsat_preview?sslmode=disable \
  -e CLINIC_TEST_PRODUCTION_BINARY=1 -e TZ=Asia/Omsk \
  --entrypoint sh "$image" -c '/out/api.test -test.run=^TestProductionHybridBinaryHTTP$ -test.v -test.count=1; status=$?; if [ -r /sys/fs/cgroup/memory.peak ]; then cat /sys/fs/cgroup/memory.peak; cat /sys/fs/cgroup/memory.events; fi; exit "$status"'
