# Plan — go-test-explorer: интерактивный TUI Test Explorer для Go

## Overview
- Создание с нуля production-ready CLI-приложения: интерактивный Test Explorer в терминале,
  вдохновлённый Testing view расширения VS Code Go.
- Проблема: в терминале нет удобного способа видеть дерево тестов пакета, запускать точечно
  один тест/пакет и читать вывод прогонов без ручных `go test -run ...` команд.
- Интеграция: автономный CLI-инструмент, запускается в корне любого Go-модуля; сам проект
  не является зависимостью других проектов.
- Session docs: `docs/agentic/20261015-test-explorer/` (brainstorm.md, planning.md, needs-documenting.md)

## Context (from discovery)
- Files/components involved:
  - `cmd/go-test-explorer/main.go` — входная точка, флаги, запуск bubbletea-программы
  - `internal/runner/` — discovery (`go test -list`) и execution (`go test -json -run ...`)
  - `internal/tree/` — иерархическое дерево пакетов/тестов/подтестов со статусами
  - `internal/tui/` — модель/update/view: левая панель (дерево), правая панель (вывод), статус-бар
- Related patterns found: Elm-архитектура bubbletea (Model/Update/View), streaming через
  `tea.Cmd` и каналы; отмена через `context.Context`.
- Dependencies: `github.com/charmbracelet/bubbletea`, `github.com/charmbracelet/lipgloss`
  (и их минимальные зависимости); остальное — stdlib.

## Constraints
- Стек строго: `github.com/charmbracelet/bubbletea`, `github.com/charmbracelet/lipgloss`,
  стандартная библиотека. Никаких других внешних зависимостей (bubbles не подключаем,
  рисуем сами; `go mod tidy` может добавить транзитивные зависимости charmbracelet — это
  допустимо, прямых импортов кроме двух быть не должно).
- MVP из ТЗ: discovery, дерево, запуск по Enter, стриминг вывода, цветовые статусы, abort.
  Без coverage, без watch-режима.
- Подтесты (t.Run) отображаются динамически по ходу прогона; отдельный подтест можно запустить.
- Discovery через `go test -list '.*' ./...` (построчный stdout), execution через
  `go test -json -run <regexp>` для точечных прогонов и `go test -json ./...` для всех.
- Отмена прогона: Esc/Ctrl+C прерывает текущий `go test` через context cancellation
  (kill process group, чтобы убить и дочерние процессы компиляции/тестов).
- UI не должен блокироваться во время выполнения тестов: всё через tea.Cmd/каналы.
- Цвета: зелёный pass, красный fail, жёлтый running, серый/тусклый not run.
- Правая панель: follow-режим автоскролла, PageUp/PageDown перехватывают прокрутку,
  возврат follow при достижении низа.
- Никаких внешних зависимостей кроме bubbletea/lipgloss и их транзитивных.
- Код и комментарии на английском; ответы пользователю — на русском.

## Development Approach
- **testing approach**: Regular (код + тесты в каждой задаче)
- Complete each task fully before the next
- Small, focused changes
- Every task MUST include new/updated tests for its code changes
- The verify gate must be green before the next task starts
- Never delete, skip or weaken existing tests to make a task pass
- Update this plan file when scope changes during implementation

## Testing Strategy
- **unit tests**: обязательны для каждой задачи: runner (парсинг JSON-событий, discovery,
  сборка -run regexp), tree (вставка узлов, статусы, видимые строки, курсор, expand/collapse),
  tui (update-логика клавиш, переходы состояний).
- **e2e / integration**: ручная проверка на тестовом фикстурном модуле (внутренний `testdata/`
  модуль с проходящим, падающим тестом и подтестами); smoke-запуск бинарника с `--help`.

## Verification
- Gate: `.llm/verify.json` — build · vet · test
- The orchestrator runs the gate after every task and before reviews (step 4.5); a task is done
  only when its checkboxes are `[x]` and the gate is green
- Tasks that are red by design (TDD: tests before code) say so explicitly:
  `(fails until Task N)`

## Progress Tracking
- Mark completed items with `[x]` immediately when done
- Add newly discovered tasks with a `+` prefix
- Document blockers with a `!` prefix

