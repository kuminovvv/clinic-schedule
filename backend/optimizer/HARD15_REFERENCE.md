# 15 трудных, но заведомо выполнимых эталонных курсов

Дата: 2026-12-03. Только синтетические данные, ветка `experiment/cpsat-scheduler`.

## Метод

Взяты **пять** ранее независимо сконструированных и проверенных полностью выполнимых исходных курсов (бывшие `planted-11` … `planted-15`) с 9–18 пациентами, 21–42 днями и 304–777 обязательными сеансами. Каждый превращён в **три** трудных варианта: внешние записи резервируют все прежде пустые десятиминутные интервалы **одного, двух или трёх кабинетов**, выбранных независимо от названий процедур. У каждого варианта остаётся хотя бы одно конкретное допустимое полное расписание: исходные процедуры и их времена **не перекрыты** бронированиями, все медицинские/ресурсные ограничения проверены `validateGeneratedCourse` + `jointAudit`. Входные наборы различаются календарной нагрузкой и ресурсными конфликтами, но не являются 15 независимыми сочетаниями пациентов и назначений: это **5 × 3** вариаций нагрузки.

Вторым этапом **только v16** получал планы пациентов, кабинетные брони и правила курсов, **без передачи полного расписания в подсказках**. Config: `CLINIC_CP_PREVIEW_SPARSE_FROZEN=1`, `CLINIC_CP_PREVIEW_FAST_PRESOLVE=1`, `CLINIC_CP_PREVIEW_CARDINALITY_FOCUS=1`, `CLINIC_CP_PREVIEW_FAIR_GREEDY=0`, дополнительные v23/v29/v33 опции выключены, packing=1, step=10 минут, один свежий запуск на случай, preview budget=20 s, Docker 4 CPU / 512 МиБ / без сети.

**Верхняя граница обязательных сеансов каждого курса равна указанному полному спросу**, поскольку предъявлено и независимо проверено фактическое расписание, удовлетворяющее всему спросу. Это позволяет при недоборе честно отнести его к поиску за отведённое время.

## Результат первого свежего полного набора

| Случай | Полный эталон | Начальный Go | После Go улучшения | После CP-SAT (v16) | CP-SAT добавил | Время, с |
|---|---:|---:|---:|---:|---:|---:|
| hard-01 | 304 | 283 | 303 | **304** | +1 | 3,70 |
| hard-02 | 410 | 390 | 406 | **410** | +4 | 4,72 |
| hard-03 | 426 | 408 | 424 | **426** | +2 | 3,98 |
| hard-04 | 579 | 567 | 577 | **579** | +2 | 4,91 |
| hard-05 | 777 | 768 | 770 | **777** | +7 | 6,17 |
| hard-06 | 304 | 274 | 296 | **304** | +8 | 3,66 |
| hard-07 | 410 | 377 | 404 | **410** | +6 | 4,37 |
| hard-08 | 426 | 383 | 420 | **426** | +6 | 3,99 |
| hard-09 | 579 | 527 | 567 | **579** | +12 | 7,46 |
| hard-10 | 777 | 740 | 753 | **753** | 0 | 18,66 |
| hard-11 | 304 | 269 | 292 | **304** | +12 | 3,62 |
| hard-12 | 410 | 355 | 395 | **410** | +15 | 6,35 |
| hard-13 | 426 | 378 | 410 | **418** | +8 | 18,08 |
| hard-14 | 579 | 521 | 546 | **557** | +11 | 19,86 |
| hard-15 | 777 | 742 | 742 | **742** | 0 | 18,56 |
| **Всего** | **7488** | **6982** | **7305** | **7399** | **+94** | |

**11/15 курсов** выполнены на 100%; во всех 15 начальный Go не добрал обязательные назначения. Финальный v16 назначил **7399/7488 (98,81%)** обязательных сеансов, **89 не назначил**, хотя существует полностью допустимое расписание для всех 7488. Среднее время **8,539 с**, P90 **18,665 с**, максимальное **19,857 с**, максимальная память **264,30 МиБ**. В 11 полных случаях CP-SAT нашёл полный план в фазе `exact`, получив `OPTIMAL`, а отдельные `quality-times` использовались только для времени процедур. Случаи hard-10/13/14/15 содержат допустимое частичное решение и ограниченный по времени CP-SAT поиск; тайм-аут или неудача локальной окрестности **не являются доказательством математической невозможности**.

Самые трудные случаи и их недобор при известной полной выполнимости:

| Случай | Эталон | v16 | Недобор до достижимого максимума | Худший пациент |
|---|---:|---:|---:|---:|
| hard-10 | 777 | 753 | 24 | 86,8% |
| hard-13 | 426 | 418 | 8 | 92,3% |
| hard-14 | 579 | 557 | 22 | 88,6% |
| hard-15 | 777 | 742 | 35 | 83,8% |

Для этих четырёх случаев выполнен **ещё один отдельный свежий запуск** с идентичными входами и лимитами. Получены соответственно **753/777, 418/426, 557/579, 742/777**, т. е. повтор подтвердил все четыре дефицита. Это два наблюдения, не математическое доказательство устойчивой производительности.

## Что именно доказано

- Для каждого из 15 случаев сохранён **полный reference-сертификат**, независимо проверенный на точном исходном вводе, и **отдельный сертификат v16**. Повторная Go-проверка всех **30 сертификатов** + контрольные суммы входов SHA-256 прошла успешно; повторные четыре пары проверены дополнительно.
- Число обязательных назначений — первый критерий. Необходимость недостающих 89 связана **только с текущим качеством поиска и бюджетом**, а не с ограниченной мощностью: альтернативное полное решение уже предъявлено. Это не значит, что остальные 11 полных сценариев требуют CP-SAT на любом другом запуске.
- CP-SAT в режиме v16 **добавил 94 обязательных сеанса к лучшим валидированным Go-incumbent**, и 13 из 15 случаев получили положительный cardinality gain именно от CP-SAT. Это прямое свидетельство пользы CP-SAT на данном тестовом наборе.
- Встроенные проверочные `go test ./... -count=1`, `go vet ./...`, `git diff --check` прошли.

## Артефакты и запуск

Генератор: `cmd/api/course_hard15_reference_test.go`. Переиспользуемый отдельный генератор исходных полностью допустимых курсов: `cmd/api/course_planted15_reference_test.go`.

Основной запуск: `optimizer/hard15_results/hard15_v16_fresh_full15/`.
Повтор четырёх случаев: `optimizer/hard15_results/hard15_v16_repeat_10_13_14_15/`.

В папке полного запуска: `results.json`, `results.csv`, `settings.json`, 15 `hard-XX.input.json`, 15 `hard-XX.reference.certificate.json` (известные полные решения), 15 `hard-XX.certificate.json` (результат v16), 15 `hard-XX.log` (фазы поиска). Полное свидетельство хранится **отдельно от входа**: `input.searchHint` пустой.

Из папки `backend` (имена запусков должны быть новыми):

```powershell
go test ./cmd/api -run '^TestHard15WitnessValidity$' -count=1
./optimizer/benchmark_hard15.ps1 -Indices (1..15) -RunName another_hard15_v16
$env:CLINIC_PLANTED15_HARD = '1'
$env:CLINIC_PLANTED15_VERIFY_DIR = (Resolve-Path optimizer/hard15_results/another_hard15_v16).Path
go test ./cmd/api -run '^TestPlanted15SavedCertificates$' -count=1
Remove-Item Env:CLINIC_PLANTED15_VERIFY_DIR
Remove-Item Env:CLINIC_PLANTED15_HARD
```

Для предотвращения переполнения дисков runner проверяет свободное место перед сборкой и каждым сценарием: системный диск — минимум 5 ГиБ, staging и каталоги GOCACHE/GOTMPDIR — 4 ГиБ, диск результатов и GOMODCACHE — 1 ГиБ. `-PreflightOnly -RunName unique_name` проверяет пути и место без сборки и создания каталогов результатов. По умолчанию при заданном GOTMPDIR временный бинарник создаётся в его подкаталоге `hard15-staging`; альтернативный абсолютный локальный путь можно передать через `-BuildStagingRoot`. Сертификаты остаются в `optimizer/hard15_results`; существующие запуски не перезаписываются. Пороговые значения — защитный минимум, а не гарантия отсутствия дальнейшего роста Docker/Go. При ошибке свободного места сначала освободить место, не обходить проверку.

Тесты не обращались к клинической БД и не выполняли HTTP или браузерные действия; это строго in-memory simulation backend с сохранением синтетических JSON. Production, существующие сервисы, рабочие данные и прежние сертификаты не изменены. `commit` и `push` не выполнялись.

## ExtraCount: 30-second cardinality-first experiment (2026-12-03)

The ordinary preview default is still 20 seconds. The previous 30-second budget-only experiment placed 2477/2559 in its four-case run and 7404/7488 in its full run (versus 7399 at 20 seconds). The new opt-in CLINIC_CP_PREVIEW_EXTRA_COUNT=1 is active only above the normal budget. It permits up to eight alternating room/patient-date rounds rather than four, with additional calls limited by remaining time and a 1.5-second allowance for overhead; the overall context deadline and audited strictly count-improving acceptance remain intact. If an extra round ran while demand remains unmet, the secondary quality-times pass is suppressed. No medical constraints changed.

| Case | Known maximum | 20s | 30s targeted | 30s full | ExtraCount targeted | ExtraCount full |
|---|---:|---:|---:|---:|---:|---:|
| hard-10 | 777 | 753 | 755 | 755 | 755 | 755 |
| hard-13 | 426 | 418 | 419 | 417 | 424 | 422 |
| hard-14 | 579 | 557 | 561 | 561 | 561 | 561 |
| hard-15 | 777 | 742 | 742 | 742 | 748 | 748 |
| Total | 2559 | 2470 | 2477 | 2475 | 2488 | 2486 |

