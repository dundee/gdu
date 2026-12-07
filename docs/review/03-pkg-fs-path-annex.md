# `pkg/fs`, `pkg/path`, `pkg/annex` review

> **Remaining on main (2026-12-02):** 🟡 5 partly fixed · ⬜ 8 open. Fixed findings are removed; the others keep their numbers, which other files refer to. A 🟡 status line says what remains.

## Findings

### 🟡 3. [High] `Files.Remove` does nothing when the item is missing, and callers subtract its stats anyway (Confirmed)
- **Status:** 🟡 Badger case fixed in #742: stored placeholders keep their identity, so `RemoveFile` finds them; a double removal is refused by the `Deleter`'s "not an entry of dir" check (#739). Remains: `Files.Remove` still returns no found flag and `Dir.RemoveFile`/`StoredDir.RemoveFile` still subtract on a miss (`pkg/analyze/file.go:443`).
- **Where:** `pkg/fs/file.go:90-96`; `pkg/analyze/file.go:531-537`; `pkg/analyze/stored.go:331-341`.
- **Problem:** `Remove` returns `f` unchanged when `IndexOf` misses, with no signal to the caller. `Dir.RemoveFile` and `StoredDir.RemoveFile` then run `subtractStats(item)` unconditionally. For `StoredDir`, the items handed out by `GetFiles` are new objects for every subdirectory (`stored.go:294-307`), so `==` never matches. Reproduced: `dir.RemoveFile(sub)` left `sub` listed by `GetFiles` (it reloads from `f.Files` plus badger), while the parent size dropped to 10.
- **Why it matters:** With `--db x.badger`, deleting a directory in the TUI (`pkg/remove/remove.go:17`) removes it from disk, but it stays listed with its old size while the ancestor totals shrink. The same silent no-op double-subtracts when the same item is removed twice, for example when marked items are queued twice for background deletion. `TestRemoveStoredFile` (`pkg/analyze/stored_test.go:84`) only removes a *file*, which keeps its identity, so it misses this.
- **Suggestion:** `func (f Files) Remove(item Item) (Files, bool)`, and subtract stats only when it returns true. For `StoredDir`, match on name (unique within a real directory) or make `loadFiles` keep the stub's identity.

### 🟡 6. [Medium] `Files.Remove`/`RemoveByName` shift the shared backing array in place (Confirmed mechanism; impact Suspected)
- **Status:** 🟡 The race is gone in #750: the export and the deleter are serialised by the session's tree lock (`TestBackgroundDeletionWhileBrowsingAndExporting`). Remains: `Files.Remove` still shifts the backing array in place, no copy-on-write (`RemoveByName` and `RemoveFileByName` are gone in #757).
- **Where:** `pkg/fs/file.go:95,104`; `pkg/analyze/file.go:600`; `pkg/analyze/stored.go:439`.
- **Problem:** `append(f[:i], f[i+1:]...)` writes into the original array. Anyone still holding the old header sees a corrupted view. Reproduced: `held := files; files = files.Remove(a)` gives `held = [b c c]`. `Dir.EncodeJSON` ranges `f.Files` with no lock (`pkg/analyze/encode.go:53,62`). The TUI export runs in a goroutine (`tui/actions.go:517-546`) while background deletion (`tui/background.go`) can be calling `Dir.RemoveFile` on the same directory.
- **Why it matters:** The export can emit one child twice and skip another, which corrupts the JSON (duplicate names). This is also a data race under `-race`. Note that `slices.Delete` would be worse: since Go 1.22 it nils the tail, so a stale holder would dereference nil.
- **Suggestion:** Copy-on-write in `Remove`:
  ```go
  out := make(Files, 0, len(f)-1)
  out = append(out, f[:i]...)
  return append(out, f[i+1:]...), true
  ```
  Readers that captured the old header then keep a consistent snapshot. Also document that `Files` returned from a `Dir` must be treated as immutable.

