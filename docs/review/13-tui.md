# `tui` review

> **Remaining on main (2026-12-02):** 🟡 4 partly fixed · ⬜ 6 open. Fixed findings are removed; the others keep their numbers, which other files refer to. A 🟡 status line says what remains.

## Findings

### 🟡 2. [High] Marks are keyed by row index and move to other items, so "delete marked" deletes the wrong files (Confirmed)
- **Status:** 🟡 Deletion part fixed in #739: marks are `markedItems map[fs.Item]struct{}` and the targets are captured from them. Remains: `ignoredRows` is still `map[int]struct{}` and still shifts on re-ordering (totals only).
- **Where:** `tui.go:58` (`markedRows map[int]struct{}`), `marked.go:30-33`, `keys.go:521-537` (`handleToggles` keeps marks), `background.go:75-82`, `actions.go:111-124` (a finished rescan keeps marks).
- **Problem:** Sorting and filtering clear the marks, but these three re-orderings do not:
  - **Toggling apparent size (`a`) with size sorting active.** `getSortParams` switches to `SortByApparentSize`. Reproduced: `b_dense` was marked, `a` was pressed, then `d`, and `a_sparse` was deleted.
  - **A background deletion finishing.** Every row below the deleted item moves up one, and the mark stays on the old row number. Reproduced: `c_small` was marked, and after the background delete the mark sat on `a_sparse`.
  - **A rescan (`r`) finishing.** The new tree can be ordered differently.

  The confirmation only says "delete N items", so the user cannot see the swap. `ignoredRows` has the same flaw. It only affects totals, but the ignored rows also move.
- **Why it matters:** This is silent data loss in the main bulk-delete workflow.
- **Suggestion:** Key marks and ignored items by `fs.Item` (or by path): `marked map[fs.Item]struct{}`. Render the ✓ by looking up each row's reference. At the very least, clear `markedRows`/`ignoredRows` everywhere `showDir` can re-order rows (toggles, rescan, worker refresh).

### ⬜ 4. [Medium] Background deletion: queuing the same item twice subtracts its size twice, and failed deletions leave stale rows (Confirmed)
- **Status:** ⬜ Open: no pending set; `Deleter.resolve` checks the path only, so a second delete of a gone item passes, `RemoveAll` returns nil and `Dir.RemoveFile` → `removeFromTotals` (`pkg/analyze/hardlinks.go:74`) still subtracts unconditionally; the worker's error path still does not refresh the view.
- **Where:** `background.go:8-16`, `actions.go:339-351`, `marked.go:82-93`, `pkg/analyze/file.go:531-537` (`RemoveFile` always calls `subtractStats`).
- **Problem:** A queued item stays visible until the worker finishes, so pressing `d` twice (or confirming twice) queues it twice. The second `os.RemoveAll` of the now-missing path returns nil. `Dir.RemoveFile` does not find the item but still subtracts its stats. Reproduced: the parent's usage went from 502 to **-498**. On a failed `e`/marked deletion the error path never calls `showDir`, so rows whose files are already gone stay listed. Deleting them again double-subtracts the same way. A partial `os.RemoveAll` failure (some files gone, then EPERM) leaves the full size displayed.
- **Why it matters:** Totals go wrong or negative, the bars break (negative `part` values in `getUsageGraph`), and the user sees misleading cleanup results.
- **Suggestion:** Keep a `pending map[fs.Item]struct{}` that is checked in `queueForDeletion`, and hide or grey out pending rows. On any error, still refresh the view. Mark partially deleted items as needing a rescan. In pkg/analyze, only subtract when `Files.Remove` actually removed something.

### ⬜ 8. [Medium] Enter stops navigating once a device has been chosen from the device list (Confirmed)
- **Status:** ⬜ Open: `show.go:324` sets `deviceItemSelected` and nothing restores `fileItemSelected` (only `tui.go:210`).
- **Where:** `show.go:330` sets `SetSelectedFunc(ui.deviceItemSelected)`. Nothing restores `fileItemSelected` (`tui.go:212` is the only other call).
- **Problem:** After `gdu -d` and selecting a device, pressing Enter on a directory calls `deviceItemSelected`. The type assertion to `*device.Device` fails, and it returns silently. Reproduced: Enter on `ccc` left the view in `test_dir`. The same check without the device list navigates correctly. `l` and → still work because they bypass the table callback.
- **Suggestion:** Call `ui.table.SetSelectedFunc(ui.fileItemSelected)` in `showDir`, or use a single dispatcher that branches on `currentDir == nil`.