The full fresh ExtraCount run achieved 7415/7488, missing 73, 11/15 complete; +11 versus full 30s v16 and +16 versus full 20s v16. Mean 10.927s, P90 27.886s, max 28.555s, peak 264.23 MiB, 52 solver calls. Ordinary 30s: mean 10.723s, P90 28.398s, max 28.549s, peak 262.73 MiB, 50 calls. Aggregate waiting increased from 78290 to 121530 minutes, minimum patient completion unchanged at 83.78%. Different schedules have different cardinalities: this is not an isolated causal measure of comfort. hard-13 fluctuated but improved in both trials; hard-15 improved by six in both. The third room neighborhood in targeted hard-15 reached 748 in 1.226s. Local OPTIMAL does not establish global optimality. Preserve all earlier certificates; do not promote to production or claim typical performance from two runs. Five base workloads x three occupancy levels, not independent population samples.

Run directories under optimizer/hard15_results: hard15_v16_30s_10_13_14_15, hard15_v16_30s_full15, hard15_v16_30s_extra_count_10_13_14_15, hard15_v16_30s_extra_count_full15. Both ExtraCount runs independently audited all 38 new certificates with matching input fingerprints. go test ./... -count=1, go vet ./..., git diff --check passed. Reproduce: ./optimizer/benchmark_hard15.ps1 -BudgetSeconds 30 -ExtraCount 1 -Indices (1..15) -RunName unique_name. No real DB, deployment, commit or push. Next hypothesis: preserve cardinality gains and recover comfort within residual budget, while seeking generic improvements for unresolved courses.

## LinkedSearch and ResidualComfort, isolated 30-second experiments

Both are opt-in on ExtraCount, with ordinary preview unchanged at 20 seconds. LinkedSearch extends extra room-target rounds by releasing all procedure series of patients with a deficit in the selected room; the existing prerequisite closure, frozen-date guard, strict count acceptance and clinical checks remain. ResidualComfort uses only remaining time after count search: a sparse quality-times model omits all non-incumbent dates, fixes the patient/procedure/day assignments and optimizes starts, followed where possible by the existing independently validated greedy compaction. No count-search time is intentionally reserved for comfort. All accepted comfort changes preserve each patient-day assignment and never worsen any patient-day gap. Targeted phase telemetry initially reported the pre-CP gap again for the greedy phase; corrected before the full run, without changing search decisions.

| Case | Maximum | ExtraCount targeted | LinkedSearch targeted | ResidualComfort targeted | ResidualComfort full |
|---|---:|---:|---:|---:|---:|
| hard-10 | 777 | 755 | 755 | 755 | 755 |
| hard-13 | 426 | 424 | 426 | 426 | 424 |
| hard-14 | 579 | 561 | 564 | 561 | 561 |
| hard-15 | 777 | 748 | 744 | 748 | 748 |
| Total | 2559 | 2488 | 2489 | 2490 | 2488 |

LinkedSearch is mixed (+1 total, -4 on hard-15); leave off, no full run. ResidualComfort targeted waiting 41970 vs 70950 minutes (-40.85%), with 2490 vs 2488 placements; the extra two placements came from variable cardinality search, not comfort. Full fresh ResidualComfort run: 7417/7488, missing 71, 11/15 complete, waiting 92720 vs ExtraCount 121530 (-23.70%), mean 11.124s vs 10.927s, P90 29.221s, max 29.241s, peak 264.46 MiB, 55 solver calls. Worst overall patient 83.78% unchanged; hard-13 worst declined from 94.59% to 92.31% during the independent count search, not the comfort phase. Direct within-incumbent improvements in full run: hard-10 17880->16470, hard-13 10510->9900, hard-14 23760->7010, hard-15 19940->11660 minutes, total reduction 27050, with identical counts and no worse individual daily gaps. Cross-run waiting comparisons are observational; no guarantee of fresh-run cardinality or fairness improvement.

Artifacts: optimizer/hard15_results/hard15_v16_30s_linked_search_10_13_14_15, hard15_v16_30s_residual_comfort_10_13_14_15, hard15_v16_30s_residual_comfort_full15. Input SHA-256 matched; 46 new certificates passed independent Go/jointAudit. Compact Python suite 26 tests, Go suite, go vet and git diff --check passed. Reproduce using benchmark_hard15.ps1 -BudgetSeconds 30 -ExtraCount 1 -ResidualComfort 1 -Indices (1..15) -RunName unique_name. Keep ResidualComfort as best current experimental candidate on this suite; LinkedSearch remains optional, not combined by default. No real DB/deployment/commit/push. The suite is five base workloads at three occupancy levels; broader independent workloads remain necessary.

## Full-feasibility search: ExactCover and ExactGrid

The objective remains 100% mandatory completion on independently proven feasible inputs, not merely a high percentage. ExactCover adds redundant exact time-cell coverage constraints to fully saturated rooms in the full-only model: the prescribed total duration must equal the union of legally reachable cells. Each legal start has a Boolean choice, linked to the original interval and presence. Existing medical/resource constraints are retained. ExactGrid is a separate full-only variant encoding patient/room clashes with Boolean start choices and per-cell exclusivity instead of NoOverlap; it shares compact legal start domains, interval-duration, rolling frequency, minimum spacing and prerequisite logic. Both are disabled by default, restricted to the experimental preview when budget exceeds 20 seconds. ExactCover uses up to 20 solver seconds in a 30s preview with 4 workers, and up to 50 in an isolated 60s diagnostic. The 60s budget is test-harness only. The experiment changes both full-search formulation and time/workers, so it does not isolate the cause of the gains.

| Case | Maximum | ResidualComfort fresh full | ExactCover 30s targeted | ExactGrid 30s targeted | ExactCover 60s diagnostic |
|---|---:|---:|---:|---:|---:|
| hard-10 | 777 | 755 | 753 | 755 | 753 |
| hard-13 | 426 | 424 | 426 | not run | not run |
| hard-14 | 579 | 561 | 579 | not run | not run |
| hard-15 | 777 | 748 | 742 | 742 | 742 |

ExactCover solved hard-13 fully in 5.243s wall and hard-14 in 23.045s wall, with exact phase OPTIMAL. Targeted 30s aggregate 2500/2559, but regressions on hard-10/15 because longer exact attempts displaced local improvements. ExactGrid reached the 512 MiB container memory ceiling and returned no exact incumbent on either case; the Go fallback remained validated. The 60s exact attempts also returned no exact incumbent and took 58.440/58.250s wall. Neither failure nor a rejected trial proves infeasibility. All eight new case executions and 16 new reference/result certificates were independently audited and the input hashes match. Python compact suite 28 tests, Go suite, vet, diff check passed. The older best certificates were retained: per-case historical best across different runs now covers 7437/7488, 13/15 fully completed; unresolved hard-10 22 and hard-15 29, total 51. This is a best-of-multiple-runs portfolio, NOT a new single fresh full-matrix result. The previous fresh full run remains 7417/7488. No full15 rerun for the new exact variants due to mixed regressions on the two largest cases. Keep both variants opt-in and do not change production. Next hypothesis: date assignment master plus exact daily placement, with sound infeasible-core cuts and broadening beyond room-only neighborhoods; benchmark independently on hard-10/15, then fresh full15 and new independent workloads if successful. Existing date-time implementation has restricted input assumptions and must be generalized/audited before use here.

Run directories: optimizer/hard15_results/hard15_v16_30s_exact_cover_10_13_14_15, hard15_v16_30s_exact_grid_10_15, hard15_v16_60s_exact_cover_10_15. No real DB, deployment, commit or push.

## SegmentDateTime: full-demand master with progressively exact days (2026-12-03)

New opt-in `cpsat_segment_date_time.py` reuses legal start domains from the compact model. The master allocates complete demand across dates and connected room/patient free components, with frequency, spacing, prerequisite matching, capacity and necessary pairwise ordering constraints. Exact daily interval subproblems check room/patient conflicts, relaxing-first and distinct prerequisite witnesses. Only proven infeasible assumption cores create cuts; UNKNOWN is not infeasibility. No witness is used as a hint. Same-course fixed patient sessions deliberately fall back to the existing scheduler; this is not yet a general replacement for the compact model.

Initial 30s target run: hard-10 753/777, hard-15 742/777, both independently audited. Unhinted 20s diagnostics showed master UNKNOWN with no daily rounds. Added sound subset-sum segment capacity bounds (global required room duration implies local minimum load from upper bounds on all other segments). Diagnostic master first solved in 1.65s/2.56s, then timed out after 32/59 proven cuts. Optional activation inserts the exact interval model of each conflicting day into the master, rather than repeatedly rediscovering day conflicts. Unhinted activation diagnostic hard-10 returned full count in 11.31s (diagnostic only); hard-15 had one conflicting day in round six before timeout. Integrated activation run hard-10 777/777 in 15.73s, hard-15 742/777, audited. Optional compulsory-cell exclusivity constraints on patient and room were then added; both target cases achieved 777/777 in 19.51/24.17s, with audited certificates. Peak targeted memory 494.4 MiB.

| Case | Known maximum | Prior full ResidualComfort | New targeted | New full15 |
|---|---:|---:|---:|---:|
| hard-10 | 777 | 755 | 777 | 777 |
| hard-13 | 426 | 424 | not run | 426 |
| hard-14 | 579 | 561 | not run | 546 |
| hard-15 | 777 | 748 | 777 | 777 |

Full fresh run 7455/7488 (99.56%), 14/15 full, missing 33; +38 compared with previous full run 7417/7488. Mean 10.001s vs 11.124s, P90 25.789s vs 29.221s, max 29.979s vs 29.241s, peak 491.38 vs 264.46 MiB, waiting 84520 vs 92720 minutes (different schedules and cardinality), worst patient 80.56% vs 83.78%. Earlier independent ExactCover certificate for hard-14 was 579/579; combined historical best certificates therefore reach 7488/7488 and 15/15, NOT a single fresh run. Fresh hard-14 regression is unresolved: full phase consumed ~20.39s and left insufficient time for cardinality repairs. Do not replace earlier better certificates or declare production readiness. Peak memory is close to 512 MiB cap; some rejected targeted runs marginally exceeded 30s elapsed (30.04s). The new algorithm remains opt-in; production default 20s unchanged. Next priority: adaptive exact-phase selection and safe fallback budget; reproduce full15 100% in a single fresh run, then independent varied courses.

