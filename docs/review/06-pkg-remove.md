# `pkg/remove` review

> **Remaining on main (2026-12-02):** 🟡 3 partly fixed · ⬜ 8 open. Fixed findings are removed; the others keep their numbers, which other files refer to. A 🟡 status line says what remains.

## Findings

### ⬜ 2. [High] Recursive delete crosses filesystem boundaries and removes content that was never shown (Confirmed: `os.RemoveAll` semantics)
- **Status:** ⬜ Open: `Deleter.remove` still uses `os.Root.RemoveAll` (internal/remove/deleter.go), which crosses mount points; no nested-mount or `st_dev` check. #739 lists a same-device restriction as a follow-up. The trash `removeAll(src)` is unchanged.
- **Where:** `pkg/remove/remove.go:12`, `pkg/remove/parallel.go:32,54`; also `trash.go:206` (`removeAll(src)` after a cross-device copy).
- **Problem:** `os.RemoveAll` descends into everything below the path: mount points, bind mounts, and directories hidden from the scan by `--no-cross`, `-i`, `-I`, `-H` or the default ignores (`/proc,/dev,/sys,/run` are only ignored when they are at those exact paths). Example: the user scans `/srv` with `-x`, so `/srv/backup/nas` (NFS) is excluded and its size is not counted. Deleting `/srv/backup` then wipes the NAS. The rmdir of the mount point fails with `EBUSY` only at the very end, after its contents are gone. The same happens with a bind mount of `$HOME` inside a container rootfs or chroot that the user deletes.
- **Why it matters:** This is the `rm -rf` hazard that `rm --one-file-system` exists for. The confirmation dialog shows only the name, and the size shown under-reports what will be destroyed.
- **Suggestion:** Before removing a directory, check whether any mount lies inside it, using `device.Getter.GetMounts()` together with the same `nestedPath` logic as `device.GetNestedMountpointsPaths`. If one does, refuse or require an explicit second confirmation. Better still, delete with an `openat`/`unlinkat` walk that compares `st_dev` with the item's root and skips or refuses on a mismatch. With `--no-cross` this should be the default.

### ⬜ 5. [Medium] The cross-device fallback is not a safe move (Confirmed from code)
- **Status:** ⬜ Open: `movePath`/`copyRecursively` in internal/remove/trash.go unchanged.
- **Where:** `pkg/remove/trash.go:194-254`, `trash.go:90-96`.
- **Problem:** Several separate defects:
  1. **Orphaned copy and partially deleted source.** If `copyRecursively` succeeds but `removeAll(src)` fails, `movePath` returns the error and the caller deletes the `.trashinfo` (`trash.go:91`). The full copy stays in `files/` with no info file, so trash UIs cannot see or restore it, while the source is partly deleted and the tree is unchanged. One realistic way to hit this: trashing a directory that *is* a mount point, such as `/mnt/usb` scanned without `-x`. The result is `EXDEV`, then a full copy into `$HOME`, then `RemoveAll` empties the USB drive, then `EBUSY` on the final rmdir, then the info file is removed.
  2. **Data written during the copy is lost.** `RemoveAll(src)` deletes files created in `src` after `copyRecursively` read the directory. They never reach the trash.
  3. **The rollback can delete someone else's entry.** If `dst` appears between the reservation and the copy (`mkdir`/`O_EXCL` returns `EEXIST`), `removeAll(dst)` at `trash.go:203` deletes that entry, not ours.
  4. **Read-only directories cannot be copied.** `mkdir(dst, info.Mode().Perm())` creates, say, a `0555` directory, and creating children inside it fails with `EACCES` for non-root users. Go's module cache (`~/go/pkg/mod`) is entirely read-only directories and is a common thing to clean up.
  5. Sparse files are expanded, and hardlinks, timestamps, ownership and xattrs are lost. Copying a large tree into the home filesystem can fill it with `ENOSPC` while freeing nothing. All of this runs synchronously with no progress or cancel.
- **Why it matters:** The function is called "move to trash", and users expect it to be lossless and fast.
- **Suggestion:** Only roll back a `dst` you created yourself. Create the directory as `0700` and `chmod` to the original mode after its children are copied. Once the copy has succeeded, *keep* the `.trashinfo` even if removing the source fails, and report a "trashed, but N entries could not be removed" error. Delete only the entries that were copied: unlink each file right after it is copied, then rmdir directories bottom-up, never `RemoveAll`. Longer term, implement `$topdir/.Trash/$uid` (sticky-bit check) and `$topdir/.Trash-$uid` as the spec recommends, so a cross-device trash becomes a rename. That would be a new decision next to ADR 0002, not a reversal of it. Until then, consider refusing to trash across devices above a size threshold.

