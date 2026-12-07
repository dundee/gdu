# gdu — Architecture review

Reviewed revision: `a7b3243` (feat: add --self-update …), November 2026.

> **Remaining on main `645ca65` (2026-12-02):** 🟡 A8, A11, A13 · ⬜ A10.
> Every PR of the review (#739–#769, #773, #777) is merged, and the findings they fixed
> (A0–A7, A9, A12) are removed from this file. The per-package reviews
> ([index](README.md)) list what remains in each package.

## 3. Architectural findings that remain

Severity reflects user impact plus how much the issue slows future change.

### 🟡 A8. [Medium] Presentation logic is duplicated across frontends

**Status:** 🟡 Delete flows are shared now: the `Deleter` (#739) replaced the copies. Formatting is still in three copies (`internal/stdout`, `internal/tui`, `internal/report`), and depth/summarize still in two (P1, P5). Any change must keep the non-interactive output byte for byte, as it matches `du` and ncdu.

- **Size and count formatting**: three copies (`stdout/stdout.go:642,657`,
  `tui/format.go:249,278`, `report/export.go:330`); architecture-todo **P1 is
  still open**. Each copy also has its own handling of `BLOCK_SIZE`, `--si`,
  `--no-prefix` and fixed units.
- **Depth limiting and summarize**: `stdout.printDirWithDepth` vs
  `report.limitDirByDepth` / `summarizeDir` (**P5 open**).

**Suggestion.** Add `internal/format` (plain-string `Size`/`Count`/`Number`
with an options struct; frontends add colour), a single tree walker with
depth/summarize/top policies (P5). Effort: S for formatting, M for the walker.

### ⬜ A10. [Low] Test architecture relies on the real filesystem and global hooks

**Status:** ⬜ Open. `testdir.CreateTestDir` still writes `./test_dir` into the source tree, and `spawnShell` still `chdir`s the process without restoring it (`internal/tui/exec.go`). Package-variable test hooks remain.

The suite is large and mostly good, but:

- Most analyzer and frontend tests create real directory fixtures **inside the
  source tree**: `testdir.CreateTestDir` has 261 call sites and writes
  `./test_dir`. The `tui` failure in `TestViewFile` is a consequence. The
  spawn-shell feature `chdir`s the whole process and never restores it, so
  `TestSpawnShell` leaks a nested `tui/test_dir/test_dir`. The next run then
  fails, and its panic deletes the leftover, so `go test ./tui/` alternates
  between pass and fail. The same `chdir` leak exists in production: after
  using `b`, a relative-path export lands in the shell's directory. See
  [13-tui.md](13-tui.md) and [02-internal.md](02-internal.md).
  `t.Chdir(t.TempDir())` inside `CreateTestDir` fixes the tests without
  touching the call sites.
- Existing tests miss real races: `go test -race` on a targeted TUI test finds
  writes to UI state from scan and delete goroutines (see
  [13-tui.md](13-tui.md) #4).
- Tests swap package variables (`analyzeParentPath`, `getattrlist`,
  `fiemapIoctl`, `trashOS`, `macOSTrashBin`, `renameat2`, `maxArchiveEntries`),
  which makes tests order-dependent and blocks `t.Parallel()`.
- A likely consequence: `internal/publicapi`'s `TestEveryPackageOutsideInternalIsListed`
  runs `go list ./...` and failed once while other packages' tests created and
  removed `test_dir` fixtures; it passed on every rerun.
- Production code carries test hooks (`ui.done` channels in `tui`).

**Suggestion.** Let the walker (`walkTree`, A2) take an `fs.FS`-like
interface (`ReadDir` + `Lstat` + platform stat), so most analyzer and session
tests can run on an in-memory filesystem. Use `t.TempDir()` for every fixture.
Replace package-variable hooks with injected dependencies on the struct.

### 🟡 A11. [Medium] Untrusted inputs are parsed with trusted-input assumptions

**Status:** 🟡 Partly. Fixed: archive entry names and limits (dictionary size, entry count, cancellation, sizes), imported names, the FIFO hang, the YAML `null` crash, unknown config keys, the web API token. What remains:

- **JSON import** (`-f`): the whole document is held in memory (a 75 MB report
  peaked at 810 MB), and there is no format-version check. See
  [12-report](12-report.md) #6.
- **Self-update**: a checksum from the same release is trusted although a GPG
  signature exists. See [10-pkg-selfupdate](10-pkg-selfupdate.md) #1.
- **No fuzz targets** for the archive readers, the JSON import or the config
  decoding.

**Suggestion.** Stream the import instead of materialising it, verify the
release signature, and fuzz the parsers (`go test -fuzz` targets for the archive
readers, JSON import and config decode). Effort: M in total, each S.

### 🟡 A13. [Low] Documentation drift in the architecture docs themselves

**Status:** 🟡 `CONTRIBUTING.md` describes the public API (#752). Still open: two ADRs numbered `0002`, and `docs/architecture-todo.md` still says "No `CONTEXT.md` or ADRs exist yet" and lists items that are done.

- Two ADRs are numbered `0002`
  (`0002-external-trash-command.md`,
  `0002-multiple-scanned-roots-share-a-virtual-top-level-dir.md`).
- `docs/architecture-todo.md` says "No `CONTEXT.md` or ADRs exist yet" and
  quotes line numbers and counts that have moved (for example, the TUI now has 147
  `*UI` methods, not 127). Add a status column (see §5) and remove items as
  they land.

## 4. What remains

| Step | Findings | Effort |
|---|---|---|
| Shared `internal/format` with table tests, and one walker for depth, summarize and top; the non-interactive output must not change | A8, P1, P5 | S + M |
| Test fixtures in `t.TempDir()` (`t.Chdir` inside `CreateTestDir`); `spawnShell` restores the working directory; injected dependencies instead of package-variable hooks | A10 | M |
| Streaming JSON import with a format check; fuzz targets for the archive readers, the import and the config | A11 | M |
| Verify the release signature in `--self-update` (needs the maintainer's signing setup) | A11, [10](10-pkg-selfupdate.md) #1 | M |
| Renumber the duplicate ADR 0002; update or retire `docs/architecture-todo.md` | A13 | S |
| Optional same-device limit for recursive removal (left out on purpose) | [06](06-pkg-remove.md) #2 | M |

## 5. What remains of `docs/architecture-todo.md`

P0, P2, P3, P4, P6 and P7 are done.

| Item | Status at `a7b3243` | Notes | Now |
|---|---|---|---|
| P1 shared formatting | **Open** | 3 `formatSize` copies. | ⬜ |
| P5 walker for depth/summarize | **Open** | See A8. | ⬜ |
| P8 output globals | **Open** | `color.NoColor` and `progressRunes` are still globals. | 🟡 colours and spinner per UI (#758); `stdout` still calls `os.Stat` directly |
| P9 TUI god object | **Open, grown** | `UI` now has 88 fields and 147 methods (41 exported); P9 recorded 84/127/36. The `action → deleteFun` switch is copied 3×, not 4×. `formatFileRow`/`formatCollapsedRow` duplication is **resolved**. The Ctrl-Z force-cast is still at `keys.go:193`. | 🟡 action switch gone (#739); still a god object |