Artifacts under optimizer/hard15_results: hard15_v16_30s_segment_date_time_10_15, hard15_segment_diagnostics, hard15_segment_packing_diagnostics, hard15_segment_activation_diagnostics, hard15_v16_30s_segment_activate_10_15, hard15_v16_30s_segment_compulsory_10_15, hard15_v16_30s_segment_compulsory_full15. All 42 new integrated run reference/result certificates passed independent Go/jointAudit; full run and final targeted hashes match baseline. Diagnostics are not counted as independently validated schedules. Python compact suite 30 tests, Go suite, vet and diff check passed. Reproduce: ./optimizer/benchmark_hard15.ps1 -BudgetSeconds 30 -ExtraCount 1 -ResidualComfort 1 -SegmentDateTime 1 -SegmentActivate 1 -SegmentCompulsory 1 -Indices (1..15) -RunName unique_name. No real DB, deployment, commit or push.

## HybridExact: selective exact cover within SegmentDateTime

The first hybrid shares master segment selectors with Boolean exact-start cover constraints in provably saturated room segments. It retains daily exact validation, activation and all clinical rules. Only starts lying on a relaxed tiling are kept for encoded segments; no reference witness is used. HybridExact=2 (Lazy) prunes impossible starts in saturated segments at master construction but introduces precise exact-cover variables only on activated conflict days, with per-segment and aggregate caps (160/2200 variables, 14000 cell terms). Exact starts share the activated day interval variables. The optional HybridWorkers parameter controls CP-SAT workers (2/3/4); container remains 4 CPU, 512 MiB, offline, 30s overall. Both variants remain opt-in.

| Case | Maximum | SegmentDateTime full15 | Hybrid eager 4w | Lazy 4w | Lazy 2w | Lazy 3w |
|---|---:|---:|---:|---:|---:|---:|
| hard-10 | 777 | 777 | 753 | 753 | 777 | 777 |
| hard-13 | 426 | 426 | 426 | 426 | 426 | 426 |
| hard-14 | 579 | 546 | 546 | 579 | 546 | 546 |
| hard-15 | 777 | 777 | 742 | 742 | 742 | 742 |
| Total | 2559 | 2526 | 2467 | 2500 | 2491 | 2491 |

Mean wall (four cases): eager 23.673s, Lazy4 21.825s, Lazy2 22.873s, Lazy3 23.131s. Peak memory 512, 512, 446.8, 512 MiB respectively. Several runs marginally exceeded 30s wall (~30.03s). Lazy4 solved hard-14 in 21.178s/359.61 MiB; Lazy2 and Lazy3 solved hard-10 in 23.566s/386.27 MiB and 24.990s/450.03 MiB. No hybrid configuration improved the aggregate of the preceding full SegmentDateTime run. Memory-ceiling readings do not alone prove OOM; rejected exact phases yielded no validated exact incumbent. Reduced workers remove some memory pressure but do not reliably close demand. No full15 run for hybrid, do not promote. Historical best certificates remain 7488/7488 across multiple runs; best single full15 remains 7455/7488. Next structural hypothesis: compress the shared time model rather than add many redundant start literals, avoid retaining duplicate daily/compact model structures and preserve useful exact-day assignments between master iterations. Test on independent workloads before considering production. No hardcoded case selection.

Run directories under optimizer/hard15_results: hard15_v16_30s_hybrid_exact_10_13_14_15, hard15_v16_30s_hybrid_lazy_10_13_14_15, hard15_v16_30s_hybrid_lazy_w2_10_13_14_15, hard15_v16_30s_hybrid_lazy_w3_10_13_14_15. All 32 new reference/result certificates passed independent Go/jointAudit; input SHA-256 matches baseline. Compact Python suite 31 tests, Go suite, vet and diff check passed. Reproduce Lazy4 using benchmark_hard15.ps1 -BudgetSeconds 30 -ExtraCount 1 -ResidualComfort 1 -SegmentDateTime 1 -SegmentActivate 1 -SegmentCompulsory 1 -HybridExact 2 -HybridWorkers 4 -Indices @(10,13,14,15) -RunName unique_name. Production default 20s unchanged. No real DB, deployment, commit or push.

## SegmentDateTime reuse and partial-incumbent recovery

Two independent opt-in modes were evaluated on the same hard15 inputs with 30s overall budget, 4 CPU and 512 MiB, no HybridExact. SegmentReuse avoids constructing the unused compact interval model, lazily builds daily models, releases a standalone daily model on activation, and hints selected/unselected options of successful days plus exact starts of activated days without fixing them. This combined experiment regressed (2467/2559 vs prior 2526/2559 on four cases); leave disabled. It does not isolate the effects of memory changes and hints.

SegmentPartial keeps the original SegmentDateTime search, reserves at most 1.2s of its internal budget for recovery, retains the best subset of feasible days from ONE master assignment and attempts exact maximum-cardinality subsets on its failed days, constrained to previously selected options. No combining of different rounds. Removal preserves cross-day upper bounds; daily prerequisite witnesses, resources and ordering remain enforced. UNKNOWN is not a conflict proof; a timed-out day can be promoted to the master without adding an infeasibility cut. All returned schedules still require independent Go validation and cardinality-based acceptance. Fixed-session fallback remains unchanged.

| Case | Maximum | Prior full15 | Reuse targeted | Partial targeted | Partial full15 |
|---|---:|---:|---:|---:|---:|
| hard-10 | 777 | 777 | 753 | 777 | 777 |
| hard-13 | 426 | 426 | 426 | 426 | 426 |
| hard-14 | 579 | 546 | 546 | 577 | 578 |
| hard-15 | 777 | 777 | 742 | 777 | 777 |
| Total | 2559 | 2526 | 2467 | 2557 | 2558 |

Full fresh SegmentPartial run: 7487/7488, 14/15 complete, missing 1; +32 over prior SegmentDateTime 7455. Mean wall 9.630s vs 10.001s, P90 24.786s vs 25.789s, maximum 29.305s vs 29.979s, peak 500.50 vs 491.38 MiB, total waiting 90000 vs 84520 minutes (different schedules/cardinalities), worst patient 97.826% vs 80.556%. Targeted hard-14 exact phase retained 577; full run retained 576, hinted improved to 577 and room-target to 578. Hence partial recovery prevents losing most of the master work; not a proof of full feasibility search success or of a stable fresh-run result. Only one remaining appointment on this full run; 100% still not attained in a single run. Memory remains near cap. Next: near-complete repair within budget, then repeat and new independent cases. Historical best portfolio remains 7488/7488 across runs.

Artifacts: optimizer/hard15_results/hard15_v16_30s_segment_reuse_10_13_14_15, hard15_v16_30s_segment_partial_10_13_14_15, hard15_v16_30s_segment_partial_full15. All 46 reference/result certificates independently audited, input SHA-256 matched. 33 Python tests (including exact subset recovery), Go tests, vet, diff check passed. Reproduce: ./optimizer/benchmark_hard15.ps1 -BudgetSeconds 30 -ExtraCount 1 -ResidualComfort 1 -SegmentDateTime 1 -SegmentActivate 1 -SegmentCompulsory 1 -SegmentPartial 1 -Indices (1..15) -RunName unique_name. Production remains 20s; no database, deployment, commit or push.

## NearFull: exact deficit-patient/room completion

On top of SegmentDateTime + SegmentPartial, an opt-in near-complete search runs when 1–3 mandatory sessions remain, the upper bound equals full demand, the incumbent is validated, the grid is aligned and there are no protected fixed sessions. It replaces the ordinary hinted phase in that situation. In each neighborhood the compact model fixes every series' requested count exactly, clears the secondary objective and retains the original clinical/resource constraints. Dates outside released series remain fixed; starts can be rearranged. Released series include prerequisite closure. NearFull=1 tries deficient-patient series, then all rooms used by deficient patients; NearFull=2 uses deficient patients and only rooms of deficient procedures, with up to 5 solver seconds within remaining budget. This is based on input and current deficit, not case ID or procedure name. An unsuccessful restricted search is not a global infeasibility proof. Go accepts only validated improvements and retains prior incumbent on failure.

Targeted NearFull=1: hard-10 777/777, hard-13 426/426, hard-14 577/579, hard-15 777/777 (2557/2559). NearFull=2 targeted hard-14: exact phase 577, near-full-room 579 in 3.283s, wall 28.427s, peak 283.52 MiB. The first attempt to build the Linux test binary failed on Windows host memory (VirtualAlloc 1455); retry used process-local GOMEMLIMIT=256MiB, GOGC=40 and GOFLAGS=-p=1 for compilation. Docker solver resource limits unchanged. The incomplete build directory/result artifact is not a completed benchmark.

Fresh full15 NearFull=2: **7488/7488, 15/15 complete, zero missing**, one configuration, no reference hints, all courses below 30s. Mean wall 9.851s, P90 25.064s, max 25.638s, peak 493.09 MiB, waiting 85820 min, worst patient 100%. Previous SegmentPartial full15: 7487/7488, mean 9.630s, max 29.305s, peak 500.50 MiB, waiting 90000 min. In the fresh full run hard-14 exact retained 577 and near-full-room reached 579 in 0.709s (solver 0.190s); total 25.638s. The single fresh complete run is a milestone, not a guarantee for future courses; repeatability of full15 and broader independent workloads remain open. Memory remains near cap; fixed-session support still uses the existing fallback. Production default remains 20s; the experimental 30s budget also requires HTTP deadline review before deployment.