### ⬜ 7. [Medium] Removal is O(n) per item, so bulk deletion is quadratic and runs under the write lock (Confirmed, benchmarked)
- **Status:** ⬜ Still a linear `IndexOf` + shift per removal (`pkg/fs/file.go:93-108`), now under the tree write lock; no batch API.
- **Where:** `pkg/fs/file.go:70-105`; the callers hold `Dir.m.Lock()` while scanning (`pkg/analyze/file.go:532-534,593-601`).
- **Problem:** Each removal does a linear `IndexOf` plus a shift. "Empty directory" (`tui/background.go:52-60`), marked-item deletion and the web cleanup all remove children one at a time. Removing every entry in random order took 0.37 s for 25k entries, 1.36 s for 50k, 4.7 s for 100k and 19 s for 200k, for the slice bookkeeping alone. Readers (`GetSize`, `GetFilesLocked`) block for the whole time.
- **Suggestion:** Add a batch `RemoveAll(set map[Item]struct{})` that compacts once, or keep the copy-on-write `Remove` and let callers removing many children use the batch API. Store each child's index if single removals must stay fast.

### ⬜ 8. [Medium] Dataless-materialization prevention misses the device picker and leaks into the spawned shell (Confirmed)
- **Status:** ⬜ Still called only in the `default:` branch of `runAction` (`cmd/gdu/app/app.go:854`); no restore for children, error still lacks errno.
- **Where:** `pkg/fs/dataless_darwin.go:53`; the only call site is the `default:` branch of `runAction` (`cmd/gdu/app/app.go:805-811`).
- **Problem:**
  - `gdu -d` takes the `ShowDisks` branch (`app.go:786-789`), and the scan starts later from `tui.(*UI).deviceItemSelected` → `AnalyzePath` (`tui/tui.go:650`). The policy is never set on that path, so scanning `/` from the device list downloads every iCloud, OneDrive or Dropbox file it touches.
  - `IOPOL_SCOPE_PROCESS` **is inherited by child processes**. Verified: `sysctl -n vfs.nspace.prevent_materialization` run as a child prints 0 before the call and 1 after it, including through `/bin/sh -c`. The shell spawned with `b` (`tui/exec.go:9-17,42`) and any user trash command (`pkg/remove/trash_command.go:109`) therefore run with materialization off, and `cat`/`cp` of cloud files in that shell fail with `EDEADLK`. The doc comment covers the viewer and archives but not this case.
- **Suggestion:** Call the function once, unconditionally, at process start (`main` or the top of `runAction`); it is inert where it does not apply. Add `AllowDatalessMaterialization()` (policy `IOPOL_MATERIALIZE_DATALESS_FILES_DEFAULT` = 0) and wrap `spawnShell` with disable → enable, or document the inheritance. Also include `errno` in the error. Today it only reports "returned -1"; purego's `SyscallN` returns errno.

### 🟡 9. [Medium] `pkg/annex` logs through stdlib `log` to stderr and handles keys without a size badly (Confirmed)
- **Status:** 🟡 Partly fixed in #764: `internal/annex` logs through `log/slog`, whose default gdu sends to `--log-file`, so nothing reaches the screen any more. Still open: keys without a size, the zero-size wrapper on error.
- **Where:** `pkg/annex/annex.go:6,17-19,39-43`.
- **Problem:**
  - It imports the standard `log`, while the rest of gdu uses logrus, whose output is redirected to `--log-file`, `/dev/null` by default (`cmd/gdu/main.go:279`). Nothing redirects stdlib `log`. Reproduced: a dangling annex link prints `2026/11/12 19:37:17 key is is missing backend` straight to stderr, which draws over the tcell screen in TUI mode and over the stdout listing.
  - Keys without a size are normal (`addurl --relaxed`/`--fast` produce `URL--…`), yet they report "key is is missing backend" (wrong reason, and a typo) once per file.
  - On error, `AnnexedFileInfo` returns `&FileInfo{FileInfo: fi}` with `size: 0`, so `Size()` reports 0 instead of `fi.Size()`. The wrapper is documented as "overwrite the size", but here it erases it.
- **Suggestion:** Return `(int64, bool)` or a sentinel error, and let the caller in `pkg/analyze/symlink.go` decide whether to log through logrus. Distinguish "no size field" from "malformed". On failure, return `fi` itself rather than a zero-size wrapper. Drop the redundant `int64(fi.size)` (`:64`).

