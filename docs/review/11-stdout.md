# `stdout` review

> **Remaining on main (2026-12-02):** 🟡 1 partly fixed · ⬜ 5 open. Fixed findings are removed; the others keep their numbers, which other files refer to. A 🟡 status line says what remains.

## Findings

### ⬜ 1. [Medium] Spinner pads with 100 spaces, so it scrolls on terminals narrower than 100 columns (Confirmed)
- **Status:** ⬜ Open: still `emptyRow(100)` at `internal/stdout/stdout.go:507`, `:524` and `emptyRow(40)` at `:483`, `:487`.
- **Where:** `stdout/stdout.go:597-600`, `:611`, `:621-623`, `:632` (scan progress); `:571-574` (40 spaces for "Reading analysis").
- **Problem:** Each tick writes `"\r" + 100 spaces` and then the status text. On an 80-column terminal the padding wraps to the next line, and the following `\r` returns to the start of *that* line. The spinner therefore moves down one line every 100 ms and leaves blank lines behind; the final `"\r"` also leaves the cursor on a stray line. `report` had exactly this bug and fixed it in commit 7abb14c (#646, `clearTerminalLine = "\r\x1b[2K"`, `report/export.go:23`), with a regression test `TestExportProgressClearsLineWithoutPadding`. The fix was never ported to `stdout`.
- **Why it matters:** 80×24 is still the default size for many terminals and for tmux/ssh panes. This is the most visible defect of `gdu -n` when run interactively.
- **Suggestion:** Reuse the same constant. Move `clearTerminalLine` to `internal/common` and use it in both packages:
  ```go
  fmt.Fprint(ui.output, common.ClearTerminalLine)
  fmt.Fprintf(ui.output, " %s Scanning... ", string(runes[i]))
  ```
  Port the regression test as well.

### ⬜ 2. [Medium] Column widths assume colored output, so `NO_COLOR` and the `--top`/`--depth`/`-s` outputs are misaligned (Confirmed)
- **Status:** ⬜ Open: `%20s`/`%23s`/`%25s` still chosen by `UseColors` (`internal/stdout/stdout.go:158-163`, `:322-326`, `:347-359`, `:410-414`).
- **Where:** `stdout/stdout.go:383-387`, `:408-420`, `:471-475`, `:156-162`.
- **Problem:** The widths `%20s`/`%23s`/`%25s` are `9 + len(escape codes)`. The escape length is assumed rather than measured: fatih/color currently emits `\x1b[33;1m…\x1b[0;22m`, which is 14 bytes. Two failures follow:
  1. `UseColors` comes from `!--no-color && istty` (`cmd/gdu/app/app.go:546`), but fatih/color also turns itself off globally when `NO_COLOR` is set or `TERM=dumb`. The widths stay "colored" while no escapes are printed. Reproduced: `NO_COLOR=1 gdu -n` under a pty prints `"                  2.9 MiB /a"`, padded about 14 characters too far.
  2. `printItemPath` and `printTotalItem` use `%20s`, which is 6 visible characters once 14 bytes of escapes are counted. Sizes like `980.0 KiB` (9 characters) are never padded, so the colored `--top`, `--depth` and `-s` outputs are ragged-left. In bw mode they are right-aligned to 9 columns.
- **Why it matters:** Output alignment depends on the version of the color library and on environment variables. The tests cannot catch this because under `go test` stdout is not a TTY, so `color.NoColor` is already `true` and every "WithColors" test actually exercises bw output (see Test gaps).
- **Suggestion:** Pad the plain string first, then colorize: `ui.orange.Sprint(fmt.Sprintf("%9s", plain))`. This requires `formatSize` to return the plain text (see the P1 design suggestion), and removes every per-color width constant.

### 🟡 3. [Medium] Each output mode honours a different subset of the flags, and `stdout` and `report` disagree on precedence (Confirmed)
- **Status:** 🟡 Partly fixed: `ReadFromStorage` now uses `printAnalyzedDir` (#740). Remaining: precedence still `top > depth > summarize` vs export's `summarize > top > depth`, `--show-item-count`/symlink target still only in the default listing, `formatCount` ignores `--no-prefix`.
- **Where:** `stdout/stdout.go:300-311` (`printAnalyzedDir`), `:324-331` (`ReadFromStorage`), `:381-402`, `:469-495`; compare `report/export.go:256-263`.
- **Problem:**
  - Precedence is `top > depth > summarize` here, but `summarize > top > depth` in the export. `gdu -n -s --top 2 X` prints the top 2 files, while `gdu -o - -s --top 2 X` writes a summary (both reproduced).
  - `--show-item-count`, `--show-symlink-target` and the leading flag column only apply to the default listing (`printItem`). `--top`, `--depth` and `-s` silently ignore them. `--reverse-sort` and `sorting.*` are also ignored by `--top`; that is intentional per the comment, but it is not reported to the user.
  - `--no-prefix` does not apply to item counts: `formatCount` (`:642-655`) always abbreviates to `1.2k`. `--no-prefix` exists for machine-readable output, so `gdu -n --no-prefix --show-item-count` produces a column scripts cannot parse.
  - `ReadFromStorage` has its own copy of the dispatch switch, which lacks `--depth`.
- **Why it matters:** Users scripting gdu get output that depends on a flag precedence nobody documented, and that changes between `-n` and `-o`.
- **Suggestion:** Define the precedence once, for example `type OutputMode int; func ResolveOutputMode(top, depth int, summarize bool) OutputMode` in `internal/common`, and use it from both frontends. Then either honour or reject (with an error) the flag combinations that make no sense. Call `printAnalyzedDir` from `ReadFromStorage`. In `formatCount`, return `strconv.FormatInt(count, 10)` when `ui.noPrefix` is set.

### ⬜ 7. [Low] `ListDevices` prints `NaN%` for zero-size devices (Suspected)
- **Status:** ⬜ Open: unguarded division still at `internal/stdout/stdout.go:187`.
- **Where:** `stdout/stdout.go:185`.
- **Problem:** `float64(Size-Free)/float64(Size)` is `0/0` when `device.Size == 0`; this happens with some pseudo or FUSE mounts on Linux. `pkg/device` does not filter these out. `tui/utils.go:28` has the same expression.
- **Suggestion:** Guard with `if device.Size == 0 { usedPercent = 0 }`.

### ⬜ 8. [Low] Summary labels are ambiguous, and the "/" root prints an empty name (Confirmed)
- **Status:** ⬜ Open: `printTotalItem` still prints `file.GetName()` (`internal/stdout/stdout.go:339`); importer still stores `Name=""` for `/`.
- **Where:** `stdout/stdout.go:400` (`file.GetName()`).
- **Problem:** `gdu -n -s ./tree/a` prints `2.9 MiB a`, not the path the user typed as `du -s` would. For multiple roots, `-s` prints only `(multiple)` and no per-root lines. This is locked in by `TestAnalyzePathsSummarizeReportsCombinedTotal`, whereas `du -s a b` prints each argument. An imported analysis whose root is `/` prints an empty label: the importer stores `Name=""`, `BasePath="/"` (see the `report` review).
- **Suggestion:** Print `GetPath()` in `printTotalItem`, like `printItemPath` does. Consider printing one line per scanned root plus a total for multi-root `-s`; that would be a behaviour change, so record it in ADR 0002.

### ⬜ 10. [Nit] Filenames are printed raw (Confirmed)
- **Status:** ⬜ Open: names still written unescaped (`printItem`, `printItemPath`).
- **Where:** `stdout/stdout.go:429-446`, `:484-494`.
- **Problem:** Names with control characters (`\n`, ESC sequences) are written to the terminal unchanged. A crafted filename, or a name in an imported report, can forge lines or inject terminal escapes. `du` behaves the same way, so this is low priority, but `ls` and ncdu escape such names.
- **Suggestion:** When `UseColors` (i.e. TTY output) is set, escape non-printable runes, for example with `strconv.Quote` semantics for control characters only.

## Design suggestions

1. ⬜ **Shared size and count formatter (architecture-todo P1, still valid; line numbers are stale).** `formatWithBinPrefix` and `formatWithDecPrefix` at `stdout/stdout.go:674-716` are byte-identical to `report/export.go:340-382`. `tui/format.go:296-336` differs only in where the color markup goes. Add `common.FormatSize(size int64, opts SizeFormat) string` and `common.FormatCount(n int64, raw bool) string`, both returning plain text, and let each frontend colorize. This also fixes finding 2 (pad before coloring). Effort: S.
2. ⬜ **One output-mode walker (P5, still valid).** Depth limiting exists in `printDirWithDepth` (`stdout.go:497`) and `limitDirByDepth` (`report/export.go:217`). Summarize and top are dispatched separately in both packages, with different precedence. Resolve the mode once (finding 3) and walk the tree through a visitor that has a text sink and a JSON sink. Effort: M.
4. ⬜ **Pass options as a struct.** `CreateStdoutUI` has 12 positional parameters, 7 of them `bool`. Every test call is a row of `false`s, such as `CreateStdoutUI(output, false, true, true, false, false, false, false, "", 0, false, 0)`, and mixing up two flags would go unnoticed. Use `stdout.Options{...}`. Effort: S.
5. ⬜ **Write progress to stderr** (or to a separate writer). Progress and results currently share `ui.output`. Progress is only enabled on a TTY, so this is safe today, but a separate writer would make `gdu -n | tee` style usage cleaner. Effort: S.

## Test gaps

- ⬜ **Color tests do not test color.** fatih/color sets `NoColor=true` at init when stdout is not a TTY, which is always the case under `go test`, and `CreateStdoutUI(false)` makes it stick. Every `…WithColors` test therefore asserts on bw output. Force `color.NoColor = false` (save and restore with `t.Cleanup`) and assert on escape sequences and column alignment.
- ⬜ No test for spinner rendering: no padding wider than the line (port `TestExportProgressClearsLineWithoutPadding`), and nothing is written after the results.
- ⬜ No test pins the precedence of `--top`, `--depth` and `--summarize` against the export, or the interaction of `--no-prefix` with `--show-item-count`.
- ⬜ `TestReverseSortWithSummarize`, `TestReverseSortWithTop` and `TestReverseSortFromAnalysisFile` (`stdout_test.go:778-824`) only use `Contains` and never check ordering.
- ⬜ `ListDevices` with a zero-size device.
- ⬜ Test hygiene: `bytes.NewBuffer(make([]byte, 10))` seeds every output with 10 NUL bytes. `testdir.CreateTestDir()` writes `test_dir` into the package directory, so tests cannot run with `t.Parallel()`.
