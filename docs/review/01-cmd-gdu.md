# `cmd/gdu`, `cmd/gdu/app`, `build` review

> **Remaining on main (2026-12-02):** 🟡 3 partly fixed · ⬜ 5 open. Fixed findings are removed; the others keep their numbers, which other files refer to. A 🟡 status line says what remains.

## Findings

### 🟡 9. [Medium] `--output-file` is truncated before the remaining flags are checked, and the open files' ownership is unclear (Confirmed)
- **Status:** 🟡 Partly fixed in #755: the export target is checked without being truncated and written to a temporary file renamed on success, so a failed run no longer destroys the previous export. Still open: `report.exportDir` closes the writer it was given, `os.Stdout` included for `-o -` ([12](12-report.md) #4), and the `--input-file` handle is never closed.
- **Where:** `cmd/gdu/app/app.go:518-527` (`O_TRUNC` in `createUI`), `app.go:790-801` (input file), `report/export.go:275-280`
- **Problem:**
  - `createUI` opens the export target with `O_TRUNC` before ignore patterns, ignore files, time filters, mount points and root paths are checked. Reproduced: `gdu -o prev.json -I '['` exits 1 with a regex error, and the earlier export `prev.json` is now 0 bytes.
  - On those error paths the `*os.File` is never closed.
  - On success, `report.exportDir` closes the writer it was given whenever it is an `*os.File`, including `os.Stdout` for `-o -`. The app opened it, but report closes it.
  - The `--input-file` handle is never closed. `tui.ReadAnalysis` reads it asynchronously, so the app cannot simply `defer Close()`.
- **Why it matters:** A failed invocation destroys the previous export. The inverted ownership makes leaks and double-closes easy to introduce.
- **Suggestion:**
  - Check all flags before opening anything.
  - Open the export target last, or write to a temporary file in the same directory and rename it on success.
  - Have the app own the file: pass an `io.WriteCloser` that report never closes, and close it after `runAction` and `StartUILoop`.
  - Close the input file the same way (after the loop for the TUI, or have `ReadAnalysis` take ownership explicitly).

### 🟡 10. [Low] The `*tui.UI` type assertion in `setTimeFilters` carries a safety rule; the filter is set twice and frontends disagree (Confirmed)
- **Status:** 🟡 #758: the `*tui.UI` cast is gone, the TUI takes the time filter from its settings and the filter is set once. Still open: the web UI blocks deletion for any filter, the TUI only for time filters.
- **Where:** `cmd/gdu/app/app.go:478-487` and `tui/tui.go:719-731`
- **Problem:**
  - The app calls `ui.SetTimeFilter(fn)`, then type-asserts to `*tui.UI` and calls `SetTimeFilterWithInfo`. That method builds a second closure and calls `SetTimeFilter` again.
  - The assertion also turns on `SetNoDeleteWithFilter`. The only thing preventing deletions on time-filtered (partial) sizes in the TUI is a concrete-type cast in the composition root. If the TUI is ever wrapped or decorated, the protection disappears without any error.
  - The frontends disagree. The web UI blocks deletion for any file filter, time or type (`webui/handlers.go:139`, `IsFilteringFiles`). The TUI blocks it only for time filters, so `--type`/`--exclude-type` with deletion is allowed in the TUI.
- **Suggestion:** Add `SetTimeFilter(tf *timefilter.TimeFilter, loc *time.Location)` to the interface, or an optional `interface{ SetTimeFilterInfo(...) }`, and drop the cast. Apply the same "deletion is unsafe while filtering" rule in both frontends.

### ⬜ 11. [Low] With `RootPathPrefix` (snap builds), `--no-cross`, `--ignore-dirs` and gitignore roots use paths without the prefix (Suspected)
- **Status:** ⬜ Open: `RootPathPrefix` still added only in `runAction` (`app.go:845`, `:860`).
- **Where:** `cmd/gdu/app/app.go:325-329` and `app.go:356`, compared with `app.go:815-817`
- **Problem:** `build.RootPathPrefix` is added only when building `scanPaths` in `runAction`. `setNoCross(path)`, `SetIgnoreDirPaths` (including the defaults `/proc`, `/dev`, `/sys`, `/run`) and `SetIgnoreFromGitignoreFile(..., paths)` all use paths without the prefix, while the analyzer sees `/var/lib/snapd/hostfs/...`. The exact-path ignore entries therefore never match in snap builds. `--no-cross` still partly works through the filesystem-ID check in `CreateIgnoreFunc`, but the mount-point list does not.
- **Suggestion:** Add the prefix once, in `resolvePaths`, and use those paths everywhere. Alternatively, add the prefix to the ignore lists as well.