## Solution Overview
- Выбранный подход: классическая Elm-архитектура bubbletea. Runner-сервис выполняет `go test`
  как дочерний процесс с `-json`, парсит поток событий `test2json` и шлёт типизированные
  события в канал; TUI-модель читает их через `tea.Cmd`, слушающий канал. Дерево — отдельный
  чистый пакет без зависимостей от TUI, тестируемый изолированно.
- Ключевые решения:
  1. Discovery: `go test -list '.*' ./...` — построчный stdout: строки `pkg (0 tests)`-заголовки
     и имена тестов. Отдельные пакеты без тестов не показываем.
  2. Execution: `go test -json -run '^$'`-подобные точечные паттерны: для одного теста
     `-run '^(TestName)$'`; для пакета — все его тесты; для «всех» — без -run.
     Для подтеста: `-run '^(Parent)$/^(Sub)$'` с экранированием слэшей в именах.
  3. События runner'а — типизированный канал `<-chan Event`, TUI через `waitForActivity`
     cmd-паттерн не блокирует event loop.
  4. Отмена: exec.CommandContext + Setpgid + syscall.KILL на process group (POSIX), на иных
     платформах — CommandContext kill.
  5. Правая панель: текстовый буфер последнего/текущего прогона выбранного узла;
     follow-скролл.
  6. Статусы узлов: NotRun/Running/Passed/Failed/Skipped(для подтестов, не попавших в -run).
  7. Ctrl+C и Esc: если идёт прогон — отменить; если нет — Ctrl+C выходит, Esc сбрасывает
     выделение/ничего не делает (не закрывает приложение случайно).

## Technical Details

### Data structures

```go
// internal/tree/tree.go
type Status int // StatusNotRun, StatusRunning, StatusPassed, StatusFailed, StatusSkipped

type NodeKind int // KindPackage, KindTest, KindSubtest

type Node struct {
    ID       string   // уникальный ключ: "pkg::Test::Sub"
    Kind     NodeKind
    Name     string   // отображаемое имя (последний сегмент)
    FullName string   // для -run: Test/Sub
    PkgPath  string
    Status   Status
    Expanded bool
    Parent   *Node
    Children []*Node
    hidden   bool     // служебное
}

type Tree struct { Root *Node; Cursor *Node }

// методы: SetPackages(pkgs []string, tests map[string][]string), InsertSubtest(pkg, parent, name),
// SetStatus(id, status), VisibleNodes() []*Node, MoveCursor(delta), ToggleExpand(node),
// Find(id), Reset statuses и т.д.

// internal/runner/runner.go
type Target struct {
    Pkg string // package path (positional arg to go test)
    Run string // -run regexp; empty = all tests in the package
}

type EventKind int // EventTestStarted, EventTestPassed, EventTestFailed, EventTestSkipped,
                   // EventOutput, EventRunFinished, EventRunError
                   // (EventPackageDone was in the original plan but was dropped
                   //  during implementation: package-level pass/fail/skip events
                   // from test2json are intentionally not surfaced — package
                   //  status is derived from test events via Tree.StatusOf.)

type Event struct {
    Kind    EventKind
    Pkg     string
    Test    string // полное имя с родителями: TestParent/Sub
    Line    string // для EventOutput
    Err     error  // для EventRunError
    ExitErr error  // для EventRunFinished
}

type Runner struct { /* cmd, cancel, events chan, wg */ }
func New(workDir string) *Runner
func (r *Runner) Discover(ctx context.Context, dir string) (pkgs []string, tests map[string][]string, err error)
func (r *Runner) Run(ctx, targets []Target) error   // асинхронно, события в r.Events()
func (r *Runner) Events() <-chan Event
func (r *Runner) Running() bool

// internal/tui/model.go
type runState int // stateIdle, stateRunning

type Model struct {
    tree      tree.Tree
    runner    *runner.Runner
    out       output.Buffer   // ЕДИНЫЙ глобальный буфер активного/последнего прогона;
                              // правая панель всегда показывает его. Очищается при старте
                              // нового прогона. (MVP: без per-node буферов.)
    state     runState
    width, height int
    focus     pane // left/right
    err       error
    ...
}
```