### ⬜ 10. [Medium] `-A/--show-annexed-size` does nothing without `-L`, and with `-L` present content is counted twice (Confirmed)
- **Status:** ⬜ `followSymlink(path, AnnexedSize)` is still reached only when `FollowSymlinks` is set (`pkg/analyze/entry.go:62`); present content still double-counted.
- **Where:** `pkg/analyze/symlink.go:25-53`; it is reached only under `if a.followSymlinks` (`pkg/analyze/parallel.go:122`, and similarly in the other analyzers); flag help at `README.md:87`.
- **Problem:**
  - `SetShowAnnexedSize` only sets a field. `followSymlink` is never called unless `-L` is also given, and neither the README nor `--help` says so.
  - With `-L`, a link whose content is present resolves to `.git/annex/objects/...`, which is also scanned as a regular file under `.git`. Reproduced on a repo with one present 100 kB object and one missing 5 MB key: root usage was 204800 (twice 102400), with `present.bin` and `.git` each charged 100 kB.
- **Why it matters:** The feature's whole point is "how big is this annex repo", and both results are wrong: 0 for missing content without `-L`, double for present content with it.
- **Suggestion:** Make `-A` imply link inspection for annex links only, without full `-L`. For annex links whose content is present, report usage 0 (the object is already counted under `.git`), or dedupe by the target's `(dev, ino)` through the tracker from Finding 4. Document the interaction.

### ⬜ 12. [Low] Name sort under the virtual root orders by base name while rows show absolute paths (Confirmed)
- **Status:** ⬜ `ByName` still sorts on `GetName()` (`pkg/fs/file.go:170`).
- **Where:** `pkg/fs/file.go:162-167`; `pkg/analyze/virtualroot.go:52-57`.
- **Problem:** Roots `/a/zeta`, `/z/alpha`, `/m/src`, `/b/src` sorted by name ascending come out as `/z/alpha`, `/m/src`, `/b/src`, `/a/zeta`. The visible labels are out of order, and equal base names stay in insertion order.
- **Suggestion:** Sort on `ItemDisplayName(parent, item)`. For example, `ByName` can take a key function, or the virtual root can sort by `GetPath()`.

### ⬜ 13. [Low] Descending order also reverses the name tiebreak (Confirmed)
- **Status:** ⬜ `sortFiles` still wraps the full comparator in `sort.Reverse` (`pkg/analyze/file.go:485`).
- **Where:** `pkg/analyze/file.go:578-579` wraps the full comparators from `pkg/fs/file.go:109-180` in `sort.Reverse`.
- **Problem:** With sort by size, mtime or item count descending (the default), equal items list Z→A. The direction should apply only to the primary key.
- **Suggestion:** Make the comparators direction-aware: `cmp := primary(i,j); if cmp != 0 { return desc ? cmp>0 : cmp<0 }; return natural.Less(...)`. Switching to `slices.SortFunc` with `cmp` also removes the `sort.Interface` boilerplate.

### ⬜ 14. [Low] Sort parsing is duplicated three ways, falls back silently, and an unknown `SortBy` panics (Confirmed)
- **Status:** ⬜ `ParseSortBy`/`ParseSortOrder` unchanged; `sortFiles` still has no `default:` case.
- **Where:** `pkg/fs/file.go:183-204`; `webui/tree.go:400-419`; `tui/sort.go:52-70`; `pkg/analyze/file.go:563-583`.
- **Problem:**
  - `ParseSortBy` maps typos (`itemcount`, `Name`) to size with no warning. `webui.parseSort` accepts `itemcount` and `fs.ParseSortBy` does not.
  - `ParseSortOrder("ASC")` returns descending.
  - Leaving out `SortByApparentSize` is deliberate: callers switch on `ShowApparentSize`, and the documented config values are `size, name, itemCount, mtime` (`README.md:375-377`). That intent is written down nowhere in `pkg/fs`.
  - `SortBy(99)` leaves `sorter` nil in `sortFiles`, so `sort.Sort(nil)` panics.
  - `SortBySize` really means disk usage, and the unnamed `Files.Less` is the usage comparator (`file.go:109`).
