# `pkg/analyze` (in-memory analyzers, model, archives, encoding) review

> **Remaining on main (2026-12-02):** 🟡 4 partly fixed · ⬜ 3 open. Fixed findings are removed; the others keep their numbers, which other files refer to. A 🟡 status line says what remains.

## Findings

### 🟡 5. [Medium] Hard-link identity is the inode alone, without the device (Confirmed)
- **Status:** 🟡 Key is `(dev, ino)` for the analyzers that total while scanning (`inodeKey`, #746, merged) and for the in-memory tree (`fs.InodeKey`, `Dir.Dev`, #749). Remaining: Windows still identifies no hard links (`dir_windows.go`), and with `--follow-symlinks` several links to an `nlink == 1` target are each counted.
- **Where:** `dir_unix.go:15-16,28-30,66-67`, `dir_linux-openbsd.go:15-16,29-31,68-69`;
  consumers `file.go:111-124`, `parallel_top_dir.go:135,273`, `sqlite.go:1028`.
- **Problem:** `Mli = stat.Ino` whenever `Nlink > 1`. Inode numbers are only unique per
  device. Crossing mounts is the default, for example scanning `/` with several
  ext4/xfs volumes, or APFS system and data volumes. Two unrelated multi-link files on
  different devices with the same inode number are then treated as one: the second is
  counted as 0 bytes and flagged `H`. Related gaps:
  - On Windows `Mli` is always 0, so `WinSxS`-style hard links are counted many times.
  - With `--follow-symlinks`, several links to one target with `nlink == 1` are each
    counted. `du -L` counts the target once.
- **Suggestion:** Key hard links on `(dev, ino)`, for example
  `type InodeKey struct{ Dev, Ino uint64 }` in `fs.HardLinkedItems`. That is also the
  natural interface for the P4 `HardLinkTracker`.

### 🟡 7. [Medium] `concurrencyLimit` is sized once at package init and ignores `--max-cores` (Confirmed)
- **Status:** 🟡 Analyzer fixed in #747: `walkTree` sizes its slots from `GOMAXPROCS` at scan start (`walk.go:81`), per scan. Remaining: `internal/remove/deleter.go:324` still sizes `concurrencyLimit` at package init.
- **Where:** `parallel.go:13`; set in `cmd/gdu/app/app.go:456`. The same pattern is in
  `pkg/remove/parallel.go:11`.
- **Problem:** `make(chan struct{}, 2*runtime.GOMAXPROCS(0))` runs before `main`.
  `--max-cores 1` later lowers `GOMAXPROCS`, but the semaphore stays at `2*NumCPU`
  (30 on this machine). Blocking `ReadDir`/`lstat` syscalls spawn threads beyond
  `GOMAXPROCS`, so I/O concurrency is not reduced. Reducing it is the reason users pass
  `-m` on HDDs and NFS. The channel is also shared by every analyzer instance in the
  process, including the web UI's background rescans.
- **Suggestion:** Make the limit an analyzer field set from `GOMAXPROCS` at
  `AnalyzeDir` time, or from an explicit `SetMaxConcurrency(n)`. Do the same in
  `pkg/remove`.

### ⬜ 9. [Medium] `followSymlink` resolves a relative link target against the process CWD (Confirmed)
- **Status:** ⬜ Open: still `os.Lstat(target)` on the raw relative `Readlink` result (`pkg/analyze/symlink.go:44`).
- **Where:** `symlink.go:26-47`
- **Problem:** When `filepath.EvalSymlinks` fails (dangling chain, `ELOOP`, permission),
  the code falls back to `os.Readlink` and then `os.Lstat(target)` on the **raw,
  possibly relative** target. That target is resolved against gdu's working directory,
  not the link's directory. In my reproduction a self-loop `scan/loop -> loop` returned
  the 77777-byte file `loop` from the CWD, with no error.
- **Suggestion:** Resolve relative targets against `filepath.Dir(path)` before `Lstat`.
  Better, on EvalSymlinks failure return the error (or the annex info) and never stat
  the raw target.

### ⬜ 12. [Low] The preview snapshot drops symlink targets and costs a full deep copy (Confirmed)
- **Status:** ⬜ Open: `snapshotFile` (`file.go:327`) still omits `Symlink`, and `GetCurrentDir` still deep-copies the whole tree.
- **Where:** `file.go:350-364` (`snapshotFile`), `analyzer.go:57-63`
- **Problem:** `snapshotFile` copies every field except `Symlink`. In the preview,
  symlinks report `GetType()=="Other"` with no target, while the live tree reports
  `"Symlink"`. Separately, every preview entry (Tab) deep-copies the whole tree scanned
  so far. On a multi-million-item scan that is a transient doubling of tree memory,
  done on the UI goroutine (`tui/keys.go:308`).
- **Suggestion:** Copy `Symlink`. Long-term, snapshot lazily: snapshot a directory only
  when the preview navigates into it.

### 🟡 13. [Low] JSON encoding: invalid UTF-8 names are lost, special files lack `notreg`, and encoding is slow (Confirmed)
- **Status:** 🟡 Only the lock inconsistency is gone (#749/#750: no `fileFlagMu`, no per-dir locks, flags immutable). Still open: `json.Marshal` names (invalid UTF-8, HTML escaping, `encode.go:129`), `getFlag` marks only symlinks/sockets (`parallel.go:132`), reflection cost.
- **Where:** `encode.go:120-127`, `encode.go:105-110`, `parallel.go:225-230`
- **Problem:**
  - `json.Marshal(name)` replaces invalid UTF-8 bytes (legal in Linux filenames) with
    U+FFFD. `"a\xffb<c>"` was encoded as `"a�b\u003cc\u003e"`. After import, paths no
    longer match the disk, so rescan and delete target non-existent names.
  - `<`, `>` and `&` are HTML-escaped needlessly.
  - `getFlag` marks only symlinks and sockets with `@`, so FIFOs and device nodes are
    exported as regular files (no `notreg`).
  - `EncodeJSON` reads `Flag` without `fileFlagMu` or `Dir.m`, while `GetFlag` takes
    them. That is benign after a scan but inconsistent.
  - `json.Marshal` with reflection, plus two small allocations per item, adds up at
    10M items.
- **Suggestion:** Write a small string appender that escapes `"`, `\` and control
  characters and emits invalid bytes the way ncdu does, or as `\u00XX` with a flag.
  Use `strconv.AppendInt` into one reused buffer. Treat any non-regular,
  non-directory mode as `notreg`.

### ⬜ 14. [Low] FIEMAP exclusive size is not clamped to `st_blocks` on Linux, unlike macOS (Confirmed from code)
- **Status:** ⬜ Open: `extentBytes`/`measure` in `exclusive_linux.go` still return unclamped extent lengths.
- **Where:** `exclusive_linux.go:108-117` vs `exclusive_darwin.go:143-146`
- **Problem:** Extent lengths are logical (the comment admits this). On btrfs with
  compression, `exclusive` can exceed the file's disk usage. That contradicts the
  glossary, where exclusive size is *part of* disk usage, and macOS clamps
  (`min(private, usage)`).
- **Suggestion:** Clamp with `exclusive = min(exclusive, usage)` and
  `shared = min(shared, usage-exclusive)`, or scale by `usage/(exclusive+shared)` when
  any extent has `FIEMAP_EXTENT_ENCODED`.

### 🟡 16. [Nit] Small items (Confirmed)
- **Status:** 🟡 Fixed: unreadable-archive fallback keeps `Symlink` (#746, merged: `resolveFile` falls through to a normal entry); `subtractStats` cast replaced by `statsHolder.adjustStats` (#749). Still open: `4096` dir sizes, `getZipFileSize` re-parse (`entry.go:134`), `CollectTopFiles(dir, 0, …)` panic (`top.go:37`), `SimpleDir.GetPath()` concatenation (`top_dir.go:54`).
- `zipdir.go:164-165`, `tardir.go:241-242`: `Size/Usage: 4096` is still there.
  Architecture-todo P2 "Remaining" is still valid.
- `getZipFileSize` re-opens and re-parses the central directory that `processZipFile`
  just read (`parallel.go:143-157`). Compute the sums in one pass. The values are
  overwritten by `updateStats` anyway (finding 3).
- `CollectTopFiles(dir, 0, …)` panics: `top.go:35-37` slices to empty and then reads
  `Items[0]`. Guard `count <= 0`.
- `subtractStats` panics through `parent.(*Dir)` when an ancestor is a `ZipDir`/`TarDir`
  (`file.go:558`). Use an interface with a `subtractStats` method.
- `SimpleDir.GetPath()` for root `/` returns `"///"` and for `/tmp` returns `"//tmp"`
  (`top_dir.go:90-92`). Use `filepath.Join` as `Dir.GetPath` does.
- The fallback `File` for an unreadable archive loses `Symlink` (`parallel.go:146-151`).

## Design suggestions

1. 🟡 **P0 (still the top item), with archive and hard-link handling inside it (L).**
   Re-verified above: all three original claims still hold, and finding 8 adds five
   more divergences. Extract `resolveEntry(dirPath, os.DirEntry) (entry, stats, skip)`.
   Have it own filtering, symlink following, the time filter, the archive decision
   (with the `IsRegular`/budget fixes from findings 2-4), the platform stat, exclusive
   size and the `(dev, ino)` key. Keep analyzers as storage adapters. That fixes
   findings 2, 3 and 8 in one place, and the parity tests become tests of a single
   function. Done in #746/#747 (`resolveFile`, `walkTree`, `(dev, ino)` tracker); archive budget and accounting not included.
3. ⬜ **Shrink `File` (L).** Measured with `unsafe.Sizeof`:
   - `File` is 112 B.
   - `Dir` is 96 B plus a separately allocated `*File` (112 B): two allocations,
     208 B.
   - `ZipFile`/`TarFile` are 40 B plus a `File`; `SimpleFile` is 96 B.

   A file therefore costs about 112 + 16 (slot in the parent's `Files`) + 16-32 (name)
   ≈ 150-160 B. Cheap wins inside `File`:
   - `Mtime time.Time` (24 B) → `int64` Unix nanoseconds (8 B).
   - `Symlink string` (16 B, almost always empty) → a side map or a `SymlinkFile` type.
   - `SharedUsage` (8 B, only with `--exclusive-size`) → a side table.
   - `Parent fs.Item` (16 B) → `*Dir` (8 B).

   Together that is 112 → 64 B (the next size class), about 30% less per file across
   the tree, or roughly 0.5 GB at 10M files. Embedding `File` by value in `Dir` saves
   one allocation per directory. The fields are public and used by
   `report`/`tui`/`remove`, so this needs P3/P6 first or a staged migration.
4. ⬜ **Cheaper per-entry syscalls and allocations (M).**
   - `entryPath := filepath.Join(path, name)` is built for every file
     (`parallel.go:101`), but on Unix it is only needed for symlinks, archives and
     exclusive size. Build it lazily (`path + sep + name`, as top-dir does).
   - `os.ReadDir` sorts every directory, which the parallel analyzer does not need.
     Use `(*os.File).ReadDir(-1)`.
   - `DirEntry.Info()` does an `lstat` by full path. `unix.Fstatat(dirfd, name,
     AT_SYMLINK_NOFOLLOW)` avoids repeated path walks on deep trees.
   - `progressCurrentItemName.Store(path)` boxes a string per directory; storing a
     `*string` avoids that.
5. 🟡 **Cheaper post-scan passes (S).**
   - `Dir.updateStats` copies every directory's `Files` slice (`file.go:514`) on each
     `UpdateStats`, which is a full-tree transient allocation.
   - `walkDir` (`top.go:49-57`) sorts every directory just to visit it.
   - `TopList.Add` re-sorts the whole list on every insert.

   Iterate in place, iterate without sorting, and use `container/heap` respectively. The `Files` copy in `updateStats` is gone (#750); `walkDir` sorting and `TopList.Add` re-sorting remain.
6. ⬜ **Mark stopped-scan directories (S).** A Stopped scan leaves partially listed
   directories that look complete, and the JSON export cannot tell them apart. That is
   the same problem `read_error` solves (`encode.go:46-50`). Setting `.` (or a distinct
   flag) on directories whose loop broke on `IsCancelled()` keeps the glossary's "as
   if finished" browsing while making exports honest.

## Test gaps

- 🟡 **Archive safety:**
  - Zip and tar entries with `../`, `/abs`, `a/../../b` and empty names: assert that
    every `GetPath()` stays under the archive path.
  - An integration test in `pkg/remove` or `tui` that "empty" or parallel-delete on an
    archive never touches a path outside it (the reproduction behind finding 1). The `pkg/remove` integration test exists (`deleter_test.go`, `../victim` zip, #739); a parser test that `GetPath()` stays under the archive does not.
- ⬜ **Archive totals parity:** compressible `.tar.gz` and `.zip` content. Assert that the
  archive node's usage equals `st_blocks`, that the root usage matches `TopDirAnalyzer`
  and sqlite, and that the root mtime is not "now".
- ⬜ **Archive limits:** an `.xz` whose header dict exceeds the cap is rejected or falls
  back. A header-only gzip bomb is bounded.
- 🟡 **Parity matrix:** extend `parityAnalyzers()` / `TestTopDirAnalyzerUsageParity` to
  cover followed symlinks with a time filter, all files filtered (apparent size, not
  only usage) and archives. Each of these exposes a current divergence (finding 8). Followed symlinks with a time filter (#746) and all files filtered (#747) are covered; archives are not.
- 🟡 **Preview:** `GetCurrentDir()` is non-nil mid-scan for every analyzer the TUI can use
  (sequential currently fails). The snapshot keeps `Symlink`/`GetType()`. `TestPreviewDuringScan` covers parallel and sequential (#747); the snapshot `Symlink` check is missing.
- ⬜ **`followSymlink`:** a dangling or looping relative link must not resolve through the
  CWD (use `t.Chdir`).
- ⬜ **JSON:** round-trip of a name with invalid UTF-8, and a FIFO or device exported with
  `notreg`.