### Processing flow

1. Старт: Discover в tea.Cmd → SetPackages → дерево готово (все collapsed, кроме верхнего уровня).
2. Enter на узле: строится список Target (узел + все его тестовые потомки) → Runner.Run →
   статусы target'ов меняются на Running → события потоком обновляют дерево и глобальный
   буфер вывода (правая панель всегда показывает его).
3. События: EventTestStarted → StatusRunning (подтест вставляется в дерево при первом
   EventTestStarted); EventTestPassed/Failed/Skipped → статус точно того узла, чьё имя
   совпало с Test из события; EventOutput → append в глобальный буфер; EventRunFinished →
   stateIdle, итог в статус-баре.
4. Esc/Ctrl+C во время прогона: cancel → process group killed → EventRunError
   "run: canceled" + EventRunFinished с non-nil ExitErr → незавершённые Running
   узлы возвращаются в NotRun (ResetToNotRun, только для Running) — но ТОЛЬКО
   если run был отменён пользователем (m.userCanceled=true). Нормально
   завершённый (даже с ошибкой) run статусы не трогает.
5. Отрисовка: левая панель — visible nodes с иконками статуса; правая — окно глобального
   буфера; статус-бар — состояние, число pass/fail, кейбинды.

### Статусы узлов (единое правило)

- Статус теста/подтеста хранится на самом узле и ставится только событием с точно
  совпадающим полным именем (`Test` из test2json: `TestParent/Sub`). Промежуточные
  родительские узлы подтестов (когда t.Run создаёт вложенность `a/b`) — обычные тестовые
  узлы; их статус приходит обычными событиями.
- **Никакой пропагации статуса на потомков.** "Каскад" в SetStatus отсутствует.
- Статус пакетного узла НЕ хранится: он вычисляется при отрисовке (helper `Tree.StatusOf`):
  Failed, если хоть один дочерний тест Failed; иначе Running, если хоть один дочерний
  Running; иначе Passed, если все дочерние тесты имеют терминальный статус (Passed/Failed/
  Skipped) и их ≥ 1 (в т.ч. пакет, где все дети Skipped → Passed); иначе NotRun (в т.ч.
  смешанные терминальные + NotRun дети → NotRun).
- CountByStatus считает только тестовые узлы (KindTest/KindSubtest) — используется
  статус-баром ("Passed N / Failed N").

### Точечный запуск (-run regexp)

Target'ы строятся из узла дерева в Task 4 по правилам; Runner (Task 2) только склеивает
их в аргументы `go test`. Один вызов `go test -json` на все Target'ы.

- Тест: `Target{Pkg: "...", Run: "^(TestX)$"}`
- Подтест: `-run '^(TestX)$/^(Sub)$'` — каждое имя в своём сегменте оборачивается в
  `^(...)$`, сегменты имени (`TestX`, `Sub`, `a`, `b`) экранируются `regexp.QuoteMeta`.
  Пример: тест `TestX` с подтестом `a/b` → `-run '^(TestX)$/^(a)$/^(b)$'`.
- Пакет: `Target{Pkg: "...", Run: "^(T1|T2|...)$"}` — union всех ВЕРХНЕУРОВНЕВЫХ тестов
  этого пакета, каждое имя через QuoteMeta, склеено `|`.
- Все: `Target{Pkg: "./...", Run: ""}` (пустой Run = без -run).
- Несколько Target'ов: один вызов `go test -json -run '<union всех Run через |>' <pkgs...>`.
  Одним -run на несколько пакетов — это нормально: лишние имена тестов в union для
  другого пакета не совпадут и просто не запустятся там. Позиционные аргументы —
  только пакеты из Target'ов (dedup, sorted).

## Implementation Steps

### Task 1: Каркас проекта, runner: discovery

**Files:**
- Create: `go.mod` (уже есть), `cmd/go-test-explorer/main.go` (временный, собирается)
- Create: `internal/runner/runner.go`, `internal/runner/discover.go`
- Create: `internal/runner/discover_test.go`, `internal/runner/testdata/` (фикстурный модуль)