Artifacts: optimizer/hard15_results/hard15_v16_30s_segment_near_full_10_13_14_15, hard15_v16_30s_segment_near_room_14_retry, hard15_v16_30s_segment_near_room_full15. All 40 reference/result certificates independently audited, input SHA-256 matched. 34 Python tests, Go tests, vet and diff check passed. Reproduce: ./optimizer/benchmark_hard15.ps1 -BudgetSeconds 30 -ExtraCount 1 -ResidualComfort 1 -SegmentDateTime 1 -SegmentActivate 1 -SegmentCompulsory 1 -SegmentPartial 1 -NearFull 2 -Indices (1..15) -RunName unique_name. No clinical DB, deployment, commit or push.

## Independent15 and SegmentFixed

A second suite of 15 distinct deterministic synthetic workloads (8–20 patients, 12–42 days, 7–14 procedure types, 3–7 rooms) was constructed with new seeds, randomized durations, procedure choices, patient order, arrival/stay offsets and pressure on room capacity. Demand 5748 including three protected manual appointments. A generator error involving prerequisites for absent target series was corrected before evaluation; all 15 full witnesses passed independent validation. The original hard15 generator remains unchanged in semantics (nil RNG); its saved certificates revalidated. Witnesses never enter solver hints. The independent suite shares a constructive generator family with hard15, and is not a representative clinical sample.

Repeat of the previously complete hard15 configuration (NearFull=2, without SegmentFixed): 7486/7488, 14/15 complete, hard-15 missing two; mean 10.370s, max 29.067s, peak 496.30 MiB. This demonstrates search variability, not stable guaranteed completeness.

Independent15 baseline: 5731/5748, 12/15 complete. All three deficits were on protected-session workloads. SegmentFixed is an opt-in extension to SegmentDateTime: fixed same-course appointments outside prerequisite chains remain immutable in the existing common start domains; rolling seven-day master capacity now subtracts fixed appointments, including windows starting on a fixed day. Fixed preparation/target chains or unknown fixed procedures still use the existing fallback; no medical constraints weakened. Ordinary production budget remains 20s and new flags are disabled by default.

| Case | Maximum | Baseline | SegmentFixed targeted | SegmentFixed full15 |
|---|---:|---:|---:|---:|
| independent-06 | 212 | 206 | 212 | 212 |
| independent-11 | 526 | 521 | 526 | 526 |
| independent-14 | 354 | 348 | 354 | 354 |
| independent-09 | 626 | 626 | not run | 622 |

All three protected cases achieved full demand in both targeted and full runs, targeted walls 1.08/3.84/3.58s vs baseline 27.67/28.17/28.84s. Full fresh SegmentFixed run: 5744/5748 (99.9304%), 14/15 complete, mean 8.288s vs 12.694s, P90 17.850s vs 28.165s, max 29.782s vs 28.843s, peak 489.25 vs 455.64 MiB, waiting 99900 vs 107080 minutes (different cardinalities and schedules), worst patient 94.595% vs 86.667%. independent-09 has no fixed sessions: its exact phase retained 622/626, the hinted phase did not improve it, and a quality-times pass used remaining time. NearFull currently only triggers for at most three missing sessions; a broader deficit-based repair strategy and memory reduction remain hypotheses, not verified improvements. No single full independent15 run has attained 100% yet. Combined historical results are 5748/5748 across multiple runs only.

Artifacts under optimizer/hard15_results: hard15_v16_30s_segment_near_room_repeat15, independent15_segment_near_room_fresh, independent15_segment_fixed_06_11_14, independent15_segment_fixed_full15. All 96 reference/result certificates independently rechecked across these four runs; corresponding inputs match SHA-256, and the three protected cases were also checked by validateFinalCourse during execution. 35 Python compact tests, Go tests, vet and diff check passed (existing Git LF/CRLF warnings only). Reproduce independent suite using ./optimizer/benchmark_hard15.ps1 -Independent 1 -Indices (1..15) -BudgetSeconds 30 -ExtraCount 1 -ResidualComfort 1 -SegmentDateTime 1 -SegmentActivate 1 -SegmentCompulsory 1 -SegmentPartial 1 -NearFull 2 -SegmentFixed 1 -RunName unique_name. No clinical database, deployment, commit or push.

## Adaptive NearFull and isolated segment storage experiment

NearFull=3 is an opt-in bounded relative deficit threshold: initially 1% (3–12 appointments), then 2% (same caps), with up to six solver seconds for deficits above three while leaving 2.2s for startup/validation. Existing NearFull=2 is unchanged. The first independent-09 run retained 619/626 (29.51s, 465.8 MiB); seven missing exceeded the 1% threshold. The 2% run attained 626/626 (25.05s, 500.4 MiB) in the SegmentDateTime phase itself, so does not demonstrate benefit of the threshold. The four hard cases with NearFull=3 attained 2524/2559: 777,426,579,742; hard-15 peak 512 MiB and wall 30.032s. Memory ceiling alone does not prove OOM. No promotion of NearFull=3. A separate opt-in TestPlanted15SavedNearFull reads the independently validated prior optimizer incumbent, never a reference witness; four solver seconds/two workers, six-second subprocess timeout, exact deficit-patient/room neighborhood, accepts only audited improvements. On saved independent-09 schedules (619 and 622) the solver exited 2 in both cases, retaining the old result; no global infeasibility conclusion. These diagnostics are not fresh-run benchmark scores.

SegmentReuse=2 isolates compact storage from the unsuccessful earlier change to hints: skip unused compact model, lazily build daily submodels and release standalone model of promoted day; preserve original selected-option hints. Tested with NearFull=2, SegmentFixed=1, 30s budget, 4 CPUs/512 MiB. No change to legal domains or medical rules. Targeted results in three separate runs:

| Case | Demand | Placed | Wall s | Peak MiB |
|---|---:|---:|---:|---:|
| hard-10 | 777 | 777 | 19.092 | 428.86 |
| hard-13 | 426 | 426 | 6.261 | 168.27 |
| hard-14 | 579 | 579 | 27.893 | 278.86 |
| hard-15 | 777 | 777 | 23.612 | 483.48 |
| independent-09 | 626 | 626 | 19.071 | 462.70 |

Total 3185/3185 across five fresh target cases, NOT a full-matrix result. hard-14 exact partial 577 improved to 579 via near-full-room (3.048s). independent-09 exact attained full demand in 12.788s. Compared with prior unsuccessful runs, memory pressure decreased on some difficult cases, but stochastic variation and changed timing mean a stable causal improvement is not proven. SegmentReuse=2 is a promising opt-in candidate for full hard15 and independent15 regression/repeat testing; not production default. Prior best full-matrix results remain 7488/7488 (hard15, repeat 7486), 5744/5748 (independent15). Fixed prerequisite-chain support remains outstanding.

Artifacts under optimizer/hard15_results: independent15_adaptive_near_09, independent15_adaptive_near2pct_09, hard15_adaptive_near2pct_10_13_14_15, repair_diagnostic_independent15_adaptive_near_09, repair_diagnostic_independent15_segment_fixed_full15, hard15_segment_storage_10_15, hard15_segment_storage_13_14, independent15_segment_storage_09. 26 reference/result certificates checked, corresponding hashes match, 36 Python tests, Go tests, vet and diff check pass. Reproduce storage mode with benchmark_hard15.ps1 -BudgetSeconds 30 -ExtraCount 1 -ResidualComfort 1 -SegmentDateTime 1 -SegmentActivate 1 -SegmentCompulsory 1 -SegmentPartial 1 -NearFull 2 -SegmentFixed 1 -SegmentReuse 2 -Indices (1..15) -RunName unique_name; add -Independent 1 for independent suite. No clinical database, deployment, commit or push; production 20s unchanged.

## SegmentReuse=2: fresh full hard15 + independent15 validation

One frozen experimental configuration was evaluated on both complete suites sequentially, no changes to solver code or settings between runs: 30s, 4 CPUs, 512 MiB, ExtraCount=1, ResidualComfort=1, SegmentDateTime=1, SegmentActivate=1, SegmentCompulsory=1, SegmentPartial=1, NearFull=2, SegmentFixed=1, SegmentReuse=2; HybridExact=0. All 30 cases reached full mandatory demand in fresh runs, not a best-of portfolio. Total 13236/13236; 30/30 courses; zero missing; every patient 100%; all wall times <30s. Independent Go/jointAudit verified all 60 reference/result certificates, inputs matched SHA-256 against prior full runs. Protected ordinary sessions validated in benchmark. No reference hints.

| Suite | Previous full placed | New full placed | Mean s | P90 s | Max s | Peak MiB | Waiting min |
|---|---:|---:|---:|---:|---:|---:|---:|
| hard15 | 7488/7488 | 7488/7488 | 9.656 | 24.320 | 27.937 | 487.26 | 84430 |
| independent15 | 5744/5748 | 5748/5748 | 7.422 | 17.591 | 18.278 | 440.81 | 104620 |

Combined mean 8.539s, maximum 27.937s, peak 487.26 MiB, waiting 189050 minutes. Comparison baselines are hard15_v16_30s_segment_near_room_full15 and independent15_segment_fixed_full15. Prior mean 9.851/8.288s, peak 493.09/489.25 MiB, waiting 85820/99900. Independent waiting increased by 4720 minutes while count rose by four; different schedules and cardinality, no equal-count comfort improvement claim. Hard15 maximum wall increased, despite lower mean and P90. Independent-09 full 626/626, 17.591s, 440.81 MiB. Both full matrices now succeed on one configuration; limited synthetic suite and stochastic search do not imply future 100% guarantee. Memory near cap on hard15, fixed prerequisite chains remain fallback. Next: freeze this experimental candidate, repeat both suites without changes before broader holdout and protected prerequisite-chain work. Production default 20s unchanged, no clinical DB, commit, push or deployment.

Artifacts: optimizer/hard15_results/hard15_segment_storage_full15 and independent15_segment_storage_full15. Reproduce using benchmark_hard15.ps1 -Indices (1..15) -BudgetSeconds 30 -ExtraCount 1 -ResidualComfort 1 -SegmentDateTime 1 -SegmentActivate 1 -SegmentCompulsory 1 -SegmentPartial 1 -NearFull 2 -SegmentFixed 1 -SegmentReuse 2 -RunName unique_name; add -Independent 1 for independent suite. git diff --check PASS (existing LF/CRLF warnings only); no solver code changed in this validation stage.