### ⬜ 6. [Medium] The tree is not updated after a partial failure (Confirmed from code)
- **Status:** ⬜ Open: `Deleter.remove` returns on `RemoveAll` error before `dir.RemoveFile`, and `removeSubdirsParallel` errors return before the files are tried; the TUI does not resync the tree.
- **Where:** `pkg/remove/remove.go:12-15`, `parallel.go:44-57`, `trash.go:202-206`.
- **Problem:** When `RemoveAll` fails halfway (permission denied deep in the tree, `EBUSY` on a mount point, a read-only bind mount), most of the subtree may already be gone, but the code returns before `dir.RemoveFile`. `ItemFromDirParallel` is worse: sibling subdirectories are removed concurrently, one fails, and the function returns before even trying the remaining plain files. The tree is still left fully intact. The web UI works around this with `ui.treeChanged()` (`webui/cleanup.go:170`). The TUI just shows the error, and from then on all sizes are overstated.
- **Why it matters:** gdu's totals become wrong in exactly the situation where the user is trying to free space.
- **Suggestion:** On error, prune the item's subtree against the disk: walk the in-memory children, `Lstat` each path, call `RemoveFile` for each missing one, and set the `!` flag on the directory. Alternatively, return a typed `*PartialError` so callers can rescan the parent.

### 🟡 7. [Medium] `EmptyFileFromDir` corrupts the tree's bookkeeping, and with SQLite the file disappears (Confirmed: the test even documents it)
- **Status:** 🟡 #757: `analyze.ReplaceEntry` counts the emptied file, so the item count no longer drops. Remains: the replacement still drops `Mtime`, `Symlink`, `Mli` and `SharedUsage`, the other links of a hard-linked file keep their size, and `SqliteItem.AddFile` is a no-op, so with SQLite the file still vanishes.
- **Where:** `pkg/remove/remove.go:29-37`; `pkg/remove/remove_test.go:49,53` ("RemoveFile decrements, AddFile doesn't increment").
- **Problem:** `RemoveFile` subtracts the item count from every ancestor, but `Dir.AddFile` (`pkg/analyze/file.go:367`) does not add it back. Each *empty* therefore lowers the Displayed item count by one, although the file still exists (see ADR 0001). The replacement `analyze.File` also drops `Mtime`, `Symlink`, `Mli` (hard-link identity) and `SharedUsage`. With the SQLite analyzer, `SqliteItem.RemoveFile` deletes the row from the database and `SqliteItem.AddFile` does nothing (`pkg/analyze/sqlite.go:761`). The emptied file vanishes from the listing and from the persisted DB. Truncating a hard-linked file also empties every other link, but the other links in the tree keep their old size.
- **Why it matters:** Counts and sort orders become wrong, mtime-based views break, and the SQLite DB stops matching the disk.
- **Suggestion:** Do not rebuild the item. Add a mutator to the directory facet, such as `SetFileSize(item, size, usage)`, that adjusts the item and its ancestors' size and usage in place (this fits architecture-todo P3, the split of `fs.Item`, which is still valid). Fix the test so it asserts the item count is unchanged.

### ⬜ 8. [Low-Medium] `.trashinfo` `Path=` corrupts filenames that are not valid UTF-8 (Confirmed: logic reproduced)
- **Status:** ⬜ Open: `escapeTrashPath` still iterates runes (internal/remove/trash.go).
- **Where:** `pkg/remove/trash.go:181-188`.
- **Problem:** `for _, r := range p` turns every invalid byte into U+FFFD, which is then percent-encoded as `%EF%BF%BD`. `/tmp/caf\xe9` (a Latin-1 name, legal on Linux) is written as `/tmp/caf%EF%BF%BD`. Restoring sends the file to a different, wrong name, and trash UIs show garbage.
- **Suggestion:** Iterate over bytes: `for i := 0; i < len(p); i++ { c := p[i]; if unreserved(c) { b.WriteByte(c) } else { fmt.Fprintf(&b, "%%%02X", c) } }`. Add a test with a non-UTF-8 name.