- **Suggestion:** Use one `ParseSortBy(s) (SortBy, error)` with case-insensitive matching, used by the config, the web UI and the TUI, and warn on unknown values. Add a `default:` case to the dispatcher. Rename `SortBySize` to `SortByUsage`, or document it, and give `Files.Less` a named `ByUsage` type.

### ⬜ 15. [Low] Sort dispatch lives in `pkg/analyze`, and there is no unsorted iteration or child count (Confirmed)
- **Status:** ⬜ `sortFiles` is still unexported in `pkg/analyze/file.go:470`.
- **Where:** `pkg/analyze/file.go:563` (`sortFiles`, unexported).
- **Problem:** Every `Item` implementer has to repeat the `SortBy` switch, and an outside implementer cannot reach it. Callers that only need a count or a walk still pay for a copy plus an O(n log n) natural sort with locked accessors in every comparison:
  - `tui/utils.go:100` collects and sorts a child directory's entries for *each* displayed row, just to test `len>1`.
  - `tui/utils.go:166` sorts the whole parent to count up to 2.
  - `pkg/analyze/top.go:52` sorts every directory in the tree just to walk it.
- **Suggestion:** Move it to `pkg/fs` as `fs.Sort(files, by, order)`, and add `SortNone` (or an unsorted `Children()`) plus `ChildCount()` to the directory facet.

### ⬜ 17. [Low] `JSONAttributes` vocabulary is stringly typed and lives in `cmd` (Confirmed)
- **Status:** ⬜ Still a `map[string]struct{}` with string literals; #749 added a `dev` key the same way.
- **Where:** `pkg/fs/json_attributes.go`; the valid names are listed only in `cmd/gdu/app/output_attrs.go:22`; the string literals are repeated in `pkg/analyze/encode.go` and `sqlite.go`.
- **Problem:**
  - A typo in an `Includes("…")` key compiles, and passes every default (nil) export test.
  - `"name"` is accepted but does nothing.
  - `read_error` cannot be controlled.
  - The SQLite encoder has no `shsize` branch.
  - Each item costs up to 7 string-hash map lookups when the set is not nil.
- **Suggestion:** Export constants, or a `JSONAttribute` bit-flag type with `All`, plus `ParseJSONAttributes` in `pkg/fs`. A `uint16` mask is also cheaper per item.