## Frozen SegmentReuse repeat and DayQuality experiment

Repeated both complete suites with the unchanged successful configuration (SegmentReuse=2, NearFull=2, SegmentFixed=1, 30s, 4 CPU, 512 MiB). hard15 7486/7488, 14/15, mean 9.571s, P90 23.836s, max 30.027s, peak 483.69 MiB, waiting 95350 min, worst patient 97.368%. hard-14 exact retained 577, near-full-room rejected, quality-times hit deadline; 2 missing. independent15 5748/5748, 15/15, mean 7.428s, P90 16.590s, max 21.746s, peak 441.20 MiB, waiting 101150 min. Combined 13234/13236, 29/30; no guarantee of repeatable 100%. The repeat audit printed PASS for both suites (60 certificates, matching SHA-256); shell returned 1 after the tests, not a reported Go audit failure. Prior successful full-matrix certificates preserved.

DayQuality is a separate date-fixed comfort mode in cpsat_day_quality.py. It reuses legal start domains with sparse metadata, builds independent daily exact interval models, retains immutable date/procedure assignments, room and patient non-overlap, relaxing-first and distinct prerequisite witnesses. Each patient-day gap is bounded by the previous gap. Failed or timed-out days retain incumbent times. Go validates the complete candidate and independently checks daily assignments, fairness and no increased patient-day waiting. Only full mandatory incumbents without same-course fixed sessions use the opt-in DayQuality=1 in the usual quality-times phase, within the existing budget; incomplete or protected cases retain previous policy. The 2s daily budget includes Python model construction; sparse baseline uses its usual 2s solver budget. Paired saved-incumbent diagnostics (not fresh course searches), two workers for sparse and one for each daily solve:

| Case | Count | Initial gap min | Sparse gap min | Daily gap min | Sparse wall s | Daily wall s |
|---|---:|---:|---:|---:|---:|---:|
| hard-10 | 777 | 11330 | 8230 | 4350 | 2.519 | 1.831 |
| hard-14 | 579 | 7420 | 4700 | 3960 | 2.496 | 0.916 |
| hard-15 | 777 | 13060 | 9430 | 4560 | 2.546 | 1.875 |
| independent-09 | 626 | 14080 | 10030 | 9160 | 2.528 | 0.775 |
| Total | 2759 | 45890 | 32390 | 22030 | | |

Daily gap 52.0% below original and 32.0% below sparse; all date assignments and cardinalities unchanged, no individual patient-day worsened. All 16 diagnostic reference/result certificates independently re-opened and verified. Integrated target run DayQuality=1: hard-10 777/777 in 18.607s, exact incumbent gap 19680→4380; hard-14 579/579 in 24.698s, gap 18040→4100; hard-15 775/777 in 28.871s, near-full-room rejected, DayQuality not called. 2131/2133; full cardinality variation preceded comfort and cannot be attributed to it. Peak 485.89 MiB. Six integrated certificates independently audited, hashes matched. 37 compact Python tests, Go tests, vet and diff check PASS. Keep opt-in; no full integrated matrix yet, no new 20s experiment, no protected prerequisite-chain or further memory work in this stage. Next priority stabilize near-full recovery and deadline reserve; then full DayQuality evaluation, protected chains and 20s budget. Production 20s unchanged; no real DB, deployment, commit or push.

Artifacts under optimizer/hard15_results: hard15_segment_storage_repeat15, independent15_segment_storage_repeat15, day_quality_diagnostic_hard15_segment_storage_full15_10, day_quality_diagnostic_hard15_segment_storage_full15_14, day_quality_diagnostic_hard15_segment_storage_full15_15, day_quality_diagnostic_independent15_segment_storage_full15_9, hard15_segment_day_quality_10_14_15. Reproduce integrated: same storage flags as prior full run plus -DayQuality 1. No benchmark artifacts overwritten.

## NearFull=4: localized exact cover, strict improvement and deadline reserve (incomplete validation)

Controlled diagnostics on previously generated validated incomplete incumbents, not fresh global searches. Same neighborhood near-full-room, 4 solver seconds, 2 workers, 512 MiB. Only full-demand feasibility may assert exact room coverage; this encoding is restricted to the sparse neighborhood, not the global SegmentDateTime hybrid. Repair-hint experiment is independently selectable. All eight diagnostics retained or improved the independently validated starting incumbent; no global infeasibility conclusion from rejected subprocesses.

| Case | Before | Baseline | Local cover | Repair hint | Cover + hint |
|---|---:|---:|---:|---:|---:|
| hard-14 | 577/579 | 577 | 579 | 577 | 579 |
| hard-15 | 775/777 | 775 | 775 | 775 | 775 |

Hard-14 cover wall 2.376s, solver 1.732s; cover+hint wall 2.958s, solver 2.221s. Hard-15 failed to improve in all four modes. New experimental NearFull=4 uses up to four solver seconds on local exact cover, then attempts strictly higher cardinality in the same deficit-derived neighborhood if time remains (without full-demand equality or exact cover). Reserves 500ms from overall deadline, clips solver/process time, avoids comfort search while below upper bound; original modes unchanged. New compact test verifies saturated cover and partial strict-improvement separation; 38 Python tests and targeted Go tests passed. Integrated benchmark build failed before any scenario ran because C: had ~20 MB free (Windows disk-full error). No complete full-matrix or integrated result for mode 4; independent saved-certificate re-open audit and full Go/vet regressions remain pending. The diagnostic test independently validates input and improved candidate during execution; outputs are retained in optimizer/hard15_results/near_repair_14_{baseline,cover,hint,cover-hint} and near_repair_15_{baseline,cover,hint,cover-hint}. Failed build directory is not a completed run. No previous certificates or user files deleted; no clinical DB, commit, push or deployment. Production default remains 20s. Retry only after freeing sufficient disk space or arranging safe alternate build storage. Reproduce using existing storage flags + -NearFull 4 -DayQuality 1, new unique run name.

### Integrated retry after disk migration

Docker disk moved to D: through Docker Desktop; resource inventory unchanged (54 images, 17 containers, 19 volumes). Go build cache and temp relocated to D:. Runner preflight and external staging verified; temporary build directory removed after run. Free space after benchmark/audit: C: 35.533 GiB, D: 109.305 GiB including retained Docker backup. All 16 saved diagnostic certificates re-opened successfully, 38 Python tests, full Go tests, vet and diff check passed. Fresh targeted run `hard15_near_cover_endgame_10_14_15_retry1` used the previous storage flags plus NearFull=4 and DayQuality=1, budget 30s, 4 CPUs, 512 MiB. All six new reference/result certificates independently audited; input hashes match earlier full baseline.

| Case | Mandatory | Wall s | Peak MiB | Gap min |
|---|---:|---:|---:|---:|
| hard-10 | 777/777 | 18.346 | 429.10 | 3930 |
| hard-14 | 579/579 | 25.212 | 279.25 | 4660 |
| hard-15 | 742/777 | 27.692 | 512.00 | 18210 |

Total 2098/2133, two full courses. Hard-14 exact phase 577, near-full-room 579 (1.639s); DayQuality reduced same-incumbent gap 20810→4660. Hard-10 exact full, gap 19680→3930. Hard-15 exact subprocess rejected at 16.584s; hinted and room-target phases retained 742, worst patient 83.8%. Peak reached configured memory cap but no direct OOM proof; near-full and comfort not entered for this large deficit. No causal attribution of regression to NearFull=4; keep mode experimental and retain NearFull=2 as best previously verified full-matrix configuration. Next investigate rejection/memory and preserve valid partial results before attempting a full matrix. Production remains 20s; no real DB, commit, push or deploy.

### Segment worker count and subprocess checkpoint experiment

Added opt-in SegmentWorkers (2/3/4, default 4), plus cgroup memory.events counters in benchmark reports. Three-worker NearFull=4/DayQuality=1 run hard15_segment_w3_near4_10_14_15: 775/777, 572/579, 774/777 (2121/2133); walls 27.843/28.425/27.811s; peaks 413.93/230.08/453.91 MiB. Zero max/oom/oom_kill events. All six certificates independently audited, input hashes matched. Lower memory did not preserve completeness; keep default four workers.

Added opt-in SegmentCheckpoint=1 under SegmentPartial. Increasing partial solutions from a single master assignment are sent as complete newline-delimited records to the private Go subprocess stdout buffer, not persisted or logged. On failure Go may recover the best well-formed complete record, then existing count checks and independent clinical validators apply. Truncated records are ignored; normal final result remains preferred. Parser unit test passed. This is not proof that an actual OOM recovery succeeds; no forced process-kill integration test yet.

Fresh run hard15_segment_checkpoint_w4_10_14_15 (NearFull=2, DayQuality=1, storage flags, 30s, 4 CPUs, 512 MiB): 777/777, 579/579, 777/777 (2133/2133), walls 19.113/22.644/23.033s, peak 433.91/270.73/481.57 MiB, gaps 3990/4200/4450 min. All six certificates independently audited; matching hashes and zero memory max/oom/oom_kill events. All three exact phases returned full schedules normally, so the checkpoint fallback was not demonstrated by this run. Configuration differs from preceding NearFull=4 run; no causal attribution of improvement to checkpoints. 38 Python tests, full Go tests, vet and diff check passed. Production unchanged; no clinical DB, commit, push or deployment. Next: forced interruption test of checkpoint recovery, then repeated complete matrices and memory-specific improvements.

### Real interruption test and fresh complete matrices (SegmentCheckpoint + DayQuality)