- [x] `go mod tidy` после добавления bubbletea/lipgloss; `main.go` выводит версию и выходит
      (заглушка, чтобы пакет собирался)
- [x] `Discover(ctx, dir)`: запускает `go test -list '.*' ./...` в dir; парсит построчно stdout
      через `parseListOutput`: имена тестов каждого пакета буферизуются до summary-строки,
      которая закрывает их — `ok  <path>\t<time>` атрибутирует буфер пакету по path (второе
      таб-разделённое поле); строки вида `?  <path>` и `FAIL`/`#` (build noise) либо не
      несут имён, либо сбрасывают буфер без атрибуции, чтобы пакет с ошибкой сборки не
      "украдал" имена соседнего. Возвращает отсортированный список пакетов и map pkg → test names
- [x] Обработка ошибок: nonzero exit (нет тестов — не ошибка), stderr в error
- [x] Тесты: фикстурный модуль в `internal/runner/testdata/fakemod/` (go.mod + проходящий тест,
      падающий тест, скипнутый тест, тест с t.Run-подтестами, в т.ч. вложенными a/b,
      TestSleeps — долго спящий тест для детерминированных abort/cancel-сценариев);
      Discover на нём: правильные имена пакетов и списки тестов; пустой модуль без тестов не
      считается ошибкой; ошибка при несуществующей директории. Фикстуры резолвятся
      относительно директории тест-файла (единая конвенция для всех задач).
- [x] run the task's tests - must pass before next task

### Task 2: runner: execution с JSON-событиями и отменой

**Files:**
- Create: `internal/runner/run.go`, `internal/runner/events.go`
- Create: `internal/runner/kill_unix.go`, `internal/runner/kill_windows.go`
- Create: `internal/runner/run_test.go`
- Modify: `internal/runner/runner.go` (конструктор, канал событий, Running())

- [x] Типы Event/EventKind, Target; канал событий (буферизованный, 256)
- [x] `Run(ctx, targets)`: собирает из targets единый -run regexp (union всех Run через `|`,
      каждый Run уже в форме `^...$`; пустой Run = без -run) и dedup-sorted список пакетов;
      exec `go test -json -run <re> <pkgs...>` с `Setpgid`; reader-горутина декодирует
      json.Decoder поток test2json событий (Action: run/pass/fail/skip/output, Test, Package,
      Output) и транслирует в Event; по завершении шлёт EventRunFinished
- [x] Отмена: cancel контекста убивает process group; файлы с build-тегами:
      `internal/runner/kill_unix.go` (Setpgid + syscall.KILL(-pgid)) и
      `internal/runner/kill_windows.go` (Process.Kill)
- [x] Некорректный JSON в потоке — пропуск строки, не падение; ошибки декодера — EventRunError
- [x] Тесты: запуск на фикстурном модуле — порядок/содержимое событий для проходящего,
      падающего, скипнутого теста и подтестов; отмена контекста останавливает процесс
      (Run возвращает, приходит EventRunFinished); Run при уже идущем прогоне — ошибка
      (валидация на уровне unit-теста: второй Run в том же процессе во время первого).
      Фикстуры резолвятся относительно директории тест-файла (единая конвенция для всех
      задач: путь от файла теста к `testdata/fakemod`, не от cwd).
- [x] run the task's tests - must pass before next task

### Task 3: tree: модель дерева

**Files:**
- Create: `internal/tree/tree.go`
- Create: `internal/tree/tree_test.go`

- [x] Типы Status, NodeKind, Node, Tree; SetPackages строит корневые узлы пакетов с детьми-тестами
- [x] InsertSubtest(pkg, parentFullName, name): создаёт цепочку промежуточных узлов по `/`
      в имени; идемпотентна. Разделена над общими частями с InsertTest через chainNode (общий
      builder цепочки узлов от пакета)
- [x] InsertTest(pkg, name): вставка верхнего уровня тест-узла (KindTest) под пакетом pkg
      (создаёт узел пакета, если его нет) — для имён, которые не нашлись при discovery,
      чтобы TUI мог создать такой тест "на лету" по ходу прогона; идемпотентна
