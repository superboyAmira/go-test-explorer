# Planning notes — go-test-explorer

## Intent

Создать с нуля интерактивный TUI Test Explorer для Go (bubbletea): дерево тестов, точечный
запуск, живой вывод, статусы, отмена.

## Scope / out of scope

- In scope: discovery (`go test -list`), дерево пакетов/тестов/подтестов, запуск по Enter
  (тест/пакет/подтест/все), `go test -json` стриминг, follow-скролл, цветовые статусы,
  abort (Esc/Ctrl+C), README.
- Out of scope: coverage, watch-режим, мышь, FZF-поиск, конфиг-файлы.

## Constraints

- Стек: bubbletea + lipgloss + stdlib; прямых импортов кроме двух быть не должно.
- Подтесты динамически в дереве, отдельный запуск подтеста.
- UI не блокируется во время прогонов (tea.Cmd/каналы).
- Отмена через process group kill.
- Код/комментарии на английском, диалог с пользователем на русском.

## Testing approach

Regular (код + тесты в каждой задаче); интеграционный тест полного цикла на фикстурном модуле
в `internal/runner/testdata/fakemod/`.

## Approach choice (link to brainstorm)

Выбран JSON-события (`go test -json`), follow-скролл — см. brainstorm.md.

## Plan file

`docs/plans/20261015-test-explorer.md`

## Deviations during planning

- Baseline verify-gate красный из-за пустого репозитория («matched no packages») — зафиксировано
  в progress.md как deviation; первый пакет сделает gate зелёным.