Opt-in Linux tests TestSegmentCheckpointInterruptedProcess and TestSegmentCheckpointRealSolverKill: five protocol/process cases passed (SIGKILL, deadline, invalid medical appointment, unterminated record, no record). For the actual SegmentDateTime test a test-only wrapper killed Python immediately after a real flushed checkpoint on hard-14, with no reference or search hint: recovered 495/579 after master round 1, 4 cuts; validateGeneratedCourse and jointAudit passed. This demonstrates recovery after a checkpoint, not before one. Added checkpointRecovered phase telemetry, without logging medical payloads. First Docker test command failed due to Windows native argument parsing; retry via sh -c passed. All 38 Python tests, full Go tests, vet and diff check passed.

Frozen fresh configuration: 30s, 4 CPUs, 512 MiB, ExtraCount=1, ResidualComfort=1, SegmentDateTime=1, SegmentActivate=1, SegmentCompulsory=1, SegmentPartial=1, SegmentCheckpoint=1, SegmentReuse=2, SegmentFixed=1, NearFull=2, DayQuality=1, HybridExact=0. Two suites sequentially, no code changes between them.

| Suite | Mandatory | Complete | Mean s | P90 s | Max s | Peak MiB | Gap min | OOM kills |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| hard15 | 7453/7488 | 14/15 | 8.471 | 24.070 | 29.787 | 512.00 | 29710 | 1 |
| independent15 | 5748/5748 | 15/15 | 6.359 | 15.603 | 23.002 | 484.52 | 72560 | 0 |

Combined 13201/13236 (99.7356%), 29/30, mean 7.415s, max 29.787s. All 60 new reference/result certificates independently re-opened and audited; 30 input SHA-256 fingerprints match previous storage full15 inputs. Hard-15 exact stage rejected at 15.936s; cgroup memory.max event count 108, oom 3, oom_kill 1, peak 512 MiB. Final 742/777, worst patient 83.784%; no recovered checkpoint. This confirms an OOM kill in that run, not the precise allocation or the reason for all earlier failures. No phase across the 30 courses used checkpoint fallback. The first full-matrix summary command failed because PowerShell 5.1 nested the JSON array inside @(); corrected analysis succeeded without rerunning any benchmarks or audits.

Equal-cardinality comparison with prior complete storage matrices: 29 courses, gap 175990 -> 92260 min (-47.58%); 23 improved, 5 equal, 1 worse. Do not treat this cross-run comparison as a per-patient nonworsening guarantee. Same-incumbent DayQuality telemetry from 26 accepted phases: 401130 -> 52180 min (-86.99%), with unchanged mandatory count and the existing no-worse-patient-day acceptance check. The protected ordinary cases remained full. The missing 35 appointments on hard-15 make the aggregate all-course gap comparison inappropriate as evidence of equal-count comfort improvement.

Artifacts: optimizer/hard15_results/hard15_segment_checkpoint_dayquality_full15 and independent15_segment_checkpoint_dayquality_full15. Retain best earlier storage configuration as reference; do not claim robust 100% or promote the experimental config solely from this run. Next priority: reduce peak memory of SegmentDateTime while preserving 4-worker search quality; investigate master/activated-day memory, earlier useful checkpoints, and adaptive resource budget. Production default 20s unchanged, no real DB, commit, push or deploy. Free C: 35.48 GiB, D: 109.28 GiB after audit, no active containers.

### SegmentMemory: compact master/daily model and native heap reclamation

Added opt-in SegmentMemory=1, which aliases the selection of a single legal segment to the existing date-presence variable; omits tautological capacity bounds, duplicate compulsory AMO sets, redundant whole-domain constraints and duplicate activated-day selection equations; releases build-only Python indices. SegmentMemory is intentionally excluded from hybrid-exact modes. SegmentMemory=2 adds Linux/glibc malloc_trim(0) between completed master rounds, never during native search. It requires the allocator function and fails explicitly if unavailable. SegmentProfile=1 records bounded numerical cgroup memory/current peak and model-size samples, including before-trim, before-master, after-master and after-days. Go accepts only known stage labels and numeric fields, without forwarding clinical stderr. Production defaults and clinical acceptance remain unchanged.

Frozen 30s / 4 CPU / 512 MiB / SegmentWorkers=4, SegmentDateTime=1, SegmentActivate=1, SegmentCompulsory=1, SegmentPartial=1, SegmentCheckpoint=1, SegmentReuse=2, SegmentFixed=1, NearFull=2, ExtraCount=1, ResidualComfort=1, DayQuality=1, SegmentProfile=1. Fresh control hard-15 with SegmentMemory=0: 777/777, wall 23.403s, peak 482.64 MiB, waiting 4330 min. Master initially 17887 variables / 34880 constraints; 6 rounds, final 21373 / 53777. Peak and retained memory grew over repeated master solves; this does not identify every native allocation.

| Mode | Case | Mandatory | Wall s | Peak MiB | Gap min |
|---|---|---:|---:|---:|---:|
| 1 | hard-10 | 777/777 | 18.585 | 405.61 | 4440 |
| 1 | hard-14 | 579/579 | 7.771 | 220.31 | 3840 |
| 1 | hard-15 | 777/777 | 17.416 | 426.34 | 5820 |
| 2 | hard-10 | 777/777 | 18.260 | 375.34 | 4470 |
| 2 | hard-14 | 579/579 | 8.033 | 207.78 | 3840 |
| 2 | hard-15 | 777/777 | 18.215 | 399.40 | 5600 |
| 2 | independent-09 | 626/626 | 15.138 | 382.04 | 6600 |
| 2 | independent-15 | 673/673 | 19.665 | 431.21 | 2660 |

Mode 1 hard15 target 2133/2133, then mode 2 hard15 target 2133/2133 and independent target 1299/1299 in separate sequential invocations with identical mode-2 flags. All 18 new reference/result certificates independently audited, matching input fingerprints. No OOM kill in these runs; mode 2 memory.max events zero. On hard-15 compact master initially 17586 variables / 31488 constraints; 5 rounds, final 19517 / 40516 for both modes. Trim lowered sampled cgroup memory.current by 48.79–187.71 MiB between rounds across five mode-2 cases; this is not a reduction in peak by that amount. Hard-15 mode 2 peak 17.25% below fresh control; wall 22.17% lower, gap increased (4330 to 5600), so not an across-all-criteria improvement. Three hard cases plus independent-09 meet the <=400 MiB target; independent-15 still 431.21 MiB and higher than previous full-matrix peak 369.8 MiB. All five below 20s observed wall at experimental 30s budget, NOT a validated 20s-budget run. Only targeted results; do not claim stable full-matrix completeness or guaranteed memory bound. 39 Python tests, targeted/full Go tests, vet and diff check passed. Initial standalone allocator symbol probe failed due to Windows native quoting, not allocator failure; actual mode-2 solves succeeded. Earlier checkpoint policy and protected prerequisite chains unchanged in this stage.

Artifacts: hard15_segment_memory_profile_control15, hard15_segment_memory_compact_10_14_15, hard15_segment_memory_trim_10_14_15, independent15_segment_memory_trim_09_15 (all under optimizer/hard15_results). Next: repeat complete matrices with SegmentMemory=2, including protected ordinary cases, assess repeatability and memory outliers before promotion; then explicit 20s-budget experiment. No real DB, commit, push or deployment. Free C: 35.447 GiB, D: 109.278 GiB.

### Complete matrices: SegmentMemory=2 and explicit offline 20-second trial

Two full 30-second-budget matrices completed consecutively without changing the solver or configuration: SegmentMemory=2, SegmentProfile=1, SegmentWorkers=4, SegmentDateTime=1, SegmentActivate=1, SegmentCompulsory=1, SegmentPartial=1, SegmentCheckpoint=1, SegmentReuse=2, SegmentFixed=1, NearFull=2, DayQuality=1, ExtraCount=1, ResidualComfort=1, HybridExact=0; 4 CPUs, 512 MiB, no network. Both matrices reached 13236/13236. All observed walls below 20s, but the configured budget was still 30s.

Added explicit shortTrial parameter to adaptiveCoursePreviewTrial, called only by the offline TestPlanted15Preview when ShortTrial=1; ordinary adaptiveCoursePreview always passes false. ShortTrial requires the exact 20s budget. It enables the experimental SegmentDateTime, NearFull, DayQuality and extra count policy, leaves 500ms final audit reserve, clips solver/child timeouts, reserves 2s in exact solver allocation, skips secondary comfort while below upper bound. No production default change. The 20s matrix was a new fresh search with the same solver flags and explicit ShortTrial=1, not re-use of prior solutions.

| Matrix | Mandatory | Complete | Mean s | Max s | Peak MiB | Gap min | OOM kills | Cases >400 MiB |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| 30s first | 13236/13236 | 30/30 | 5.689 | 18.983 | 430.92 | 96470 | 0 | 2 |
| 30s repeat | 13236/13236 | 30/30 | 5.676 | 19.393 | 430.77 | 94830 | 0 | 1 |
| 20s short trial | 13236/13236 | 30/30 | 5.792 | 18.487 | 399.50 | 98010 | 0 | 0 |

20s split: hard15 7488/7488, mean 6.076s, max 18.487s, peak 399.50 MiB, gap 27730 min; independent15 5748/5748, mean 5.507s, max 18.126s, peak 384.84 MiB, gap 70280 min. All 30 rows have budgetSeconds=20 and shortTrial=true; no wall above 20s. Three separate complete fresh matrices, 39708/39708 overall; do not combine or cherry-pick individual results. All 180 new certificates re-opened and independently audited; all 90 input hashes matched earlier complete storage baseline. No clinical data or external database access. Compared to earlier successful storage full matrix (mean 8.539s, max 27.937s, peak 487.26 MiB, gap 189050 min), 20s short trial reduces mean time and aggregate gap at equal appointment count. Cross-run gap comparison is not a per-patient nonworsening guarantee. Results are synthetic; this confirms the target on the tested matrix, not guaranteed completeness or latency on arbitrary clinical inputs. Short 20s configuration has one complete run, not a repeated 20s validation. Early checkpoint enhancement and fixed linked prerequisite chains remain open; ordinary protected cases are supported. Targeted Go tests, full Go tests, go vet and git diff --check passed after shortTrial change; Python solver unchanged since 39 passing tests. No commit, push, deploy. Free C: 35.397 GiB, D: 109.264 GiB after audits.