- [x] SetStatus по ID: ставит статус ТОЛЬКО узлу с точным ID; никакой пропагации на потомков
      (см. "Статусы узлов"); статус пакета не хранится, а вычисляется helper'ом StatusOf
      (Failed > Running > Passed/терминальные > NotRun по детям)
- [x] VisibleNodes (с учётом Expanded), MoveCursor (пропуск пустого списка), ToggleExpand,
      Find, ResetToNotRun (возвращает в NotRun только узлы в статусе Running — для отменённого
      прогона), CountByStatus (только тестовые узлы)
- [x] Тесты: построение из SetPackages; вставка вложенных подтестов (a/b/c); expand/collapse
      влияет на VisibleNodes; курсор на границах; ResetToNotRun возвращает все статусы
- [x] run the task's tests - must pass before next task

### Task 4: tui: модель, update, view

**Files:**
- Create: `internal/tui/model.go`, `internal/tui/update.go`, `internal/tui/view.go`
- Create: `internal/tui/keys.go`, `internal/tui/output.go`, `internal/tui/styles.go`
- Create: `internal/tui/update_test.go`, `internal/tui/output_test.go`
- Modify: `cmd/go-test-explorer/main.go` (реальный запуск tea.NewProgram)

- [x] output.Buffer: Append(line), View(width,height) с окном, follow-флаг, PageUp/PageDown,
      auto-follow возврат при прокрутке до низа; тесты на окно и follow
- [x] Model: инициализация с runner; Init → discovery cmd; Update обрабатывает: WindowSize,
      ключи (up/down/j/k, left/right/space, enter, esc, ctrl+c, pgup/pgdn, tab — фокус панелей,
      r — run all), события runner'а (через waitForActivity cmd-паттерн)
- [x] Enter: сбор targets из узла по правилам "Точечный запуск" (тест → `^(Name)$`; подтест →
      сегменты `^(TestX)$/^(a)$/^(b)$` c QuoteMeta; пакет → union верхнеуровневых имён;
      корень/всё → `./...` с пустым Run); блокировка повторного запуска при Running
- [x] Отображение: левая панель — VisibleNodes, иконка статуса и цвет (styles.go: зелёный/
      красный/жёлтый/серый), статус пакета через Tree.StatusOf, отступы по глубине,
      expand-стрелки; правая панель — окно ЕДИНОГО глобального буфера прогона (Append на
      каждый EventOutput; очистка при старте нового прогона); статус-бар — состояние
      (Idle/Running/Passed N/Failed N из CountByStatus) и кейбинды
- [x] Abort: esc/ctrl+c при Running → cancel → по EventRunFinished незавершённые
      Running узлы → NotRun (только если run был отменён пользователем:
      m.userCanceled=true; нормально завершённый run статусы не трогает)
- [x] Тесты: update-логика (навигация, toggle, запуск при Idle/блокировка при Running,
      обработка событий меняет статусы дерева), output view
- [x] run the task's tests - must pass before next task

### Task 5: Сборка всего, интеграционная проверка, README

**Files:**
- Create: `internal/tui/integration_test.go` (полный цикл на фикстурном модуле: discovery →
  run → события → финальные статусы дерева; abort-сценарий)
- Modify: `README.md` (полный: установка, сборка, использование, кейбинды, скриншот ASCII)
- Modify: `cmd/go-test-explorer/main.go` (флаг -dir, по умолчанию cwd)

- [x] main: флаг `-dir` (корень модуля, по умолчанию текущая), обработка ошибок Discover,
      корректный код выхода
- [x] Интеграционный тест: end-to-end цикл без отрисовки (модель + runner + фикстурный модуль)
- [x] README: описание, установка/сборка, использование, таблица кейбиндов, ограничения MVP
- [x] run the task's tests - must pass before next task

### Task 6: Verify acceptance criteria

Проверяется по чек-листу (объективно, каждая строка — либо найдена в кодe/тестах, либо нет):

- [x] `go test -list`-discovery показывает пакеты и их тесты (Task 1 тесты) — evidence:
      internal/runner/discover_test.go:TestDiscoverFixtureModule (pkgs pkg1/pkg2, test lists,
      pkgnotests excluded) and TestDiscoverEmptyModule