### ⬜ 9. [Low-Medium] Long names cannot be trashed (Confirmed from code)
- **Status:** ⬜ Open: `reserveTrashInfo` unchanged; no name shortening.
- **Where:** `pkg/remove/trash.go:121,131`.
- **Problem:** The info file name is `candidate + ".trashinfo"` (10 more bytes), and collisions add `.N`. A file whose name is longer than about 245 bytes gets `ENAMETOOLONG` from `writeTrashInfo`, and the trash fails, although the item could be renamed into `files/`.
- **Suggestion:** Shorten `base` (on a UTF-8 boundary, keeping the extension) so `len(candidate)+10 <= 255`. While there, consider the more common `name.2.ext` style over `name.ext.2`, which breaks file associations in trash UIs (cosmetic).

### 🟡 10. [Low] `ItemFromDirParallel` starts unbounded goroutines and only parallelises one level (Confirmed from code)
- **Status:** 🟡 Partly, #739: `ItemFromDirParallel` became `removeSubdirsParallel` using `wait.Go` (no missed `Done`); still one goroutine per subdirectory before the semaphore, only one level, and `concurrencyLimit` is sized at package init.
- **Where:** `pkg/remove/parallel.go:22-42`.
- **Problem:** A goroutine is started for every child directory *before* it acquires the semaphore. A directory with 100k subdirectories (`node_modules/.pnpm`, hashed caches) creates 100k parked goroutines. Only depth 1 runs in parallel: one huge child is removed serially, and the plain files in `item` wait for the final serial `RemoveAll`. `wait.Done()` is not deferred. The semaphore is a package-level global sized when the package is initialised, so it ignores later `GOMAXPROCS` changes (`--max-cores` calls `runtime.GOMAXPROCS` after init).
- **Suggestion:** Acquire the semaphore before `go`. Use `errgroup.Group` with `SetLimit`, and `defer wait.Done()`. Consider a worker pool that recurses (removing files first, then rmdir bottom-up), so deep trees benefit too.

### ⬜ 11. [Low] Trash command: no timeout, and an unrelated stat error counts as "gone" (Confirmed from code)
- **Status:** ⬜ Open: `trash_command.go` and `trash_darwin.go` unchanged (no timeout, any `Lstat` error counts as gone).
- **Where:** `pkg/remove/trash_command.go:82,106-113`; `trash_darwin.go:36`.
- **Problem:** `exec.Command` has no context or timeout. A command that hangs (a network trash, `gio` waiting for D-Bus) leaves the TUI "Moving to trash..." modal or the web request hanging forever. After success, *any* `Lstat` error (for example `EACCES`) is treated as "the item is gone" and the row is removed. The stderr buffer grows without limit until it is truncated, and `msg[:maxStderrLen]` can cut a multibyte character in half.
- **Suggestion:** Use `exec.CommandContext` with a generous configurable timeout, and set `cmd.WaitDelay`. Only remove the row when `errors.Is(err, fs.ErrNotExist)`. Wrap stderr in a capped writer.

### ⬜ 12. [Low] `XDG_DATA_HOME` is used even when relative (Confirmed from code)
- **Status:** ⬜ Open: `trashDir` still accepts a relative `XDG_DATA_HOME`.
- **Where:** `pkg/remove/trash.go:107`.
- **Problem:** The XDG Base Directory spec says relative values must be ignored. With `XDG_DATA_HOME=foo`, gdu creates `./foo/Trash` relative to the current directory, which may be inside the scanned tree.
- **Suggestion:** `if xdg != "" && filepath.IsAbs(xdg) { ... }`.

### ⬜ 13. [Low] The plan9 build compiles code that cannot run (Confirmed from code)
- **Status:** ⬜ Open: plan9 build files unchanged.
- **Where:** `pkg/remove/trash_command.go:1,24` (`//go:build !windows`, `/bin/sh`), and `trash.go` on plan9.
- **Problem:** Plan 9 has `rc`, not `/bin/sh`, so `--trash-command` always fails there. The XDG trash on plan9 always takes the copy-and-delete path, because cross-directory `os.Rename` returns `ErrInvalid` (`trash_plan9.go:10`), so it has every problem in finding 5.
- **Suggestion:** Give plan9 the same "not supported" stubs as Windows, or document the limitation.