Artifacts: hard15_segment_memory_trim_full15, independent15_segment_memory_trim_full15, hard15_segment_memory_trim_repeat15, independent15_segment_memory_trim_repeat15, hard15_segment_memory_trim_short20_full15, independent15_segment_memory_trim_short20_full15. All under optimizer/hard15_results. Recommended experiment configuration SegmentMemory=2; production remains unchanged.

### Repeated explicit 20-second matrix

After the user stopped the unrelated AKOD containers, verified no active containers and ran the two suites sequentially. The initial attempted preflight had correctly blocked testing while AKOD was running; no unrelated containers were stopped by the benchmark. No solver or configuration changes. All settings except runName match the first short20 matrix, 30 input SHA-256 matches, all rows shortTrial=true and budgetSeconds=20.

| Suite | Mandatory | Complete | Mean s | Max s | Peak MiB | Gap min |
|---|---:|---:|---:|---:|---:|---:|
| Hard15 | 7488/7488 | 15/15 | 6.052 | 18.439 | 401.85 | 27460 |
| Independent15 | 5748/5748 | 15/15 | 5.430 | 18.031 | 376.69 | 70250 |
| Combined | 13236/13236 | 30/30 | 5.741 | 18.439 | 401.85 | 97710 |

Zero OOM or OOM kills, no wall above 20s. Hard-15 exceeded the 400 MiB target by 1.85 MiB (one of 30 cases). Both fresh short20 matrices together: 26472/26472, 60/60 full courses, maximum wall 18.487s, peak 401.85 MiB. Thus completeness and time are reproduced on these synthetic inputs, but strict <=400 MiB memory is not reproduced for every case. Compared with first short20 run, aggregate gap 98010 -> 97710 min; 7 courses improved, 21 unchanged, 2 worse. No guarantee of patient-level improvement across different runs. All 60 new certificates independently re-opened and audited, settings and hashes verified. git diff --check passed (existing line-ending warnings). No code changes or new full regression run; prior regression results remain recorded. Artifacts: hard15_segment_memory_trim_short20_repeat15, independent15_segment_memory_trim_short20_repeat15. No production, DB, commit, push or deployment changes. C: 35.374 GiB and D: 109.264 GiB free; no active containers at final verification.

### Linked protected pairs: complete 20-second control and trial, independent audit

Recovered both complete six-case matrices from disk after connector interruption. New synthetic workloads (six frozen linkedProtectedSpecs, independent seeds, constructive full witnesses), mandatory 2538 including 110 protected appointments. SegmentLinkedFixed=1 is opt-in with SegmentFixed=1 and SegmentDateTime; Go and Python separately check visible fixed target matching. Existing policy preserved: fixed targets require distinct earlier fixed preparations on the same day; generated targets use generated preparations only. Residual-plan rules may omit fully protected series; original full-plan protected/final audits remain necessary. No production changes, no claim to support arbitrary partially protected chains.

| Case | Mandatory | Control placed | Trial placed | Control wall s | Trial wall s | Trial peak MiB |
|---|---:|---:|---:|---:|---:|---:|
| linked-protected-01 | 174 | 165 | 174 | 17.990 | 2.388 | 97.12 |
| linked-protected-02 | 356 | 356 | 356 | 3.119 | 13.920 | 172.53 |
| linked-protected-03 | 394 | 364 | 394 | 17.489 | 4.885 | 148.55 |
| linked-protected-04 | 432 | 427 | 432 | 19.199 | 7.563 | 196.94 |
| linked-protected-05 | 565 | 554 | 563 | 19.650 | 17.398 | 232.18 |
| linked-protected-06 | 617 | 609 | 614 | 19.111 | 17.060 | 296.61 |

Control 2475/2538, 1/6 complete, mean 16.093s, max 19.650s, peak 249.34 MiB, worst residual patient 83.333%. Trial 2533/2538, 4/6 complete, mean 10.536s, max 17.398s, peak 296.61 MiB, worst residual patient 95.652%. Zero OOM kills in both series; six matching input hashes, all shortTrial=true, 20s. All 24 saved reference/result certificates reopened and audited, including original full-plan validation and combined protected/new jointAudit. Do not compare aggregate waiting at different cardinalities. At equal count case 02 gap 13370 -> 10520 min but wall increased 3.119 -> 13.920s. No promotion yet. Artifacts linked_protected_short20_control6 and linked_protected_short20_trial6.

Remaining deficits 2 and 3 on cases 05/06; both exact phases returned feasible partial schedules (523/525 and 598/601 residual, respectively). Existing coordinator skips near-full repair for fixed sessions and leaves insufficient residual time in these observed runs. This identifies a missing recovery opportunity, not proof that local repair will complete either case. Extended test-only TestPlanted15SavedNearFull to explicitly permit linked-protected suite only after eligibility and original full-plan audit; candidate must pass combined audit, accepts only higher count. Added Python unit test of near-full with immutable pair, weekly capacity and distinct new preparation. Full Go suite, vet, diff check passed before test-only extension; targeted Go compilation/witness/matching tests passed after, saved repair test correctly skipped without opt-in. All 41 Python unit tests passed in isolated 1 CPU / 256 MiB container; unrelated AKOD services left untouched. No new end-to-end solver policy change in this continuation. Planned two bounded saved-incumbent diagnostics (cases 05/06, cover mode) stopped at host memory preflight: free 1840192 KiB below 2500000 KiB threshold, AKOD active. No new diagnostic result directory or solver run. Next run those diagnostics in a free resource window; only if useful, test a separate opt-in fixed near-full policy with explicit reserve within 20s. Full fresh linked-protected repeat and original 30-case regression remain open. Do not interpret saved repair as fresh 20-second success. No DB access, commit, push, deploy or deletion of previous artifacts.

### FixedNearFull: controlled recovery and fresh expanded 20-second validation

After unrelated AKOD containers were stopped by the user, checked host memory (5248228 KiB free), disk preflight, and no active containers. Ran controlled saved-incumbent near-full-room cover repair (4 solver seconds, 2 workers, 6s subprocess timeout, Docker 2 CPUs / 512 MiB) on linked-protected-05 and -06. Residual 523/525 -> 525/525 in 2.235s (solver 1.105s), peak 248.33 MiB; 598/601 -> 601/601 in 1.859s (solver 1.061s), peak 183.06 MiB. Including protected rows: 563/565 -> 565/565 and 614/617 -> 617/617. No OOM; four saved certificates reopened and passed original full-plan and combined protected/new audits. Artifact linked_protected_saved_repair_05_06. This is a controlled repair of saved solver incumbents, NOT a new 20-second end-to-end search.

Added opt-in FixedNearFull=1, requiring ShortTrial=1, SegmentLinkedFixed=1 (and SegmentFixed=1), NearFull=2. For eligible fixed SegmentDateTime cases in the explicit short trial, reserve five seconds in the initial exact allocation instead of two; permit existing near-full-room full-demand cover repair for a deficit of 1..3, up to four solver seconds within remaining deadline. Keep protected rows as immutable occupancy and existing Go medical acceptance. Ordinary production behavior unchanged. No Python solver change; 41 Python tests already passed before this Go-only change. Targeted Go tests, full Go suite, vet, diff check passed after change.

| Fresh suite, all at 20s budget | Mandatory | Complete | Mean s | Max s | Peak MiB | Gap min |
|---|---:|---:|---:|---:|---:|---:|
| Linked protected | 2538/2538 | 6/6 | 5.068 | 10.690 | 405.42 | 75410 |
| Hard15 | 7488/7488 | 15/15 | 6.119 | 17.865 | 399.07 | 26420 |
| Independent15 | 5748/5748 | 15/15 | 5.368 | 18.166 | 381.12 | 68530 |
| Original matrix combined | 13236/13236 | 30/30 | 5.744 | 18.166 | 399.07 | 94950 |

Expanded fresh matrix 15774/15774, 36/36 complete, 35/36 <=400 MiB, max 18.166s, peak 405.42 MiB on linked-protected-06, no OOM kills. All 72 fresh reference/result certificates plus four controlled repair certificates independently re-opened and audited; input hashes match prior respective matrices. All six linked-protected cases completed in exact phase without invoking near-full repair. Thus the controlled repair is proven useful on saved incumbents, but fresh linked-protected success does NOT establish a causal benefit of the new reserve or demonstrate actual fixed-near-full recovery in the live coordinator. One independent15 near-full phase was recorded; see saved phase telemetry. Do not compare aggregate waiting across different cardinalities. Original 30-case same-count aggregate gap 97710 -> 94950 min relative to preceding 20s repeat, not a patient-level nonworsening guarantee. New six-case full run still needs repeatability and fresh end-to-end recovery evidence, plus protected-case comfort optimization (current quality paths intentionally exclude fixed appointments), peak-memory refinement and additional holdouts. No commit/push/deploy or clinical DB access; previous results preserved. Final free C:23.839 GiB, D:109.218 GiB; no active test containers.

Artifacts: linked_protected_short20_fixed_nearfull6, hard15_short20_fixed_nearfull_regression15, independent15_short20_fixed_nearfull_regression15 (under optimizer/hard15_results).

### FixedDayQuality, repeatability, protected endgame and three new holdouts

Repeated six linked-protected cases with the prior FixedNearFull=1 configuration at explicit 20s budget, unchanged solver/settings: 2538/2538, 6/6 complete, mean 5.225s, max 10.751s, peak 403.28 MiB, generated-only gap 74940 min; all 12 certificates reopened, hashes matched. Both complete six-case runs demonstrate repeatability on these inputs, but not a strict 400 MiB bound.

