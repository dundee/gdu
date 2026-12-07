# gdu code review: what remains

The review of November 2026 (at `a7b3243`) found 221 problems. Every PR it led
to, #739 to #769 and the follow-ups #773 and #777, is merged; main is at
`645ca65` (now module v6). The findings those PRs fixed are removed from these
files, and so is what no longer applies. What is
left:

- 🟡 partly fixed: the status line says what remains;
- ⬜ open.

No Critical finding remains.

| Severity | 🟡 | ⬜ |
|---|:-:|:-:|
| High | 3 | 3 |
| Medium | 18 | 32 |
| Low / Nit | 19 | 77 |
| **Total** | **40** | **112** |

Start with the [architecture review](00-architecture.md), which lists the
cross-cutting work that remains, then the package reviews.

## How to read these files

Each package review lists its **Findings**, then **Design suggestions** and
**Test gaps**, all with what remains only. A finding keeps its number, which
other files refer to, and has:

- a **severity**: High, Medium, Low or Nit;
- **Confirmed** (reproduced with a built binary or a throwaway test, or
  unambiguous from the code) or **Suspected** (reasoned but not reproduced);
- a **Status** line saying what is still wrong;
- `file:line` references, the problem, why it matters and a suggested fix.
  The references point at the reviewed revision; many files have moved since,
  most from `pkg/` to `internal/`.

## Files

| File | Scope | High | Med | Low/Nit | 🟡 | ⬜ |
|---|---|:-:|:-:|:-:|:-:|:-:|
| [00-architecture.md](00-architecture.md) | Cross-cutting findings and what remains of `docs/architecture-todo.md` | | | | A8, A11, A13 | A10 |
| [01-cmd-gdu.md](01-cmd-gdu.md) | `cmd/gdu`, `cmd/gdu/app`, `build` |  | 1 | 7 | 3 | 5 |
| [02-internal.md](02-internal.md) | `internal/common`, `internal/test*` |  | 3 | 10 | 0 | 13 |
| [03-pkg-fs-path-annex.md](03-pkg-fs-path-annex.md) | `pkg/fs`, `internal/path`, `internal/annex` | 1 | 5 | 7 | 5 | 8 |
| [04-pkg-analyze.md](04-pkg-analyze.md) | `pkg/analyze`: in-memory analyzers, model, archives, exclusive size |  | 3 | 4 | 4 | 3 |
| [05-pkg-analyze-storage.md](05-pkg-analyze-storage.md) | `pkg/analyze`: badger and SQLite backends | 1 | 3 | 5 | 6 | 3 |
| [06-pkg-remove.md](06-pkg-remove.md) | `internal/remove` (delete, trash, empty) | 1 | 3 | 7 | 3 | 8 |
| [07-pkg-device.md](07-pkg-device.md) | `pkg/device` |  | 3 | 6 | 0 | 9 |
| [08-pkg-cleanup.md](08-pkg-cleanup.md) | `internal/cleanup` |  | 5 | 5 | 1 | 9 |
| [09-pkg-timefilter.md](09-pkg-timefilter.md) | `internal/timefilter` |  | 1 | 6 | 0 | 7 |
| [10-pkg-selfupdate.md](10-pkg-selfupdate.md) | `internal/selfupdate` | 1 | 2 | 6 | 0 | 9 |
| [11-stdout.md](11-stdout.md) | `internal/stdout` |  | 3 | 3 | 1 | 5 |
| [12-report.md](12-report.md) | `internal/report`, JSON export and import |  | 4 | 6 | 4 | 6 |
| [13-tui.md](13-tui.md) | `internal/tui` | 1 | 5 | 4 | 4 | 6 |
| [14-webui.md](14-webui.md) | `internal/webui` (Go server and React frontend) |  | 4 | 11 | 3 | 12 |
| [15-tooling-ci-docs.md](15-tooling-ci-docs.md) | Makefile, CI, release, packaging, dependencies, docs | 1 | 5 | 9 | 6 | 9 |
| **Total** | | **6** | **50** | **96** | **40** | **112** |

## The High findings that remain

1. ⬜ **Self-update trusts a checksum from the same release**; the release's GPG
   signature is never verified. Needs your signing setup. See
   [10-pkg-selfupdate](10-pkg-selfupdate.md) #1 and
   [15-tooling-ci-docs](15-tooling-ci-docs.md) #2.
2. ⬜ **Recursive delete crosses filesystem boundaries**, removing content gdu
   never showed. Left out on purpose so far. See [06-pkg-remove](06-pkg-remove.md) #2.
3. 🟡 **`Files.Remove` reports nothing when the item is missing**, and callers
   subtract its size anyway. See [03-pkg-fs-path-annex](03-pkg-fs-path-annex.md) #3.
4. 🟡 **Badger loads every child record for a listing** and writes one
   transaction per directory. Opening the database per operation is fixed in
   #773. See [05-pkg-analyze-storage](05-pkg-analyze-storage.md) #9.
5. 🟡 **TUI ignored rows are keyed by row index**, so they move when rows are
   re-ordered (totals only; marks are keyed by item). See [13-tui](13-tui.md) #2.

## Cross-cutting work

See [00-architecture.md](00-architecture.md) for the details.

- **A8:** size formatting is in three copies and depth/summarize in two. Any
  merge must keep the non-interactive output, which matches `du` and ncdu.
- **A10:** tests write `./test_dir` into the source tree, `spawnShell` leaves
  the process in another directory, and package-variable hooks keep tests from
  running in parallel.
- **A11:** the JSON import is held in memory and has no format check, the
  self-update signature is not verified, and no parser is fuzzed.
- **A13:** two ADRs are numbered 0002, and `docs/architecture-todo.md` is out of
  date.

## Test suite note

🟡 `go test -race ./...` passes, with the leftover `internal/tui/test_dir`
removed between runs. The cause is still there: `internal/tui/exec.go` changes
the working directory without restoring it, which leaks a nested
`internal/tui/test_dir` fixture. See [13-tui](13-tui.md) and
[00-architecture A10](00-architecture.md).