### 🟡 12. [Low] Profiling server: errors are invisible, it is tied to the default mux, and it panics if `Run` is called twice (Confirmed from code)
- **Status:** 🟡 #758: the profiling server has its own mux and the `init()` is gone, so a second `Run` no longer panics. Still open: its errors only go to the log.
- **Where:** `cmd/gdu/app/app.go:231-233` and `app.go:774-783`
- **Problem:**
  - `init()` replaces `http.DefaultServeMux`. This throws away the handlers that the `net/http/pprof` import registers, which is good, but it is a process-wide side effect in a library package.
  - `ListenAndServe` failures, such as port 6060 already in use, only go to the log file, which defaults to `/dev/null`.
  - A second `Run` with `Profiling: true` in the same process makes `http.HandleFunc` panic (duplicate pattern) inside a goroutine, which kills the process. This can happen in tests or in future embedding.
  - The server is never shut down. It also has no Host check, so a DNS-rebinding page can read `/debug/pprof/cmdline`, which contains the full argument list.
- **Suggestion:** Use a local `mux := http.NewServeMux()` and a `&http.Server{Addr: "localhost:6060", Handler: mux}`, and remove the `init()`. Report a failed listen on stderr. Optionally make the address configurable.

### ⬜ 13. [Low] Logging setup problems (Confirmed from code)
- **Status:** ⬜ Open: `cmd/gdu/main.go:260-279` unchanged.
- **Where:** `cmd/gdu/main.go:260-279`
- **Problem:**
  - `-l -` sends logs to stdout. In TUI mode this corrupts the screen, and in non-interactive or export-to-`-` mode it mixes with the data.
  - The log file is opened with `O_TRUNC`, so `-l somefile` silently empties an existing file.
  - The deferred `Close` `panic`s on error, which turns a harmless close failure into a stack trace.
  - Mapping `/dev/null` to `nul` on Windows works, but a logger with no output (`io.Discard`) would be simpler than opening a device file.
  - Diagnostics that matter to the user (config errors #7, profiling bind failure #12, "could not prevent dataless materialization") go only to this sink.
- **Suggestion:** Default to `io.Discard`. Send `-` to stderr, not stdout. Open with `O_APPEND`, or document that the file is truncated. Log close errors instead of panicking. Send warnings to stderr when not in TUI mode.

### ⬜ 14. [Low] `setConfigFilePath` scans `os.Args` itself (Confirmed from code)
- **Status:** ⬜ Open: `setConfigFilePath` unchanged (`cmd/gdu/main.go:200-214`).
- **Where:** `cmd/gdu/main.go:200-214`
- **Problem:** The config path is taken from raw `os.Args` during `init()`, before cobra parses anything. The scan:
  - ignores the `--` terminator (`gdu -- --config-file` treats a directory argument as the config file),
  - misreads `--config-file` when it appears as another flag's value (e.g. `-X --config-file`),
  - takes the first occurrence, while cobra takes the last, so the file that is loaded and the file `--write-config` writes to can differ.

  Doing this in `init()` also means every test binary in the package reads the developer's `/etc/gdu.yaml` and `~/.gdu.yaml`.
- **Suggestion:** Move config loading into `cobra.OnInitialize` or `PreRunE`, after parsing. Apply config values only to flags where `!flags.Changed(name)`; this keeps "flags override config" without the hand-written argv scan.

### ⬜ 15. [Nit] `defer screen.Clear()` runs after `screen.Fini()`
- **Status:** ⬜ Open: still at `cmd/gdu/main.go:298-299`.
- **Where:** `cmd/gdu/main.go:298-299`
- **Problem:** Deferred calls run in reverse order, so `Clear` runs on a screen that has already been finalized. It looks like the intended order was "clear, then finalize".
- **Suggestion:** Swap the two `defer` lines, or call both in one deferred function in the intended order.

### ⬜ 16. [Nit] `-f`/`--show-disks` still check path arguments for nesting, and `-x` loads mount points for them
- **Status:** ⬜ Open: `resolvePaths`, the nesting check and `setNoCross` still run before `runAction`.
- **Where:** `cmd/gdu/app/app.go:266-274` and `app.go:325-329`
- **Problem:** `resolvePaths`, the nesting check, `checkMultiPathSupport` and `setNoCross` all run before `runAction` decides that no scan happens. For example, `gdu -f x.json a a/b` fails with a "nested" error that is irrelevant to reading a file.
- **Suggestion:** Resolve and validate paths only on the scan branch. This falls out naturally from the "mode" refactor below.

## Design suggestions

- ⬜ **Build one immutable run plan before any side effect (M).** `Run` currently mixes checks, side effects (deleting the DB, truncating the export, opening the analyzer) and configuration in one 140-line function, and the ordering is fragile.
  - Split it into `plan := buildPlan(flags, args)`, which holds the mode (scan, import, devices or web) plus the validated options and does no I/O, and `execute(plan)`.
  - Findings #1, #4, #9 and #16 all come from side effects running before checks finish.
- 🟡 **Build the analyzer completely, then hand it over once (S–M).** `SetFollowSymlinks`, `SetExclusiveSize`, `SetShowAnnexedSize`, `SetArchiveBrowsing` and `SetTimeFilter` forward to whichever analyzer `common.UI` holds at the time they are called (`internal/common/ui.go:40-63`). They only work because `SetAnalyzer` happens to run first (`app.go:281-302`). Any later `SetAnalyzer` drops the settings silently. (#747: `common.UI` stores the settings and builds `analyze.Options` per scan, so the ordering dependency is gone; `app.UI` still has the five setters)
  - A factory such as `analyze.New(kind, dbPath, analyze.Options{...})`, called by the app and passed to `ui.SetAnalyzer` once, removes this ordering dependency. It also shrinks `app.UI` by five methods, which helps architecture-todo P7 (still valid: the interface is now 26 methods, and dead `ReadFromStorage` stubs have been added, see #2).
- ⬜ **Replace the `*tui.UI` cast and the 30 option closures with a config struct (M).** `getOptions` (`app.go:596-758`) is 160 lines of `if flag { append(func(ui){ui.SetX()}) }`. A `tui.Config` value built from `Flags` and passed to `CreateUI` would be shorter, easy to test, and would remove the cast in `setTimeFilters`. This matches architecture-todo P9's "config struct for the ~25 one-line setters" (still valid).
- ⬜ **Separate `Flags` (CLI) from `Config` (persisted) (M).** One struct currently serves as cobra target, YAML schema and runtime state, which is the root cause of #3, #6 and #7. A separate `Config` type with only persistable fields, merged into `Flags` for flags that were not explicitly set, makes `--write-config` correct and lets strict decoding work.
- ⬜ **Give file handles one owner (S).** The app opens the export, input and log files, so the app should close them. `report` should never close the writer it is given (#9).

## Test gaps

- ⬜ **`--db` deletion:**
  - With `--input-file` or `--show-disks`, an existing file or directory at the `--db` path must survive.
  - A path with an unknown extension must be rejected.
  - A failed removal must produce an error, not stale data.
- ⬜ **Conflicting flags:** `--db` with `--sequential` (a database should be produced, or an error returned), and `--web` with `-o`.
- ⬜ **`--write-config`:** No tests at all. Assert which keys are written, that one-off flags are excluded, and the file mode.
- ⬜ **Config loading:** a `null` document (crash #3), an unknown key, a missing explicit `--config-file`, a broken system config followed by a valid user config, and that config errors are visible.
- ⬜ **Export truncation:** a run that fails validation must leave an existing `-o` target unchanged.
- ⬜ **`TestMaxCores` (`app_test.go:1003-1013`):** It sets `GOMAXPROCS(1)` for the rest of the package's test run and never restores it. `TestMaxCoresHighEdge`/`LowEdge` then assert `NotEqual(NumCPU, GOMAXPROCS(0))`, which passes only because of that earlier leak. Confirmed: `go test ./cmd/gdu/app -run 'TestMaxCoresHighEdge$'` fails on its own ("Should not be: 15"). These tests depend on run order and cannot run in parallel. Restore the value with `t.Cleanup(func(){ runtime.GOMAXPROCS(prev) })` and assert the actual intent (the value is unchanged for out-of-range input).
- ⬜ **`TestAnalyzePathProfiling`:** Binds the fixed port `localhost:6060` and leaves the server running. Any second profiling test panics.
- ⬜ **`cmd/gdu` tests:** They run after `init()` has read the developer's real `/etc/gdu.yaml` and `~/.gdu.yaml` and the test binary's `os.Args`, so results depend on the machine. Point `HOME` at a temporary directory before `init()` runs (e.g. via `TestMain` plus re-initialisation), or move config loading out of `init()` (#14).
- ⬜ **`setTimeFilters` with a real `tui.UI`:** Assert that deletion is disabled under a time filter. Only the mock is tested now, so the safety rule behind the cast has no test.