- [x] Enter запускает тест, пакет и подтест по правилам "Точечный запуск" — проверка Task 2/4
      тестов покрывает все три случая (тест/пакет/подтест, а не прогон) — evidence:
      internal/tui/update_test.go:TestTargetsForRules (test `^(TestWithSubtests)$`; subtest
      `^(TestWithSubtests)$/^(a)$/^(b)$`; package union `^(TestWithSubtests|TestB)$`),
      TestTargetsForQuoteMetaEscapes; runner side internal/runner/run_test.go:TestRunSubtestOnly,
      TestBuildArgs
- [x] Вывод стримится в правую панель в реальном времени (глобальный буфер, EventOutput;
      Task 4 тесты) — evidence: internal/tui/output_test.go:TestOutputBufferAppendKeepsFollowing
      (follow on append), TestOutputBufferPageUpFreezesFollow (window slides as lines append),
      updates update_test.go:TestEventProcessingUpdatesTreeAndBuffer (EventOutput → out.Lines()),
      TestRunAllAppendsEventsToBuffer
- [x] Цвета статусов: зелёный/красный/жёлтый/серый (styles.go, Task 4 тест на классы стилей) —
      evidence: internal/tui/styles.go (colPassed=2 green, colFailed=1 red, colRunning=3 yellow,
      colNotRun=8 gray) + internal/tui/styles_test.go:TestStatusStyleClasses and
      TestStatusIconClasses (added in Task 6; no prior style-class test existed — see deviation)
- [x] Esc/Ctrl+C во время прогона отменяет его, Running-узлы возвращаются в NotRun
      (Task 5 integration-тест, abort-сценарий) — evidence:
      internal/tui/integration_test.go:TestIntegrationAbortResetsRunningToNotRun (after cancel,
      no test/package left Running); update_test.go:TestEscCancelsWhenRunningNoopWhenIdle,
      TestCtrlCQuitsWhenIdleCancelsWhenRunning; runner run_test.go:TestRunCanceledContext
- [x] Повторный запуск при идущем прогоне заблокирован (Task 2: Run при Running — ошибка;
      Task 4: Update игнорирует Enter при Running) — evidence: internal/runner/run_test.go:
      TestRunWhileRunningFails; internal/tui/update_test.go:TestEnterRunsWhenIdleAndBlocksWhenRunning
      (second Enter returns nil cmd, state stays running)
- [x] Пустой модуль без тестов не ломает discovery (Task 1 тест; Task 5 проверяет UX) —
      evidence: internal/runner/discover_test.go:TestDiscoverEmptyModule (nil-error, empty
      non-nil results); pkgnotests exclusion asserted in TestDiscoverFixtureModule
- [x] Нет coverage и watch — в коде отсутствуют (проверка grep'ом) — evidence:
      `grep -ri "coverage\|watch" --include="*.go" internal/ cmd/` returned zero matches
- [x] run the full verify gate (`verify-gate.py run`) - green — evidence: verify-gate.py run
      → status pass (build/vet/test all pass), .llm/verify/last.json
- [x] verify edge cases: пустой модуль (Task 1/5), abort (Task 5 integration),
      повторный запуск (Task 2/4) — каждая строка выше ссылается на место покрытия — evidence:
      each line above names the exact test/function covering it

### Task 7: Update documentation
- [x] update README / CLAUDE / AGENTS / project docs if needed
- [x] verify `.llm/manifest.json` matches the final layout (update only on deviation)
- [x] move this plan to `docs/plans/completed/` (create the directory) when execution finishes

## Documentation
- Brainstorm/planning dialogue captured under `docs/agentic/20261015-test-explorer/`
- Extra docs debt tracked in `needs-documenting.md` (promote in Docs & PR step)

## Post-Completion
*Manual / external items — no checkboxes*

- Ручная проверка: запустить TUI в фикстурном модуле и в реальном проекте (employee-stat),
  проверить навигацию/запуск/abort/прокрутку глазами
- Публикация/тегирование — по желанию пользователя
