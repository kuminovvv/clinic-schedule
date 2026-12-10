# Shadow preflight: SQL SELECT-only role (2026-12-06)

**Verdict:** Synthetic least-privilege preview PASS twice; **production
remains NO-GO**. No real patient data or working clinic database was
accessed, and no production setting was changed.

## What this test establishes

The new opt-in `TestCandidatePreviewSelectOnlyDatabase` runs on the
disposable PostgreSQL instance from `benchmark_candidate_http.ps1
-SelectOnly`. It first creates a unique temporary schema with the
existing isolated test migrations and a synthetic linked/protected case.
It then creates an independently authenticated PostgreSQL login with
`NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION`, grants
only `USAGE` on that schema and `SELECT` on its tables, and connects to
the preview API *as that role* (not as the fixture superuser).

The test confirms:

- PostgreSQL denies `INSERT`, `UPDATE`, `DELETE` and `CREATE TABLE`
  with SQLSTATE **42501**. The negative queries deliberately do **not**
  rely on `default_transaction_read_only`: the role's privileges alone
  must reject changes.
- The in-process HTTP `server.routes()` preview-only router does not
  register write routes and rejects `preview=false` with HTTP 403.
- `preview=true` succeeds through the regular HTTP route using the
  restricted DB login; **617/617** mandatory appointments are returned,
  and the Go linked/protected independent clinical audit passes.
- The appointments, schedule reports and day-plan fingerprint is
  unchanged, and the DB connection is released. The temporary role,
  schema, container and internal network are cleaned up.

The test is explicit opt-in. It does not weaken any production role,
reconfigure the ordinary server or expose a new route.

## Fresh bounded results

| Test output directory | SQL violations rejected | Preview | Cgroup peak | OOM |
|---|---:|---:|---:|---:|
| `candidate_http_selectonly_preflight_20261206_01/` | 4/4 | 617/617 | 521,826,304 bytes (497.65 MiB) | 0 |
| `candidate_http_selectonly_preflight_repeat_20261206_01/` | 4/4 | 617/617 | 429,948,928 bytes (410.03 MiB) | 0 |

Each API container had **4 CPUs / 512 MiB memory+swap**, and each
disposable PostgreSQL container had **1 CPU / 256 MiB**. The network
was Docker-internal with no published ports. The individual test took
15.07 and 15.62 seconds, respectively; the container had no
`memory.max`, OOM or OOM-kill events. The host free-RAM guard passed
before both runs.

**Container cap, not host RAM:** The first peak left only approximately
**14.35 MiB** under the intentionally restrictive **512 MiB Docker
cgroup**. The server is reported to have ample physical RAM, so memory
minimization is **not** an optimizer quality objective or a standalone
release blocker. If the experimental deployment uses a larger cgroup
limit, it must be configured explicitly and its actual peak/OOM events
checked. These measurements do not establish the server's deployment
container limit or its behavior under concurrency.

## What is NOT established

1. No real de-identified/clinical snapshot, separate live SELECT-only
   credentials, data access approval, role revocation, privacy retention
   controls, or actual real-data shadow comparison.
2. The test uses the actual `server.routes()` handler and separate DB
   login, but **does not launch the standalone API `main()` process** under
   the restricted role. Therefore the startup migration/seed skip must
   still be tested as an end-to-end process before real shadow access.
3. The one-request admission throttle exists in **test-only** code;
   production admission, concurrency quotas, RBAC and observability are
   not yet validated.
4. No stable fresh 50/50 maximum-cardinality guarantee or proof of
   end-to-end max-min fairness. The preceding release-gate report
   recorded `error-11` at 544/548 and 540/548 in repeated fresh runs.
5. A DBA/security review is required for the exact minimum SELECT grants
   and schema permissions against the approved target; the test's
   grants cover all tables in a temporary schema, not a verified live
   least-privilege policy.

## Repeat only in isolated test infrastructure

From backend, with Docker idle and host free RAM at least 3,500,000 KiB:

```powershell
./optimizer/benchmark_candidate_http.ps1 -RunName selectonly_repro_a -SelectOnly
./optimizer/benchmark_candidate_http.ps1 -RunName selectonly_repro_b -SelectOnly
```

Use new run names on further trials; the original result directories
contain `select-only.log` and `settings.json` and are retained as
immutable evidence. The host script creates and deletes its own
disposable database and Docker network. It must not be pointed at a
working clinic database.

**Next gate:** obtain explicit authorization for a de-identified
snapshot or approved read-only clinic replica, a SELECT-only role,
retention/logging controls, and isolated process startup verification.
Run mandatory count, fairness and clinical audit comparisons in that
approved environment *without writing schedules*. Do not turn on the
experimental optimizer for production traffic.