### ⬜ 10. [Medium] `TestViewFile` failure: the root cause is `spawnShell` doing a process-wide `os.Chdir` in tests, which leaks `tui/test_dir` across runs (Confirmed)
- **Status:** ⬜ Open: still `os.Chdir(ui.currentDirPath)` at `internal/tui/exec.go:37`; `TestSpawnShell*` still use the fixed relative `test_dir` (noted as known in #739).
- **Where:** `exec.go:37` (production `os.Chdir(ui.currentDirPath)`, never undone), `keys_test.go:732-791` (`TestSpawnShell` and `TestSpawnShellWithConfiguredShell` use the real `spawnShell` with only `exec` mocked), `internal/testdir/test_dir.go` (fixture at a fixed relative path, removed relative to the *current* cwd), `actions_test.go:377-380` (`assert` followed by a dereference).
- **Problem:** `TestSpawnShell` changes the cwd of the test binary to `tui/test_dir`. Its deferred `fin()` then removes `./test_dir` relative to the new cwd, which does not exist, so `tui/test_dir` is left behind. Every later test runs inside it and creates `tui/test_dir/test_dir/...`. Running only `-run 'TestSpawnShell$'` reproduces the leak.

  On the **next** `go test ./tui/`, `TestViewFile` (the first file-system test in source order) scans `tui/test_dir`. That directory now has two children, `nested` and the larger leaked `test_dir`. The test presses → on row 0 and enters the leaked `test_dir`, which has no row 2. `showFile` returns nil, and the test fails at `:378` and panics at `:380`. That panic's deferred `fin()` (cwd still `tui/`) deletes the leak, so the next run passes and leaks again. The results alternate pass, FAIL, pass, FAIL (reproduced three times in a row). Concurrent `go test ./tui/` processes in the same directory (for example, several agents) also break each other through the shared `test_dir`.

  This is a real test-isolation bug caused by production behaviour, not an environment problem.
- **Why it matters:** Flaky CI that depends on test order. In production, `b` permanently moves gdu's cwd. A later export to the default relative `export.json` then lands in whichever directory the shell was last spawned in.
- **Suggestion:** In `Execute`, set `cmd.Dir = dir` instead of changing the whole process with `os.Chdir`. Pass the directory to `exec(dir, argv0, …)`. In tests, use `t.Chdir(t.TempDir())` (Go 1.24+) and build fixtures under `t.TempDir()`. Use `require` before dereferencing in `TestViewFile`.

### 🟡 12. [Medium] At the virtual top level dir, `d`/`e`/`D` act on a whole scanned root (Confirmed by code)
- **Status:** 🟡 `d` and `D` fixed in #739: `Deleter` refuses a scanned root (`ErrScannedRoot`, `TestScannedRootIsNotDeletedFromVirtualRoot`). Remains: `e` is allowed on a root (`checkEmptyDir` lets `ModeEmpty` through for roots), so one keypress still removes every entry of a whole scanned root.
- **Where:** `keys.go:603-619` (the only guard is `selectedFile == currentDir.GetParent()`, which is nil at the virtual root), `actions.go:322`.
- **Problem:** In single-root mode the scanned root can never be a deletion target. With several roots, each root is an ordinary row, and one keypress (or none, after "don't ask again") runs `os.RemoveAll` on an entire command-line argument. ADR 0002 says "deletion … need no special handling *once the user has navigated into a root*". It does not cover deleting the roots themselves.
- **Suggestion:** Refuse delete and empty at the virtual root, consistent with how shell and export are refused there, or require a stronger confirmation that shows the absolute path. If the behaviour is intended, record it as an amendment to ADR 0002.

### 🟡 14. [Medium] Export overwrites without asking, holds the whole JSON in memory, and writes relative to a cwd that moves (Confirmed by code)
- **Status:** 🟡 Tree mutation during export #750: `exportTree` holds the session's tree read lock, which the `Deleter` needs for writing. Remains ⬜: `os.Create` overwrite, file created before encoding, whole export in a `bytes.Buffer`, relative name, export under `--no-delete` (`internal/tui/actions.go:389-413`).
- **Where:** `actions.go:479-560`.
- **Problem:**
  - `os.Create(ui.exportName)` truncates an existing file. The default name `export.json` is relative to the process cwd, which `--change-cwd` (`show.go:78-87`) and `b` (finding 10) change.
  - The file is created before encoding, so an encode error leaves an empty or truncated file.
  - The entire export is built in a `bytes.Buffer`, which can be gigabytes for tens of millions of items.
  - The `exporting` page does not block keys, so a deletion can mutate the tree while `EncodeJSON` walks it.
  - Export is allowed under `--no-delete`, although `SetNoDelete` documents "disables all write operations" (`tui.go:482`).
- **Suggestion:** Resolve the name against the launch directory and refuse to overwrite (or confirm). Stream through `bufio.NewWriter(file)` into a temp file and rename it into place. Add `exporting` to the blocking-modal list. Either respect `noDelete` or fix the comment.

### ⬜ 16. [Low] Ctrl+Z error path deadlocks, and the force-cast defeats the mock (Confirmed by reading tview v0.42.0)
- **Status:** ⬜ Open: unchanged at `internal/tui/keys.go:190-206` (`ui.app.(*tview.Application)` and `showErr` under `termApp.Lock()`).
- **Where:** `keys.go:190-206`, `stop_other.go:11-22`.
- **Problem:** `handleCtrlZ` holds `termApp.Lock()` and, on error, calls `showErr`. `showErr` calls `app.SetFocus`, which takes `a.Lock()` (tview `application.go:838`), so the goroutine deadlocks on itself. If `syscall.Kill` fails, `stopProcess` waits forever on `<-sigChan`. `ui.app.(*tview.Application)` panics with the mocked app. This is architecture-todo P9's item, still valid; the cast is now at `keys.go:193`.
- **Suggestion:** Return early if `Kill` fails. Defer `showErr` with `QueueUpdateDraw` after the lock is released. Add `Lock`/`Unlock` (or a `SuspendProcess`) to `common.TermApplication`.

### ⬜ 17. [Low] `quitNow` prints marked paths before stopping the screen (Suspected)
- **Status:** ⬜ Open: `internal/tui/tui.go:430-433` still prints before `Stop()`.
- **Where:** `tui.go:432-435` vs `keys.go:254-260`.
- **Problem:** `doQuit` calls `Stop()` (synchronous `screen.Fini()`) and then prints. `quitNow` prints while the alternate screen is still active. When stdout is the terminal, the output is probably cleared by `Fini`, so Ctrl+C or SIGTERM quits lose the printed paths.
- **Suggestion:** Swap the order to match `doQuit`.

### ⬜ 18. [Low] Smaller UI-state bugs (Confirmed by code)
- **Status:** ⬜ Open: all items unchanged (`showMessage`, header re-added in `status.go`/`show_file.go`, `ignoredRows` index mismatch in `showDir`, `clearTerminalProgress` per key, `cmd.Start` without `Wait` in `openItem`, `Q` at the virtual root, `utils.go:28` division).
- **Overlapping messages:** `showMessage` (`show.go:374-385`) captures the *current* header as "previous". If two messages arrive within 2 s, the header ends up showing the first message permanently.
- **Hidden header comes back:** `toggleStatusBar` (`status.go:31-44`) and the file viewer grid (`show_file.go:103-107`) always add `ui.header`, ignoring `headerHidden`. Background deletion therefore brings the header back.
- **Wrong bar scaling with filters:** `showDir` indexes `ignoredRows` by the unfiltered counter `i` in the maxima pass (`show.go:130-156`) but by the filtered `rowIndex` when rendering. With a name or type filter plus ignored rows, the bars use the wrong denominator.
- **Terminal escape on every key:** `clearTerminalProgress()` runs on every key press (`keys.go:213`), writing an OSC sequence to stderr each time. It also goes into a redirected stderr log.
- **Zombie processes:** `openItem` calls `cmd.Start()` and never `Wait`/`Release` (`actions.go:472-476`). Each `o` leaves a zombie until gdu exits.
- **`Q` at the virtual root:** `Q` prints `(multiple)` (`keys.go:258`), which is not a path. Refuse it as `--change-cwd` is refused.
- **Possible hang on zero-size devices (Suspected):** `getDeviceUsagePart` divides by `item.Size` (`utils.go:28`). For a zero-size device the result is NaN, and `int(NaN)` is MinInt64 on amd64. `getUsageGraph` then loops about 9e17 times (`utils.go:46`). Guard `Size <= 0`.

### 🟡 19. [Nit] Small code and text issues
- **Status:** 🟡 The double `RemovePage(acting)` is gone (#739, merged; `deleteTargets` removes it once). Remains: tab-indented help lines, the `SetNoDeleteWithFilter` comment, the "changing cwd" log after failure, and unescaped hard-link paths, device names/mount points and `err.Error()`.
- `marked.go:98-99` calls `RemovePage(acting)` twice.
- The `space`/`p`/`y`/`I` help lines are indented with tabs (`show.go:46-49`), so they render misaligned.
- `SetNoDeleteWithFilter`'s comment says "SetNoDelete" (`tui.go:501`).
- `followCurrentDirWithCwd` logs "changing cwd" even after a failure (`show.go:83-86`).
- These strings are not escaped for tview markup: the hard-link paths in `showInfo` (`actions.go:421`), device names and mount points (`show.go:297,302`), and `err.Error()` in `showErr`.

## Design suggestions

- 🟡 **Deletion module (architecture-todo P9, still valid, M).** Rechecked against the current code:
  - `UI` now has **88 fields** (P9 said 84) plus 16 in the embedded `common.UI`, and **147 methods** (41 exported, P9 said 127/36) across the same 15 files. There are 35 one-line `Set*`/`Use*` setters in `tui.go`.
  - The `action → deleteFun` switch is copied **3×**, not 4× (`actions.go:327`, `background.go:36`, `marked.go:58`). The confirm dialogs contain no switch. The "build `deleteItems`" block is also copied 3×.
  - Suggested shape: one `type deletion struct{ items []fs.Item; action DeleteAction }`. The items are resolved at confirmation time, which fixes findings 1 and 2. A single `deleteFunFor(action, item)` picks the function. All guards (noDelete, filter, archive, virtual root, `/..`, nil parent, pending duplicates) live in one place: today `noDelete` is only checked inside `confirmDeletion`, so the `askBeforeDelete=false` path skips it (latent). The sync, background and marked paths become different executors of the same plan.
  - Status: #739 did the core: `deleteTarget`s resolved at request time, one `DeleteAction.mode()`, guards in `remove.Deleter`, `noDelete` honoured without asking. Not done: a pending-duplicates guard, and `UI` is still as large. (#739)
- 🟡 **Row identity (S–M).** Replace `markedRows` and `ignoredRows` (`map[int]`) with sets keyed by `fs.Item`. Store the item reference in the cell, which is already done, and derive ✓ and the ignore styling from it. Several "reset marks here" lines disappear. Marks done in #739; `ignoredRows` is still `map[int]`. (#739)
- 🟡 **Single-owner state (M).** Background goroutines (scan, read, delete, progress, status) should never assign `UI` fields. They return values through `QueueUpdateDraw`. Extract `finishScan(root fs.Item, path string, parent fs.Item)` to remove the duplicated completion blocks in `AnalyzePath`/`AnalyzePaths` (`actions.go:111-128` vs `:191-208`). Also share the progress-modal construction with `ReadAnalysis` (`actions.go:220-233` repeats `showScanProgressModal`). Goroutines no longer assign `UI` fields and `startScan` replaced the duplicated completion blocks; `ReadAnalysis` still builds its own modal. (#740)
- ⬜ **Test hook (S).** Replace the 14 `if ui.done != nil { ui.done <- struct{}{} }` sites in production code with one injected `onAsyncDone func()` or a `sync.WaitGroup`. This also lets race tests run the event loop on a separate goroutine, as production does.
- ⬜ **Key dispatch table (S–M).** Use a `map[rune]handler`, consulted only for unmodified `KeyRune` events (finding 3), plus a `map[tcell.Key]handler` for special keys. The help text can then be generated from the same table, which removes the substring matching in `formatHelpTextFor` (`show.go:416-449`).
- ⬜ **Size/count formatting (architecture-todo P1: still valid, S).** `formatWithBinPrefix`/`formatWithDecPrefix`/`formatCount` (`format.go:278-336`) still duplicate `stdout/stdout.go:642-` and `report/export.go:331-`. Moving them to `common.FormatSize` returning a plain string works here because the TUI only injects a color tag between the number and the unit.
- ⬜ **Imported analysis is read-only by default (S).** With `-f`, paths come from a JSON file that may describe another machine or chroot, yet `d`/`e`/`D` and `r` act on the local filesystem at those paths. Consider calling `SetNoDelete()` automatically for `ReadAnalysis`, or warning once.
- ⬜ **Shell (S).** Besides `cmd.Dir` (finding 10), export a marker such as `GDU_SHELL=1` so users can tell they are in a subshell. Do not show `exit status N` as an error, because shells return the last command's status.
- ⬜ **Rescan with deletions in flight (S, Suspected).** If a rescan starts while background deletions are still running, workers keep mutating the replaced subtree. `subtractStats` then walks into live ancestors through the old subtree's `Parent` pointer. Block `r` while `activeWorkers > 0`.

## Test gaps

- ⬜ **Ctrl+letter:** `NewEventKey(KeyRune, 0x04, 0)` (Ctrl+D) and `KeyCtrlE`/`KeyCtrlB` must not open dialogs or spawn a shell. Ctrl+C outside a scan should go through the normal quit path.
- 🟡 **Marks:** marks must follow items across the `a` toggle, a rescan and a background-delete refresh. Delete-marked should remove exactly the marked items. `TestMarksFollowTheirItemsWhenTheListingIsReordered` covers a sort-order change; the `a` toggle, rescan and background refresh are not covered. (#739)
- ⬜ **Duplicates:** queuing the same item twice; the parent's usage must not go negative.
- ⬜ **Mouse:** double-click in the device list, in an empty directory, and while the file viewer, info or export page is open.
- ⬜ **Device list:** Enter after `deviceItemSelected`. User ignore patterns survive `deviceItemSelected`. Mount points with regex metacharacters.
- ⬜ **File viewer:** FIFO (must not block), empty file, a line over 64 KiB, and the descriptor closed on error paths.
- 🟡 **Multi-root:** rescan of a root whose base name matches another root's. Delete or empty at the virtual root. Cancel between roots. Same-name rescan and cancel are covered in `internal/session`, delete at the virtual root in `TestScannedRootIsNotDeletedFromVirtualRoot`; empty at the virtual root is not (finding 12). (#739, #740)
- ⬜ **Quit:** quit with pending background deletions.
- ⬜ **Export:** overwrite of an existing file, and export after `b` or with `--change-cwd`.
- 🟡 **Race tests:** at least one test should run `QueueUpdateDraw` callbacks on a separate goroutine (a pump) while the test goroutine acts as the scan or worker side, so `-race` can see the races in finding 5. `TestBackgroundDeletionWhileBrowsingAndExporting` runs workers and an exporter on other goroutines while rendering; no scan-side pump test yet. (#750)
- ⬜ **Test hygiene:** `TestSpawnShell*` must restore the cwd (`t.Chdir`). `testdir.CreateTestDir` should take `t` and use `t.TempDir()`, or at least fail if `test_dir` already exists. `TestViewFile`, `TestExitViewFile`, `TestDoubleClick` and similar tests should use `require` before dereferencing results.
