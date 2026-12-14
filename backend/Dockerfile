FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY migrations ./migrations
RUN CGO_ENABLED=0 go build -tags timetzdata -trimpath -ldflags="-s -w" -o /out/clinic-api ./cmd/api

FROM python:3.11-slim-bookworm
WORKDIR /app
COPY optimizer/requirements.txt ./requirements.txt
RUN pip install --no-cache-dir -r requirements.txt && python3 -m pip check && groupadd --system app && useradd --system --gid app app
COPY --from=build /out/clinic-api ./clinic-api
COPY migrations ./migrations
COPY optimizer/cpsat_compact.py optimizer/cpsat_course.py optimizer/cpsat_date_time.py \
     optimizer/cpsat_patient_bound.py optimizer/cpsat_room_bound.py \
     optimizer/cpsat_window_repair.py optimizer/cpsat_preview_repair.py \
     optimizer/cpsat_fairness.py optimizer/cpsat_validation.py ./optimizer/
ENV CLINIC_OPTIMIZER_PYTHON=python3 \
    CLINIC_OPTIMIZER_SCRIPT=/app/optimizer/cpsat_compact.py \
    PYTHONDONTWRITEBYTECODE=1 \
    OPENBLAS_NUM_THREADS=1 \
    OMP_NUM_THREADS=1
USER app
EXPOSE 8080
ENTRYPOINT ["./clinic-api"]