Added opt-in FixedDayQuality=1, requiring ShortTrial=1, SegmentLinkedFixed=1 and DayQuality=1. Daily optimization keeps every generated mandatory procedure/date assignment fixed; protected sessions remain immutable occupancy, and their exact start/end minutes are included in each same-course patient-day span, including off-grid minutes. Optional/unknown/invalid protected intervals are conservatively unsupported by the new quality path; existing validated incumbent retained. Python continues to enforce original legal start domains, room and patient exclusivity, relaxing-first and distinct generated prerequisites; no protected witness lending. Independent Go cpFixedComfortCompare includes the identical immutable protected rows on both sides, rejects altered daily assignments or any increase in a patient-day gap, and existing independent medical validation/fairness/count guards remain. Full-only, residual time only; defaults unchanged. New Python and Go unit tests verify fixed-aware gap, off-grid fixed intervals, rejection of optional protected interval and worsening wait. 42 Python tests, targeted/full Go tests, vet and diff check passed.

Fresh four-worker fixed-quality results at 20s (all six full):
| Case | Mandatory | Wall s | Peak MiB | Same-incumbent full mandatory gap before -> after min |
|---|---:|---:|---:|---:|
| 01 | 174/174 | 1.257 | 96.20 | 5950 -> 3110 |
| 02 | 356/356 | 6.681 | 170.38 | 10990 -> 3900 |
| 03 | 394/394 | 2.416 | 149.66 | 15860 -> 6060 |
| 04 | 432/432 | 3.897 | 198.13 | 10770 -> 580 |
| 05 | 565/565 | 9.996 | 263.12 | 22540 -> 5880 |
| 06 | 617/617 | 11.566 | 403.69 | 13440 -> 4310 |

2538/2538, mean 5.969s, max 11.566s, peak 403.69 MiB, generated-only aggregate gap 21330 min. Actual accepted fixed-aware quality phases total 79550 -> 23840 min (-70.03%). All six improved, no individual patient-day worsened relative to that run's incumbent, dates and counts unchanged. Do not equate the fixed-aware phase totals to generated-only benchmark waitingMinutes. Zero OOM. All 12 certificates reopened and hashes match. Artifact linked_protected_short20_fixed_dayquality6.

Memory profile case06 shows peak 423301120 bytes during fourth master solve (before quality). Separate three-worker diagnostic, same input and remaining flags: 617/617, wall 15.358s, peak 370.57 MiB, exact residual 598/601 then near-full-room OPTIMAL 601/601 in 1.843s, then accepted fixed-aware quality 15370 -> 4140 min. This is actual fresh end-to-end fixed near-full recovery, not a saved repair. Both certificates audited, hash matched, zero OOM. Three-worker memory/time tradeoff promising for this case only; keep four workers as general reference, no case-ID routing. Artifact linked_protected_short20_fixed_dayquality_w3_case06.

Expanded linkedProtectedSpecs from six to nine, preserving cases 1..6; three new preselected workloads/seeds, same constructive generator (not a clinical population sample), 1306 mandatory incl 42 protected. Validated witnesses before evaluating, no witness hints. Fresh holdout 4-worker FixedDayQuality=1, 20s:
| Case | Mandatory | Wall s | Peak MiB | Fixed-aware quality min |
|---|---:|---:|---:|---:|
| 07 | 266/266 | 2.797 | 133.48 | 9160 -> 5010 |
| 08 | 469/469 | 12.735 | 276.83 | 10200 -> 1160 |
| 09 | 571/571 | 10.795 | 273.05 | 22910 -> 4040 |

1306/1306, all three full, max 12.735s, peak 276.83 MiB, total fixed-aware gap 42270 -> 10210 min (-75.85%); all six certificates independently audited incl combined protected/generated audit. Zero OOM. Artifact linked_protected_short20_fixed_dayquality_holdout3. Nine distinct linked cases with same four-worker fixed-quality configuration, two sequential runs: 3844/3844, 9/9, max 12.735s, peak 403.69 MiB; same-incumbent gap 121820 -> 34050 min (-72.05%). Do not substitute the three-worker case06 into this four-worker result. 32 new certificates across repeat6, quality6, worker diagnostic1, holdout3 passed. Original 30-case matrix was not re-run after FixedDayQuality change; next verify integrated regression on original matrix, repeat holdouts, investigate general memory strategy and full production review before any enablement. No DB access, commit, push or deployment; free C:23.839 GiB, D:109.191 GiB, no active test containers.


### FixedDayQuality regression and adaptive worker experiment

Frozen four-worker FixedDayQuality=1 configuration from preceding section, explicit offline 20s budget, SegmentAdaptiveWorkers=0. Sequential fresh regression of original 30 cases plus repeat of three new linked holdouts:

| Suite | Mandatory | Complete | Mean s | Max s | Peak MiB | Generated-only gap min |
|---|---:|---:|---:|---:|---:|---:|
| Hard15 | 7488/7488 | 15/15 | 6.039 | 17.956 | 398.39 | 25900 |
| Independent15 | 5748/5748 | 15/15 | 5.507 | 18.295 | 418.50 | 39940 |
| Original matrix | 13236/13236 | 30/30 | 5.773 | 18.295 | 418.50 | 65840 |
| Linked holdouts repeat 07..09 | 1306/1306 | 3/3 | 8.202 | 12.333 | 275.50 | 9420 |

33/33 complete, 14542/14542; all within 20s, one >400 MiB (Independent-09). Zero OOM kills. All 66 certificates independently reopened, matching inputs. Original 30 same-count generated-only aggregate gap 94950 -> 65840 min relative to previous FixedNearFull regression (-30.66%); cross-run comparison not individual-day monotonicity evidence. Holdouts repeat same-incumbent fixed-aware 42460 -> 10080 min (-76.26%); no patient-day worsened within accepted quality phases. First and repeated holdout runs both 1306/1306. Do not mix generated-only aggregate and fixed-aware phase totals. Artifacts hard15_short20_fixed_dayquality_regression15, independent15_short20_fixed_dayquality_regression15, linked_protected_short20_fixed_dayquality_holdout_repeat3.

Added separately gated SegmentAdaptiveWorkers=1 (ShortTrial=1, SegmentMemory=2, SegmentWorkers=4, HybridExact=0; runner also requires SegmentProfile=1). Start 4 workers. Between master rounds, after allocator trim, estimate next cgroup peak = current bytes + max(0, previous cumulative high-water minus previous before-solve bytes) * max(1, variable growth ratio, constraint growth ratio) * 1.20. If forecast >400 MiB, downgrade permanently to 3 workers; missing sample means no forecast. This is a conservative heuristic, NOT a memory cap or a guaranteed predictor. No case/ID/procedure-specific routing; no interruption of native solve or model relaxation, existing deadline/clinical checks remain. Numerical telemetry includes workers-3/4 stage; defaults unchanged. Forecast margin chosen experimentally using previous profiles, not an independently validated policy. Unit forecast test passed.

Targeted adaptive trial, same 20s budget and remaining flags; round numbers zero-based:
| Case | Mandatory | Wall s | Peak MiB | First 3-worker round |
|---|---:|---:|---:|---:|
| hard-10 | 777/777 | 18.059 | 373.14 | none |
| hard-15 | 777/777 | 18.532 | 360.94 | 4 |
| independent-09 | 616/626 | 18.820 | 368.73 | 1 |
| independent-15 | 673/673 | 18.382 | 340.96 | 3 |
| linked-protected-06 | 617/617 | 15.454 | 380.02 | 3 |
| linked-protected-08 | 469/469 | 12.305 | 275.88 | none |

3929/3939 (99.746%), 5/6 complete; peak 380.02 MiB, max 18.820s, zero OOM kills. Independent-09 exact 616/626, hinted 616/626; no near-full opportunity (deficit 10). All 12 adaptive reference/result certificates passed independent audits, but valid partial schedules are not complete. Linked-06 again used actual fixed near-full repair (598 -> 601 residual in 1.717s) followed by quality 15370 -> 4140 min. Hard-15 and independent-15 recovered two each through ordinary near-full; hard-10 recovered one without downgrade. Adaptive mode reduced memory in several large cases but sacrificed count and increased wall on Independent-09. REJECT promotion; retain four-worker baseline (SegmentAdaptiveWorkers=0). No full adaptive matrix attempted. Artifacts hard15_short20_adaptive_workers_target2, independent15_short20_adaptive_workers_target2, linked_protected_short20_adaptive_workers_target2. All 78 certificates and 39 input hashes verified. Initial summary script nested JSON arrays for linked worker comparisons and stopped after audit; corrected direct file comparison confirmed both SHA matches, no benchmark or certificate loss. 43 Python unit tests, targeted/full Go tests, vet and diff check passed. Existing line-ending warnings only. Free C:23.792 GiB, D:109.178 GiB, no active test containers.

Readiness review (offline only): best tested candidate remains 4-worker SegmentMemory=2, SegmentDateTime/Activate/Compulsory/Partial/Checkpoint/Reuse=2, SegmentFixed/LinkedFixed/FixedNearFull/DayQuality/FixedDayQuality=1, NearFull=2, ShortTrial=1, ExtraCount/ResidualComfort=1, HybridExact=0, SegmentAdaptiveWorkers=0. Original 30 all full in latest regression; nine distinct linked courses all full in preceding fixed-quality runs, three holdouts repeated. These are separate runs, not a single new 39-case run. 400 MiB is a target, not a proven cap; 512 MiB isolated container with one scheduler process is the tested resource envelope. No automatic production enablement: ordinary adaptiveCoursePreview always calls trial with shortTrial=false; simply setting env flags does not activate the full short trial. Existing final Go validation and fallback retained; solver stdout private, numeric profile fields only, no raw experimental stderr in HTTP response. SegmentMemory=2 currently requires malloc_trim; cgroup telemetry Linux-specific. Before rollout, explicitly verify deployment runtime/dependency compatibility, API integration (preview/commit separation, permissions and immutable protected sessions, optional/unknown fixed interval fallback, cancellations), bounded concurrent requests and aggregate memory/CPU budgets under load, sanitized representative workload including difficult/unsupported inputs, latency including full HTTP/database path, independent final audits and rollback to existing path. No real database, commit, push, deployment, or deletion of previous results. No general production readiness claim.
