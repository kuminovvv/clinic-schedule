# CP-SAT preview: privacy, security and clinical acceptance record

**Status: NOT APPROVED.** This is an approval worksheet, not an approval.
Do not check boxes or sign on behalf of a clinician, privacy officer, clinic
representative or operator. Production schedule writes remain disabled.

## Scope of an allowed first release

- **Permitted only after approval:** private, read-only CP-SAT shadow preview on
  an explicitly approved de-identified copy / read-only replica, with no
  automatic modifications of patient calendars.
- **Not permitted by this worksheet:** release of treatment decisions to
  patients, changing live appointments, switching ordinary `fast` scheduler,
  using direct production database credentials or allowing anonymous access.
- **Operational behavior:** no published HTTP ports, separate shadow network,
  hashed per-identity access tokens, `preview_runner` and `auditor` roles,
  at most **one active optimizer per process**, 503 overload response and
  sanitized request audit (actor identifier, role, action, status, latency).
- **Explicit quality limitation:** synthetic case with 617 requested treatments
  yielded **609/617** in the ordinary image; all placed appointments independently
  audited clinically valid. The solver may return a partial feasible schedule
  and does not guarantee a maximum for every 20-second solve.

## Required approvals (unfilled)

| Gate | Independent evidence/required decision | Signer / date / decision |
| --- | --- | --- |
| Legal basis and patient notice | Document lawful basis, applicable health-data law and intended use | **PENDING** |
| Privacy and de-identification | Approved de-identification/replay rules, retention, encryption, deletion plan, reidentification risk | **PENDING** |
| Access / roles | Named identities, least privilege, token issue/revoke/rotation, controlled network entry, secure audit retention | **PENDING** |
| Database | Synthetic only by default; named approved **read-only** replica or snapshot, SQL privilege evidence, isolation and restore plan | **PENDING** |
| Clinical quality | Clinician accepts incomplete feasible results; chooses review/manual fallback and measurable minimum coverage/fairness | **PENDING** |
| Technical release | Exact source snapshot, immutable image digest/provenance, 132+6 Python, Go and standalone negative/positive gates | **PENDING** |
| Operations | Resource cap, 503/cancellation policy, on-call, alerting, rollback drill, retention and incident response | **PENDING** |

## Clinical acceptance protocol

1. Approving clinician selects a **de-identified**, independently held-out
   sample representative of actual treatment courses (not frozen benchmark
   certificates used as optimization hints).
2. Validate **every** proposed appointment against the independent Go
   clinical auditor: duration, room, patient/room conflicts, absences,
   course dates, prerequisites with distinct witnesses, repetition frequency,
   fixed/legacy/protected appointments and applicable dependencies.
3. Log placed/required, missed treatments, patient coverage, min patient
   coverage/fairness and runtime distribution; compare with the existing
   `fast` baseline on the same input and record manual reviewer decisions.
4. The clinician defines the **minimum acceptable coverage**, handling of
   omitted mandatory treatments, treatment priority, patient-risk escalation,
   and fallback triggers **before** any live trial. A feasible plan is not
   automatically the clinically correct decision to use.
5. Require explicit independent signoff of the above, with date and reviewer
   credentials recorded in the clinic's approved governance system. This
   document must never serve as a fabricated electronic signature.

## Threat model and data policy

| Risk | Mitigation | Residual / missing gate |
| --- | --- | --- |
| Arbitrary schedule writes | Entrypoint fail-closed, preview-only Go startup, missing write routes, SQL SELECT-only role | Continuous permissions verification of approved DB |
| User impersonation | Individual independent bearer tokens (SHA256 hashes on disk), RBAC in shadow handler | Token provisioning/revocation, HTTPS/secure mTLS gateway, identity proofing |
| Resource exhaustion | One optimizer per process, 503, 4 CPU/1 GiB and 128 PID limit | Instance count, request rate, abuse detection, alerts, high availability |
| Data leakage | Isolated internal network, no ports, redacted audit fields, no request bodies in logs | Gateway access control, backups, logs and snapshot governance |
| Shadow DB becomes production DB | Separate network + synthetic staging stack; no live DB attached | Human review of replica ACL and connectivity evidence |
| Incorrect partial scheduling | Independent clinical audit + unscheduled counts, no automatic writes | Clinical acceptance thresholds and operating review |

## Release decision

As of this draft, the engineering system can be validated against **synthetic**
data only. **Publication to a registry is not live deployment** but requires
an approved immutable source snapshot, provenance and controlled GHCR access.
Real-data shadow or live-write release stays **NO-GO** until every applicable
gate above is approved by its actual accountable person. Never substitute an
AI-generated signoff.
