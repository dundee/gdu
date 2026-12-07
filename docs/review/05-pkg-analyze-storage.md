# `pkg/analyze` (persistent storage: badger + SQLite) review

> **Remaining on main (2026-12-02):** 🟡 6 partly fixed · ⬜ 3 open. Fixed findings are removed; the others keep their numbers, which other files refer to. A 🟡 status line says what remains.

## Findings

### 🟡 9. [High] Badger uses far more memory than the in-memory analyzer, and loads every child record for a listing (Confirmed, measured)
- **Status:** 🟡 Partly fixed: memory options reduced (#742, ~415→~130 MB), compact protobuf records (#743). #773 opens the database once per run and closes it from the app, and drops the reopen every 10k ops: listing a directory of a 1.14M-item database 11.3 ms → 64 µs, web UI classification 147 s → 1 s. Remaining: one `db.Update` per directory during the scan (`internal/badgerstore/badgerstore.go` `Put`), and a listing still loads every child's full record (no child stats in the parent record); badger's compaction dominates the scan's peak RSS.
- **Where:** `storage.go:101-116` (`badger.DefaultOptions` with only `Logger` changed), `storage.go:175-190` (close and reopen every 10,000 operations), `stored.go:232`, `:281`, `:332`, `:394`, `:429` (every `StoredDir` method calls `DefaultStorage.Open()`, and the analyzer closes the DB at the end of `AnalyzeDir`, `stored.go:40-41`).
- **Problem:** Measured peak RSS on 10,100 dirs / 100k files (110,101 items):

  | Backend | Peak RSS |
  | --- | --- |
  | in-memory | 70 MB |
  | SQLite | 94 MB |
  | badger | 428 MB |

  Badger's defaults are meant for servers: 64 MB memtables ×5, a 256 MB block cache, and compactors. In-memory costs about 500 B/item, so badger only breaks even somewhere near a million items. Because the DB is closed between operations, every navigation step pays `badger.Open` + `Close`: 14 ms each on this small DB, and an uncached `GetFiles` of 100 children took 28 ms. `checkCount` also forces a full close and reopen (memtable flush, new L0 tables) every 10k reads *or* writes, including while the user browses. There is a further problem in `materializeFiles`: listing a directory decodes every child's full record, including all of that child's entries, just to display one row of stats. A wide directory therefore pulls all its grandchildren into memory at once. For example, a dir with 100k subdirs × 100 files materialises 10M `File` values, each with its own decoded `ParentDir` and path string.
- **Why it matters:** `--db` exists to keep memory low on huge trees. With badger it does the opposite for anything below roughly a million items, and the TUI gets slower as the DB grows.
- **Suggestion:**
  - Use a `badger.WriteBatch` during the scan instead of one `db.Update` transaction per directory (`storage.go:124`).
  - Store child stats in the parent record (see the design suggestions) so `GetFiles` does not need to load each child.

### 🟡 12. [Medium] SQLite parity gaps with the in-memory analyzers (Confirmed)
- **Status:** 🟡 Dir mtime #747 (`runningTotals`, `UpdateItem` stores mtime); `'H'` on every link, unreadable file → `'!'`, single lstat and followed mtime #746 (`resolveFile`). `read_error` on `'!'` directories in the SQLite export #777. Still open: no symlink column (`GetType` returns "Other"), no shared usage / `shsize`, mtimes truncated to seconds.
- **Where / Problem:**
  - **Directory mtime is the dir's own stat mtime** (`sqlite.go:1084-1088`, stored at `:1100` and `:1237`). The in-memory analyzers use the newest mtime in the subtree (`file.go:244-246`). Reproduced: with a dir dated two days ago holding a file dated one hour ago, parallel reports the newer time and SQLite the older one. This affects sorting by mtime, `--since`-style reading, and the export `mtime`.
  - **Symlink targets are not stored.** There is no column, and `SqliteItem` does not implement `fs.SymlinkItem`, which I checked at runtime. `GetType()` returns `"Other"` instead of `"Symlink"` (`sqlite.go:557-565` vs `file.go:84-94`). `--show-symlink-target` and the export's symlink data are lost.
  - **Hard-link flag `'H'` only on later links.** SQLite flags only the second and later links (`sqlite.go:1028-1031`), while in-memory flags every link with `mli>0` (`file.go:114-117`). Because export emits `ino`/`hlnkc` only for `'H'` (`sqlite.go:730`), the first link loses its inode in `--output-attrs ino` exports and re-import double-counts it.
  - **`--exclusive-size` shared bytes are discarded** (`sqlite.go:1033`). There is no `SharedUsage` and no `shsize` in JSON.
  - **Unreadable files don't mark the parent.** `f.Info()` errors skip the file without flagging the directory `'!'` (`sqlite.go:1132-1135`, `:988-992`). parallel sets `'!'` (`parallel.go:115-119`). `stored.go:122-126` and `:129-133` have the same gap.
  - **Two lstat calls per file.** `processDir` calls `f.Info()` and `processFile` calls it again (`sqlite.go:1132`, `:988`), and `os.DirEntry.Info` re-lstats on every call. `processDir` also inserts the *unfollowed* `info.ModTime()` even when `--follow-symlinks` replaced `info` in `processFile`.
  - **Mtimes truncated to seconds** (`mtime.Unix()`), so mtime sort ties differ from in-memory.
- **Why it matters:** CONTEXT.md and `resolveDirStats`' doc require that the numbers gdu prints must not depend on which analyzer produced them.
- **Suggestion:**
  - Fold child mtimes into `dirMtime` as you already do for flags.
  - Add `symlink TEXT` and `shared_usage INTEGER` columns (with a schema version, #15).
  - Flag the first link `'H'` too: on the first sighting, `UPDATE … SET flag='H' WHERE mli=?`, or decide at read time from `mli != 0`.
  - Pass `info` out of `processFile` instead of re-statting.
  - Replace the bespoke encoder with an adapter onto `Dir/File.EncodeJSON`.
  - Extend `analyzer_parity_test.go` to cover all of these.

### 🟡 14. [Medium] Badger: a stopped scan still reads and stores every queued directory, and keeps them as empty dirs (Confirmed by code)
- **Status:** 🟡 Partly fixed in #747: the shared `walkTree` skips subdirectories not yet opened once cancelled (`shouldSkipDir`) and behaves the same for every analyzer. Siblings already opened before the cancel are still read (`os.ReadDir`), stored and kept as empty dirs.
- **Where:** `stored.go:110-115` (no `IsCancelled` check after taking the slot), `stored.go:86-89`.
- **Problem:** parallel's `processQueuedDir` drops queued children after cancellation (`parallel.go:50-55`). The stored analyzer runs `processDir` for every spawned child: `os.ReadDir`, a stat and a badger write each. The loop breaks immediately and the empty dir is persisted. After Cancel on a huge tree, gdu still performs one `ReadDir` and one transaction per already-queued directory, and the result shows those directories as 512 B empty dirs instead of omitting them.
- **Why it matters:** "Stop scan" (CONTEXT.md, *Stopped scan*) is slow, and the partial tree differs from the in-memory analyzers.
- **Suggestion:** Check `a.IsCancelled()` after acquiring `concurrencyLimit` and skip. Also remove the placeholder from the parent (or never add it until the child completes, as parallel does).

### 🟡 15. [Medium] Neither DB is versioned or marked complete, and the SQLite pragmas allow corruption on crash
- **Status:** 🟡 Badger: records are versioned (`storedFormat = 2`) and compact protobuf without `Parent` #742/#743, old DBs refused. #759: both databases record a format (SQLite `sqliteFormat = 1`), the root and a state (unfinished → complete or stopped, only once the totals are stored and no write failed); `-r` refuses unfinished analyses and other formats. Still open: scan options are not recorded; `synchronous=OFF` + `journal_mode=MEMORY` unchanged; no scan-to-temp-and-rename.
- **Where:** `sqlite.go:59-95`, `sqlite.go:920`, `storage.go:16-21`, `storage.go:124-133`.
- **Problem:**
  - **No version or scan metadata.** The SQLite `metadata` table holds only `top_dir_path`. There is no schema or gdu version, no scan options (`--exclusive-size`, filters, `--no-hidden`, `--follow-symlinks`), and no "scan completed" flag. `-r` will happily load:
    - a **stopped scan**: `EndBulkInsert` commits partial data (`sqlite.go:937-940`) and `HasData` just checks `MAX(rowid)`;
    - a DB made with different flags;
    - a DB from an older gdu whose accounting semantics differ. Directory usage changed in #694, and empty-dir sizes changed in #574.
  - **Crash corruption.** `synchronous=OFF` + `journal_mode=MEMORY` means a crash or kill during the bulk transaction can corrupt the file. Pages spill from the 64 MB cache to the DB. Non-`-r` runs delete the file first, so mainly `-r` after an aborted run is affected.
  - **Badger values carry no version either.** Gob matches by field name, so a renamed field silently decodes as zero. A new encoder per value (`storage.go:126`) also re-sends the full type descriptor with every key: about 300 B of a 1.2 KB record for a 10-file dir. Each file additionally carries its parent's full path through `ParentDir` (`stored.go:82`).
- **Suggestion:**
  - Write `PRAGMA user_version` and metadata keys `gdu_version`, `scan_options` and `complete=1` (set only after a non-cancelled `EndBulkInsert`). On load, refuse or warn on any mismatch.
  - Scan into `dbPath+".tmp"` and `os.Rename` after commit, so a crash leaves the old DB intact.
  - For badger, store a versioned compact record (a protobuf or hand-rolled varint struct without `Parent`) under a `meta:version` key.

### ⬜ 17. [Low] SQLite: pragmas are per-connection but `database/sql` pools connections, and there is no `busy_timeout`
- **Status:** ⬜ Pragmas still run once via `db.Exec` in `pkg/analyze/sqlite.go` `createTables`; no `SetMaxOpenConns(1)`, no `busy_timeout`.
- **Where:** `sqlite.go:38`, `sqlite.go:59-67`.
- **Problem:** `synchronous`, `cache_size` and `temp_store` (and `journal_mode=MEMORY`) apply only to the pooled connection that ran the `Exec`. `GetChildren`/`GetItemByID` run concurrently under `s.m.RLock` and can open further connections without the pragmas. No `busy_timeout` is set, so a reader holding a SHARED lock while a writer commits on another connection gets `SQLITE_BUSY` immediately. This is not reachable today only because of the `s.m` discipline.
- **Suggestion:** Call `db.SetMaxOpenConns(1)`, which also makes `s.m` largely redundant, or pass pragmas in the DSN (`file:x.sqlite?_pragma=busy_timeout(5000)&_pragma=synchronous(OFF)…`).

### ⬜ 18. [Low] SQLite schema and query efficiency
- **Status:** ⬜ `idx_items_parent_id` still created (`sqlite.go:66`), `GetPath` still queries `metadata` for the root (`sqlite.go:476`), `GetChildren` sorts in Go, per-file lock + `LastInsertId`.
- **Where:** `sqlite.go:83-84`, `:521-532`, `:396-441`, `:1144-1182`.
- **Problem:**
  - `idx_items_parent_id` is redundant: `idx_items_parent_name (parent_id, name)` covers every `parent_id = ?` lookup. Keeping both doubles index maintenance during bulk insert and grows the file. Neither index is needed during the scan, only `mli` is.
  - `SqliteItem.GetPath` issues a `SELECT … FROM metadata` on *every* call for the root (`:527`), and recursion ends at the root for every path. So each `GetPath` costs at least one query, and an `IsAncestor`-style walk costs one per level until parents are cached.
  - `GetChildren` loads all rows and sorts in Go. That is fine for a listing, but it ignores the `iter.Seq` design goal from #484.
  - Every file insert takes `dbWriteMu` separately and calls `LastInsertId`, which is unused for files.
- **Suggestion:**
  - Drop `idx_items_parent_id`.
  - Create `idx_items_parent_name` after `EndBulkInsert`.
  - Cache `top_dir_path` in `SqliteStorage` at open.
  - Batch a directory's file rows under one lock, using a multi-row `INSERT`.
  - Use `ORDER BY` in SQL for name and size sorts.

### 🟡 19. [Low] SQLite: unsynchronised fields and unchecked type assertions in `SqliteItem`
- **Status:** 🟡 #750 guards the tree with the session's lock, so concurrent delete/rescan vs drawing no longer race in practice. Still in code: `SetParent` writes without `i.m`, `GetItemStats` reads unlocked, and unchecked assertions in `GetParentLocked` and `RemoveFile` (`sqlite.go:573`, `:742`).
- **Where:** `sqlite.go:616-618` (`SetParent` writes `i.parent` without `i.m`, which `GetParent` reads under the lock), `:752-754` (`GetItemStats` reads `size`/`usage`/`itemCount` without the lock while `RemoveFile` writes them under it), `:777` and `:696` (`child.parent = i` on items that may already be shared), `:624` (`i.parent.(*SqliteItem)`), `:798` (`item.(*SqliteItem)`).
- **Problem:** These are data races under `-race` once the TUI rescans or deletes concurrently with drawing. The assertions panic if a non-SQLite item is ever passed in. For example, `CreateVirtualRootDir` sets a `*Dir` parent (`virtualroot.go:38`); it is unreachable today only because `--db` rejects multiple paths.
- **Suggestion:** Lock in `SetParent` and `GetItemStats`. Use checked assertions and fall back to `GetParent()` / no-op.

### ⬜ 20. [Low] SQLite: "empty file" removes the row and the file vanishes from the listing
- **Status:** ⬜ `SqliteItem.AddFile` is still a no-op (`sqlite.go:710`), and the `Deleter`'s `replaceWithEmptyFile` (`internal/remove/deleter.go:422`) still does `RemoveFile` + `AddFile`.
- **Where:** `pkg/remove/remove.go:22-37`, `sqlite.go:761-763`.
- **Problem:** `EmptyFileFromDir` calls `RemoveFile` (which deletes the row) and then `AddFile` with a zero-size `File`, but `SqliteItem.AddFile` is a no-op. The 0-byte file still exists on disk but is no longer shown or stored.
- **Suggestion:** Implement `AddFile` as an insert under `i.id`, or give the storage layer a dedicated `TruncateItem(id)` that updates the row and its ancestors.

### 🟡 22. [Nit] Small cleanups
- **Status:** 🟡 `ignoreDir`/`dirCount`, the `LoadDir` comment and `fmt.Println` gone with the rewrite in #742; the load shortcut gone in #740; the "no-op unlock" `RLock` comment removed in #750. Still open: `mli` passed as `uint64` to `InsertItem` (modernc has no `NamedValueChecker`).
- `stored.go:36` and `:43` assign `a.ignoreDir` twice. `dirCount` in `stored.go:63` and `:96` is written but never read.
- `storage.go:136`: the `LoadDir` comment says "saves item info".
- `sqlite.go:900-909`: the load shortcut never starts `UpdateProgress`, so `a.progressTicker` from `Init` keeps ticking until the next `ResetProgress`.
- `sqlite.go:837`: the comment says "RLock returns a no-op unlock function", but the method really locks.
- `stored_test.go:36`: `fmt.Println` in a test.
- `sqlite.go:266` and `:272`: `mli` is passed as `uint64`. `database/sql` rejects `uint64` values with the high bit set, so an inode number at or above 2⁶³ (possible on some network or FUSE filesystems) fails the insert. Store it as `int64(mli)`.

## Design suggestions

⬜ 2. **Store child stats in the parent record (S once #1 is done).** `updateStats` already computes every child's totals. Writing them into the parent's `entries` before `StoreDir` means a listing needs one key read instead of N+1 full decodes, and `GetFilesLocked`, `EncodeJSON` and snapshots become correct without overrides. This is where the low-memory goal is actually won.

🟡 3. **One storage seam, two adapters (M).** This goes with architecture-todo P0, which is still valid. Badger and SQLite both need the same operations: put a directory with its entries, read a directory's entries, apply a subtree delete with ancestor deltas, and set or get metadata. Both front-ends then share one `fs.Item` implementation, one JSON encoder (closing P5's SQLite copy) and one hard-link tracker (P4). The existing `processFile`/`fileStat` prototype in `sqlite.go:948-1042` is the right starting point, and the stored analyzer could use it directly. That would also bring tar support and the `'!'` flagging into the stored path. (#746, #747, #753: shared resolver, walker and hard-link tracker; badger behind `RecordStore`; SQLite still has its own `fs.Item` and JSON encoder)

## Test gaps

- 🟡 **No test drives the TUI with a real storage analyzer.** `TestDeleteMarkedInBackgroundWithStorage` and `…AndParallel` (`tui/tui_test.go:723-780`) call `SetAnalyzer(CreateStoredAnalyzer(...))` *after* `getAnalyzedPathMockedApp` has already scanned with the default analyzer, so badger is never exercised. Add TUI tests that scan with badger and SQLite and then:
  - try to delete, mark and ignore the ".." row (#1);
  - delete a subdirectory and check that it is gone and the totals are consistent (#8);
  - empty a file, then delete a sibling (#2);
  - background-delete a file (#3);
  - rescan a subdirectory and navigate up (#6, #11). (#739, #742: `Deleter`-level badger tests and session rescan tests; TUI tests still scan with the default analyzer)
- ⬜ **The full JSON export isn't covered for storage backends.** `report/export_storage_test.go` covers only `--summarize` and `--depth 1`. Add depth 0 / full export for both backends (#5).
- 🟡 **The parity harness needs more cases.** Extend `analyzer_parity_test.go` beyond empty dirs:
  - directory mtime aggregation;
  - hard links (the flag on every link, and counted once);
  - symlink `GetType`/target;
  - zip and tar archives;
  - an unreadable file → parent `'!'`;
  - `--exclusive-size` shared bytes;
  - `GetFilesLocked` vs `GetFiles` agreement;
  - byte-for-byte `EncodeJSON` agreement.

  Run every case against all five analyzers. (#742, #746, #747: dir mtime, hard links, unreadable entry, archives, followed symlinks; still missing symlink type/target, `--exclusive-size`, byte-for-byte `EncodeJSON`)
- 🟡 **SQLite query plans.** Assert with `EXPLAIN QUERY PLAN` that the hard-link and child lookups use an index (#7). A benchmark with N hard links that fails on super-linear growth would also catch regressions. (#746: the hard-link query is gone; child lookups still unasserted)
- 🟡 **Stopped scans.** Cancel a badger scan and assert that the stored tree matches parallel's partial-tree semantics (#14). Also cancel a SQLite scan and assert the DB is marked incomplete (#15). (#759: both backends mark a stopped scan `stopped` and an unfinished one `unfinished`, tested in `database_test.go`; the partial-tree comparison is still missing)
- ⬜ **Test hygiene.** Tests use fixed shared paths: `"/tmp/badger"` (`stored_test.go:49,88`, `symlink_test.go:140`, `tui/tui_test.go:728,757`), `"/tmp/test"` (nine uses in `stored_coverage_test.go`), and `/tmp/badger-test*` in app and report tests. They write a badger DB into a generically named, possibly user-owned directory, never clean up, and would collide on badger's directory lock if two packages actually opened the same path concurrently. Use `t.TempDir()`. Several `stored_coverage_test.go` tests (`TestStoredDirRemoveFile`, `TestStoredDirUpdateStats`, `…WithMtimeUpdate`, `…WithFlagUpdate`) assert nothing.