### 🟡 14. [Nit] Smaller issues
- **Status:** 🟡 Partly: the `GetParent() == dir` bullet is fixed in #739 (merged; `Deleter.resolve` refuses an item whose path is not `dir`/name with `ErrNotInDir`); the retry loop, placeholder-regex help text and Windows message bullets are open.
- `trash.go:83` and `trash.go:118`: a 10,001 × 10,001 nested retry loop. In the worst case that is 10^8 `lstat` and `open` calls. Use a single attempt counter shared by both loops.
- `trash_command.go:37`: the placeholder regex also matches `$10`, `\$1` and `'$1'` (for example `awk '{print $1}'`). ADR 0002 accepts this, but a mention in the `--trash-command` help text would avoid surprises.
- `trash_windows.go:11`: the comment "use Unix XDG trash builds instead" is not something a user can act on. Say plainly that trash is unavailable on Windows (and so is `--trash-command`, `trash_command_windows.go:13`), or implement the Recycle Bin with `SHFileOperationW`/`IFileOperation` (ADR 0002 already notes this).
- `ItemFromDir` and the others never check `item.GetParent() == dir`. A mismatched caller would delete one item and remove a different tree node.

## Design suggestions

- 🟡 **Give the remove-function contract a result (S).** (#757: a `remove.Trash` reports whether the item left its place; no partial result yet) `func(dir, item fs.Item) error` cannot express "succeeded but the item is still there" or "partially removed". The web UI infers it by looking the child up again (`webui/cleanup.go:175`). Return `(Outcome, error)` with `Removed | StillPresent | Partial`, so the TUI and the web UI share one interpretation.
- 🟡 **One `Remover` with a root handle (M).** Combine findings 1-3: a `Remover{root *os.Root, oneFilesystem bool}` built per scanned root, with `Delete`, `Empty` and `Trash` methods, all resolving relative to the root and never following symlinks in the final component. This removes `checkNotRelocated` from the web UI and gives the TUI the same protection. (#739: `remove.Deleter` with an `os.Root` per scanned root and Remove/Empty/Trash modes, `checkNotRelocated` gone from the web UI; no one-filesystem option)
- ⬜ **FreeDesktop top-directory trash (M).** Supporting `$topdir/.Trash/$uid` (require `.Trash` to have the sticky bit and not be a symlink) and the `.Trash-$uid` fallback turns most cross-device trashes into renames. That makes most of finding 5 moot and stops the home filesystem from filling up. Record it as an ADR, since ADR 0002 describes the current home-only behaviour as fixed.
- 🟡 **Put the tree-update policy in one place (S).** (#757: the trash functions no longer touch the tree, the deleter updates it; each still decides "is it gone" itself) Every remover now calls `dir.RemoveFile(item)` itself, with slightly different "is it gone?" rules (`trash_command.go:82` versus `trash_darwin.go:36` versus none in `ItemFromDir`). One helper `syncAfterRemoval(dir, item)` that `Lstat`s and prunes would also fix finding 6.
- ⬜ **Stop building concrete `analyze.File` values in `pkg/remove` (S).** `EmptyFileFromDir` is the only reason `pkg/remove` imports `pkg/analyze`. A size-update mutator on the directory facet (architecture-todo P3, still valid) removes the dependency and finding 7.

## Test gaps

- 🟡 `EmptyFileFromDir` on a symlink: the target must stay intact and an error must be returned. Also on a FIFO and on a hard-linked file. (#739: symlink and FIFO covered; hard-linked file not)
- ⬜ `EmptyFileFromDir` must keep `ItemCount`, `Mtime` and `Mli`. Fix the assertions at `remove_test.go:49,53`, which currently lock the bug in. Add a SQLite-backed variant.
- ⬜ Partial failure: make a nested directory unremovable, call `ItemFromDir` or `ItemFromDirParallel`, and check that the tree no longer lists the children that are gone. The current `parallel_linux_test.go` only checks the error text.
- ⬜ `escapeTrashPath` with invalid UTF-8 (`"/tmp/caf\xe9"` must become `"/tmp/caf%E9"`).
- ⬜ `reserveTrashInfo` with a 250-byte name.
- ⬜ `movePath` with the `EXDEV` fallback where `removeAll(src)` fails: the info file must be kept and the error must say the item was partly trashed. Also a read-only source directory (`0555`) and a `dst` that appears during the copy (the rollback must not delete it).
- ⬜ `renameNoReplace` returning `EINVAL` or `ENOSYS`: it should fall back (inject through `trashOS.rename`).
- ⬜ `TrashCommand` with a command that sleeps longer than the timeout, once a timeout exists.
- ⬜ A mount boundary inside a deleted directory. This could be a Linux-only test using a bind mount behind a privilege check, or a unit test of the "contains nested mount" guard with a fake `DevicesInfoGetter`.