### 🟡 18. [Low] `pkg/path` is dead code, and `ShortenPath` breaks its own bound (Confirmed)
- **Status:** 🟡 #752 moved it to `internal/path`, so it is no longer public API. Remains: still dead code (no importer) and the bound bugs are unchanged.
- **Where:** `pkg/path/path.go`. Its last caller was removed in 99a7f2a (#606); `grep` finds no importer.
- **Problem:**
  - The 4-byte `".../"` is never counted, so results routinely exceed `maxLen`: `("/home/dundee/foo",10)` gives 13 bytes.
  - Results can be longer than the input: `("/a",1)` gives `".../a"`.
  - Length is measured in bytes, not display cells.
  - It only splits on `/`, so Windows paths come back unchanged.
  - The doc comment ("removes the last but one path components") does not describe what it does.
  - The package name shadows the stdlib `path`.
- **Suggestion:** Delete the package. It is technically part of the v5 public API, so note the removal in the changelog, or move it under `internal/` at v6. If it stays, fix the bound and measure with `runewidth`.

### 🟡 19. [Nit] Doc and comment drift (Confirmed)
- **Status:** 🟡 #750 removed `SqliteItem.RLock`, and #749 documented `GetItemStats`/`UpdateStats`. The `ByMtime`/`Files` doc drift, undocumented flags and other methods, the annex typo and the per-call `Dlopen` remain.
- `ByMtime` doc says "sorts files by name" (`pkg/fs/file.go:169`); its tiebreak comment says "if item count is the same" (`:178`).
- The `Files` doc says "slice of pointers to File" (`:63`), but it is a slice of `Item` interfaces.
- The 22 interface methods have no doc comments, and the flag runes (`' '`, `'!'`, `'.'`, `'@'`, `'H'`, `'e'`, `'T'`, `'Z'`) and `GetType` strings are defined nowhere in `pkg/fs`.
- `"key is is missing backend"` (`pkg/annex/annex.go:18`).
- `SqliteItem.RLock` is documented as a no-op (`pkg/analyze/sqlite.go:837`).
- `PreventDatalessMaterialization` calls `Dlopen` on every call (harmless, since it is called once).

## Design suggestions

1. 🟡 **Split `fs.Item` (architecture-todo P3, still valid; correct the count to 22).** A concrete cut based on how the current consumers use it:
   - `Node`: name, path, type, flag, size, usage, mtime, item count, parent.
   - `Directory`: `Children(by, order) iter.Seq[Item]` (snapshot, lock-free yield), `ChildCount()`, `AddFile`, `RemoveFile(Item) bool`, `ReplaceFile(old, new)`.
   - `StatsUpdater`: one `UpdateStats(tracker, opts)` instead of three methods with inconsistent bool plumbing.
   - `JSONEncoder`.

   Drop `RLock`, `GetFilesLocked`, `RemoveFileByName` and `GetItemStats` from the public surface. `SimpleDir` and `ParentDir` then implement only `Node`, and every panic stub disappears. Effort L. Do it after P0, as the TODO says. Findings 1, 2, 11 and 16 fall out of it. (#749, #750: `RLock` and `GetFilesLocked` dropped, one `UpdateStats`; no split yet)
2. ⬜ **Make `Files` copy-on-write with an explicit "found" result, plus a batch removal API** (Findings 3, 6, 7). Effort S.
3. ⬜ **Move sort dispatch into `pkg/fs`** (`fs.Sort`, `SortNone`, direction-aware comparators, a display-name key hook for the virtual root) (Findings 12-15). Effort S-M.
5. ⬜ **Typed vocabularies in `pkg/fs`**: `Flag` constants, `ItemType` constants (so the web UI's archive guard stops matching strings), and `JSONAttribute` bit flags (Finding 17). Effort S.
6. 🟡 **Library posture.** `pkg/fs` cannot realistically be implemented from outside the module: the dispatch is unexported, the flags are undocumented, `GetItemStats` has hidden side effects, and the locking contract is implicit. It also shadows `io/fs`, so callers alias it (`gfs`). Either document it as a supported extension point (package doc, interface method docs, an example implementation), or declare `pkg/*` unstable and move it under `internal/` at the next major version. `pkg/annex` is usable as a library once it stops logging (Finding 9). `pkg/path` should go. Effort S (docs) or L (v6 move). (#752: `pkg/fs` declared public in ADR 0006, `annex`/`path` moved to `internal/`; `pkg/fs` still not documented as an extension point)
7. ⬜ **Set dataless policy at process start** behind a tiny `fs.ProcessIOPolicy` helper with a `Disable/Restore` pair for child spawns (Finding 8). Effort S.

## Test gaps

- ⬜ `pkg/fs` has 17.9% in-package coverage; the comparators are tested only indirectly from `pkg/analyze/sort_test.go`. Missing:
  - `Files.Remove`/`RemoveByName`: not found, aliasing (an old header must not change), duplicate names.
  - A `ParseSortBy`/`ParseSortOrder` table, including case and unknown values.
  - Descending tie order.
  - A benchmark for bulk removal.
- 🟡 A parity test, run against every `fs.Item` implementation, that `GetFiles` and `GetFilesLocked` yield the same names and stats. It would have caught Finding 1. Also an `EncodeJSON` round trip from badger storage (`ReadFromStorage` → export → import). (#742: stored tree checked against the in-memory one; no badger export round trip)
- 🟡 Virtual root with two roots that share a base name: rescan one and assert both survive. Also name-sort order there. (#740: rescan case; name-sort order not tested)
- ⬜ `followSymlink` + annex, end to end: present content (no double count), missing key with a size, missing key without a size (`URL--…`), and an assertion that nothing reaches `os.Stderr`. Also `-A` without `-L`.
- ⬜ Dataless: assert that the policy is applied on the `ShowDisks` → device-select path, and that it is restored for spawned children (if `AllowDatalessMaterialization` is added).
