# Lazybrew Design

lazybrew is a keyboard-driven terminal UI for Homebrew (macOS + Linux, Homebrew 6.0.0+), on the Charm v2 stack. It wraps `brew` CLI commands, caches their output, and runs every write through one TaskManager.

## Goals

- Provide a keyboard-driven TUI for everyday Homebrew operations
- Cache brew command outputs with TTL to avoid redundant calls
- Serialize all write operations through a single TaskManager
- Keep the UI responsive during long-running brew operations
- Testable: unit tests for pure logic, teatest for E2E flows

## Non-Goals

- Replace Homebrew — all mutations delegate to `brew` CLI
- Visual screenshot testing
- Performance benchmarks

## Layer rules

Checked by `internal/archtest` (`TestImportLayers`).

| Package | Imports (internal) |
|---|---|
| `cmd/lazybrew` | `app`, `brew`, `config` — never `gui` |
| `internal/app` | `brew`, `config`, `gui`, `gui/style`, `snapshot` |
| `internal/gui` | `brew`, `config`, `logtail`, `snapshot`, its sub-packages (`anim`, `modal`, `presentation`, `style`, `task`, `textutil`) — never `app` or `cmd` |
| `internal/snapshot` | `brew` (its types) |
| `internal/brew`, `internal/config`, `internal/logtail` | nothing internal |

## Concurrency Architecture (ADR)

| ID | Decision | Alternatives Rejected |
|---|---|---|
| D19-1 | Package `internal/gui/task/` | Top-level package — too scattered |
| D19-2 | **Zero `program.Send` in handlers** | Keep pump — violates Bubble Tea purity |
| D19-3 | Reads outside TaskManager | Queue reads — unnecessary blocking |
| D19-4 | Operation overlay on Model, not Manager (the progress modal was removed) | Manager owns UI — coupling |
| D19-5 | Bounded task queue | Unbounded — memory risk |

Read operations (list, get, search, doctor, config, status) use a direct `tea.Cmd`, never the queue.

## Decision Log

| Date | Decision | Context |
|---|---|---|
| 2026-06-13 | TaskManager in `internal/gui/task/` | D19-1 |
| 2026-06-13 | Zero `program.Send` in handlers | D19-2 |
| 2026-06-13 | Tab cache key includes item name | D20-1 |
| 2026-06-13 | Viewport for tab content scroll | D20-4 |
| 2026-06-13 | teatest for E2E; unit for pure logic | D21-1 |
| 2026-06-13 | Integration tag; never in default CI | D21-2 |
| 2026-06-13 | TypedCache safe get before concurrency | Moved from M21 to M19.0 |
| 2026-06-13 | M17 deferred until M19–M22 done | Visual polish after correctness |
| 2026-08-01 | Manual `stable-ci.yml` tap-update path is canonical; `.goreleaser.yml` removed | M07. Goreleaser was considered but rejected: the manual path (sed + tap PR) was just used successfully for v1.0.0-rc1, release cadence is low (rc1 then occasional bugfixes), and goreleaser-brews would have replaced the working flow with a more complex secret+formula integration. If release cadence grows, revisit. |
| 2026-11-19 | Moved to the Charm v2 stack (charm.land bubbletea/lipgloss/bubbles v2) — prerequisite for overlay compositing and animation in the visual overhaul. | Visual overhaul |
| 2026-11-20 | Visual overhaul closed, with its follow-ups: finished operations auto-close, startup preload, main-area layout (padding, tables, two-column Info), tap actions, process-group cancel, fast tests, CI with `-race`. | Visual overhaul |
| 2026-11-20 | brew runs with `Setsid`; tty prompts (sudo, git credentials) fail fast with a needs-sudo message. Suspending the TUI for them (`tea.ExecProcess`) is parked: the message is enough. | Visual overhaul |
| 2026-11-22 | Tap bumps are manual; `stable-ci.yml`'s `tap-update` job was removed. Supersedes the 2026-08-01 row. | Docs rewrite review |
| 2026-12-29 | A release is published to GitHub and `lthiagol/tap` by a separate publisher workflow, from `packaging/homebrew/lazybrew.rb`. Supersedes the 2026-11-22 row. | Homebrew install |
