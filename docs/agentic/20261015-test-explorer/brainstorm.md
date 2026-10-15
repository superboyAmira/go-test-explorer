# Brainstorm — go-test-explorer

## Goal

Интерактивный TUI Test Explorer для Go (аналог Testing view из VS Code Go extension):
дерево пакетов/тестов, запуск отдельных тестов, живой вывод, цветовые статусы.

## Context discovered

- Greenfield проект `~/wb/go-test-explorer`, собственный git-репозиторий (main).
- Модуль: `gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer` (по конвенции соседей).
- Go 1.27.1, darwin/arm64.
- Стек задан ТЗ: bubbletea + lipgloss + stdlib (os/exec, encoding/json, path/filepath).
- CI пока нет; verify gate: go build/vet/test.

## Questions & answers

| # | Question | Answer | When |
|---|----------|--------|------|
| 1 | Где создать проект и как назвать? | `~/wb/go-test-explorer`, отдельный репозиторий | step 0 |
| 2 | Показывать ли подтесты (t.Run) в дереве? | Да, динамически по ходу прогона; можно запускать отдельный подтест | step 0 |
| 3 | Объём первой версии? | Только MVP из ТЗ (без coverage и watch) | step 0 |
| 4 | На какой модели вести планирование? | fable (осознанный выбор пользователя, gate пропущен) | step 0 |
| 5 | Формат вывода go test? | JSON-события (`go test -json`), decode через stdlib | step 1 |
| 6 | Прокрутка правой панели? | Follow-режим (автоскролл) + перехват ручной прокруткой (PageUp/PageDown), возврат follow при достижении конца | step 1 |

## Approaches considered

(см. ниже, будут добавлены после выбора)

## Selected approach

(pending)

## Design (validated sections)

(pending)

## Open questions

- Target directory: как указывать корень модуля (флаг/переменная/текущая директория)?
- Формат вывода go test: JSON (-json) vs парсинг текста?
- Прокрутка правой панели: follow режим vs ручная прокрутка?
- Поведение Esc при идущем прогоне: abort или закрыть?

## Constraints

- Стек строго: bubbletea, lipgloss, stdlib. Без coverage/watch в MVP.
- Подтесты: динамическое появление в дереве во время прогона, запуск отдельного подтеста.
- README.md обязателен.
- Чистая архитектура: model/view/update отдельно от runner-сервиса.
