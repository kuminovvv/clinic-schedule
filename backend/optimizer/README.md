# Планировщик расписания: production и CP-SAT Preview

## Обычная генерация

- Запрос генерации без `preview=true` всегда использует Fast Go.
- Переключателя `CLINIC_COURSE_OPTIMIZER` больше нет. Старую переменную окружения Preview entrypoint отклоняет.
- Python и OR-Tools не запускаются при обычной генерации. Выбор дат и времени выполняется по текущим данным курса, каталога, календаря, отсутствий и занятости.
- Поиск использует воспроизводимую последовательность, производную от входных данных; фиксированный benchmark seed в рабочем планировщике не применяется.
- Fast Go — эвристический алгоритм: он проверяет ограничения, но не доказывает глобальную оптимальность найденного расписания.

## Изолированный CP-SAT Preview

CP-SAT Preview — отдельный read-only сервис, а не альтернативный режим обычной генерации.

- Сборка: `backend/Dockerfile.cpsat-preview`.
- Запуск допускается только с `CLINIC_PREVIEW_ONLY_SERVER=1`, `CLINIC_COURSE_PREVIEW_OPTIMIZER=adaptive-cp-sat`, отдельно подготовленной БД с правами только на чтение и смонтированным `CLINIC_SHADOW_AUTH_FILE`.
- При старте Preview пропускает миграции и заполнение каталога. Он принимает только `preview=true`, не сохраняет назначения и не публикует отчёты.
- Обычный production backend не содержит Python/OR-Tools. Preview image копирует явный allowlist из девяти необходимых Python-модулей, включая отдельный `cpsat_validation.py`; offline-диагностика `cpsat_grid_exact.py`, benchmark-модули, тесты и эталонные наборы в него не входят.
- Preview image не публикуется и не разворачивается автоматически workflow релиза. Для shadow-испытаний требуется отдельное решение о запуске.

`backend/Dockerfile.cpsat-experiment` предназначен только для локальных исследований. Не использовать его как production или shadow release image.

## Локальный запуск обычного backend

Из корня репозитория:

```powershell
docker compose up -d db
powershell -NoProfile -ExecutionPolicy Bypass -File backend\setup-local.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File backend\run-local.ps1
```

`backend/run-local.ps1` загружает `backend/.env.local` и запускает обычный Go backend. Для этого режима Python-окружение и `CLINIC_OPTIMIZER_SCRIPT` не нужны.

## Проверки

```powershell
go -C backend test ./...
go -C backend vet ./...
```

Python-модули и эталонные сценарии проверяются отдельно в изолированном Preview test container. Тестовые данные остаются в `backend/optimizer` и не копируются в runtime image.
