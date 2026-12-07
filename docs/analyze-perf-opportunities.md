# Performance opportunities in the analyze phase

Status: analysis, December 2026, at `e7c635d`. Updated after the PRs that followed it; see
[Progress](#progress).

## Progress

| # | Opportunity | State | PR | Measured result |
|---|---|---|---|---|
| 1, 7, 8, 9 | SQLite writer goroutine, multi-row inserts, redundant index, per-connection pragmas, one row per directory | Done | #826 | SQLite scan ≈ 1.7 s → ≈ 0.9 s; CPU use ≈ 290 % → ≈ 800 % |
| 2 | Badger: totals during the walk | Done, with note 2 option (b) | #827 | `UpdateStats` 0.31–0.36 s → < 1 ms; badger scan 0.82–1.2 s → 0.60–0.79 s |
| 3 | Badger: batch writes | Dropped | (#827) | Skipping every write saved only ≈ 40 ms, within noise |
| 13 | Shrink the tree nodes | Done (breaking, before v6) | #828 | `File` 112 → 80 B, `Dir` 88 → 80 B; tree heap 43.0 → 34.4 MiB; `UpdateStats` 29 → 20 µs |
| 5 | Unix directory reader | Done | #829 (open) | Linux: sequential scan −17 %, parallel −30 %, half the bytes allocated. macOS: same time, 238 → 155 MB allocated |
| 4 | macOS `getattrlistbulk` | Done (well above the 1.3× bar) | #829 (open) | Sequential 2.69 → 1.58 s (1.7×), parallel 886 → 460 ms (1.9×), badger and SQLite scans about 1.8–1.9× faster |
| 6 | `--no-cross` in the walker | Open | | |
| 10 | I/O concurrency knob | Open | | |
| 11 | Progress allocations and contention | Open | | |
| 12 | Small allocations in `walkDir` | Open | | |

With #826–#829 the scan's time is still mostly syscalls, but there are fewer of them: on macOS a
directory is now listed and described with a few `getattrlistbulk` calls, and on Linux each file
costs one `fstatat` relative to its open directory. The numbers in the tables below are those of
the original analysis, at `e7c635d`.

This report looks at the time from the start of `AnalyzeDir` to the finished totals
(`UpdateStats`), for the in-memory analyzers (parallel, sequential, top-dir) and the
database analyzers (`--db x.badger`, `--db x.sqlite`). Recent PRs (#816–#820) removed the
easy allocations in `resolveFile`, `dirStats`, archive checks and
`aggregateDirEntries`. What's left falls into three groups: syscalls per entry, the
database write paths, and a few small items.

## How it was measured

- Machine: Apple M5 Pro (15 cores), macOS (Darwin 27.2), APFS on SSD, Go 1.27.4,
  warm page cache.
- Tree: a working directory with 232,795 files and 32,976 directories.
- Harness: throwaway `testing.B` benchmarks that call the public API
  (`analyze.CreateAnalyzer`, `badger.CreateAnalyzer`, `sqlite.CreateAnalyzer`), with
  `-cpuprofile`/`-memprofile`. They are not committed.

| Measurement | Result |
|---|---|
| Parallel scan + `UpdateStats` | ≈ 0.55–0.75 s, 247 MB allocated, 2.26 M allocs per scan |
| Sequential scan | ≈ 2.0 s |
| `UpdateStats` alone (in-memory tree) | **4.2 ms** (< 1 % of the scan) |
| `GetCurrentDir` snapshot (preview) | 13 ms, 37 MB (on demand only) |
| Badger: scan / then `UpdateStats` | ≈ 0.75–0.87 s / **≈ 0.31 s** |
| SQLite: scan (totals stored during it) | ≈ **1.7 s**, at ~290 % CPU instead of ~1000 % |
| CPU profile, in-memory scan | **96 % in syscalls**: `Lstat` per file 34 %, `os.ReadDir` 62 % (open 17 %, getdirentries 19 %, close 17 %), `dirStats` 1.5 % |
| Alloc profile, in-memory scan | `readdir` 30 %, `Lstat`/`FileInfo` 38 % (incl. 11 % path→C-string), `walkDir` 12 %, `File` nodes 10 % |
| Micro-experiment: `fstatat(dirfd, name)` vs `DirEntry.Info()` (full-path `lstat`) | Same wall time on macOS, **−52 % bytes, −31 % allocs** |
| `-cpu 2…60` on the parallel scan | Flat (0.53–0.77 s, noisy). On a warm Mac the kernel is the bottleneck. |

The CPU work in user space is already small. In-memory scans gain the most by **making
fewer or cheaper syscalls**. Database scans gain the most by **no longer serializing
writes (SQLite)** and by **not reading and rewriting every record after the scan
(badger)**.

Note: `docs/benchmarks/bench-warm.md` reports `--db` runs about 19× (SQLite) and 42× (badger)
slower than the in-memory scan. On this tree they are only about 2.3× and 1.5× slower. Those
numbers were taken on a different and larger tree, and they may also predate the batched
SQLite transaction and the badger tuning. Re-run them before using them for priorities.

## Summary table

Benefit estimates are for the affected mode, not for every run. **Measured** means the
number comes from the profiles above. **Est.** is an estimate derived from them.

| # | Opportunity | Where | Applies to | Benefit | Risk | Maintainability impact | Effort | Recommendation |
|---|---|---|---|---|---|---|---|---|
| 1 | Run SQLite writes through one writer goroutine with multi-row `INSERT`s, instead of a global mutex around every single-row `Exec` | `sqlite.go` (`insertItemLocked`, `updateDirLocked`, `sqliteSink`) | `--db *.sqlite` | **High.** Measured: SQLite scan is 2.3× the in-memory scan, and the walker goroutines idle on `dbWriteMu` (290 % CPU). Est.: 1.5–2× faster SQLite scans. | Medium: error/`failed` propagation, cancellation, and `discardDir` must be ordered after the queued inserts of that subtree | Neutral to slightly better: one owner of the `*sql.Tx` replaces a mutex protocol | M | **Done** in #826 |
| 2 | Badger: compute directory totals during the walk (`runningTotals`, as SQLite does) and store each record once at `closeDir`, so `UpdateStats` doesn't load and rewrite every directory | `stored.go` (`storedSink`, `StoredDir.updateStats`) | `--db *.badger` | **High.** Measured: `UpdateStats` is ≈ 0.31 s of ≈ 1.1 s (≈ 28 %). It does one `Get`, one decode and one `Put` per directory. | **Medium–High**: the hard-link index (`fs.HardLinks`) returned by `UpdateStats` and the "first link counted" order are used by deletion. The tree path builds them in tree order; scan-time claiming (`linkTracker`) picks a different link. The `stored` callback / `endAnalysis` ordering must also be kept. | Slightly worse: two total-computing paths for stored dirs (scan time and after deletion) | M–L | **Done** in #827, with option (b) of note 2 |
| 3 | Badger: batch writes (`badger.WriteBatch`, or an optional `BatchPut`/`Flush` on `RecordStore`) instead of one `db.Update` transaction per directory | `internal/badgerstore`, `storage.go` | `--db *.badger` | Low–Medium. On this tree, badger's write path is < 1 % of CPU and the scan ≈ in-memory, so it may matter only on large trees (see the 42× number above). | Low–Medium: `RecordStore` is a public interface, so add an optional interface; reads during the scan (`discardDir` → `loadRecord`) must see unflushed writes | Neutral | S–M | **Dropped**: measured in #827, no gain |
| 4 | Darwin: read directories with `getattrlistbulk(2)`, which returns name, type, size, alloc size, mtime, nlink, inode and dev for many entries per call, so there is no `lstat` per file | new `dir_darwin.go` reader used by `walkDir`/`resolveFile` | All macOS scans | **High (est.).** Per-file `Lstat` is 34 % of CPU, and `ReadDir`'s open/dup/close overhead is another big share. A 1.3–2× faster macOS scan is plausible. Not prototyped. | **High**: `x/sys/unix` has no wrapper. It needs a libc trampoline (`go:linkname`) or cgo, plus hand-parsed variable-length attribute buffers. Followed symlinks, filters needing `os.FileInfo`, dataless files (`pkg/fs/dataless_darwin.go`) and `--exclusive-size` must still work. A fallback to the current path is needed. | Worse: second, platform-specific directory reader to test and keep in parity (parity tests exist: `entry_parity*_test.go`) | L | **Done** in #829: 1.7–1.9× faster on macOS |
| 5 | Unix: own directory reader that opens the directory once, reads with a larger `getdents` buffer, `fstat`s the open fd for `dirStats`, and `fstatat(dirfd, name)`s files into a stack `Stat_t` instead of `DirEntry.Info()` (full-path `lstat` + heap `FileInfo`) | `walk.go`, `entry.go`, `dir_unix.go` | All Linux/BSD/macOS scans | Medium. Measured on macOS: no wall-time change, **−52 % allocated bytes, −31 % allocs** (less GC work, lower peak RSS during the scan). Est. on Linux: noticeable on deep trees (no path walk per file) and on huge directories (fewer `getdents` calls). | Medium: `os.ReadDir` returns entries **sorted by name**, and `treeSink.closeDir` and hard-link order rely on that, so the sort has to be kept. Also EINTR, `fileEntry.info` being an `os.FileInfo` (needs a small struct or an adapter), and Windows/plan9 staying on the old path. | Somewhat worse: replaces a stdlib call with syscall code. It can be contained in one file with the existing parity tests. | M | **Done** in #829 |
| 6 | Handle `--no-cross` / `-x` in the walker by comparing the child's `Dev` (from the stat `dirStats` already does) with the parent's, instead of the `IgnoreDir` closure doing its own `stat` per directory | `internal/common/filesystem.go`, `walk.go`, `Options` | Scans with `-x` | Medium (est.): removes 1 `stat` per directory, ≈ 8 % of syscalls on this tree (12 % of entries are directories, ~5 syscalls each, plus 1 per file). The 1024-slot path cache also stops allocating an entry per directory. | Low–Medium: the check moves from "before open" to "after stat"; adds a field to the public `Options` (e.g. `OneFileSystem bool`); Windows/plan9 `dirStats` returns dev 0 and must keep the current behaviour | Better: the device logic lives where the device is already known | S–M | Do |
| 7 | Drop the redundant SQLite index `idx_items_parent_id`. `idx_items_parent_name(parent_id, name)` already serves `parent_id` lookups. Or build the indexes after the bulk insert. | `sqlite.go` `createTables` | `--db *.sqlite` | Low–Medium (est.): each insert updates 2 B-trees instead of 3; smaller database file | Low: `DROP INDEX IF EXISTS` for existing databases. Building indexes after the load needs care if a database is browsed while it is being rebuilt. | Better (less schema) | S | **Done** in #826 (drop) |
| 8 | Apply SQLite pragmas per connection (DSN `_pragma=` for modernc, or `db.SetMaxOpenConns(1)`). Today they are one `db.Exec` on whichever pooled connection it gets, and `cache_size`, `temp_store`, `journal_mode`, `synchronous` are per connection. | `sqlite.go`, `pkg/analyze/sqlite/sqlite.go` | `--db *.sqlite` | Low (perf); mainly makes sure the tuning really applies if the pool ever opens a second connection | Low | Better | S | **Done** in #826 (own connection for the bulk insert) |
| 9 | SQLite: assign row IDs in the application (atomic counter) and insert each directory row once, complete, at `closeDir`, instead of `INSERT` at open plus `UPDATE` at close | `sqlite.go` | `--db *.sqlite` | Low–Medium (est.): saves 1 statement per directory (~12 % of rows here) | Low–Medium: children reference a parent row not yet inserted. That's fine because `foreign_keys` is off, but a database stopped mid-scan has orphans. Today's `endAnalysis` already marks such a database incomplete. | Neutral | S–M | **Done** in #826 |
| 10 | Let the walker's I/O concurrency (`slots = 2×GOMAXPROCS`) be set apart from GOMAXPROCS, through a flag/config value or an adaptive limit | `walk.go` `walkTree` | All parallel scans, mostly HDD / network FS | Medium where it applies. `bench-cold-big-param-scan.md` shows a cold HDD at 17.9 s with GOMAXPROCS=5 vs 45.5 s with 10. Today users can tune only through `--max-cores`, which also limits CPU. On a warm SSD it changes nothing (measured flat). | Low for a knob, High for an adaptive default (hard to get right across devices) | Neutral (knob) / worse (adaptive) | S (knob) | Add a knob; keep the default |
| 11 | Progress: `progressCurrentItemName.Store(path)` boxes a string per directory (1 alloc), and all goroutines write 3 shared atomics per directory (cache-line contention) | `walk.go` | All scans | Low: ~33 k allocs / 2.26 M, and contention is small next to syscall time | Low: keep the 100 ms UI cadence semantics | Neutral | S | Optional cleanup |
| 12 | Small allocations in `walkDir`: `subdirs` grows by `append`, a separate `children` slice, `filepath.Join` (with `Clean`) per subdirectory | `walk.go` | All scans | Low: `walkDir` is 12 % of allocated bytes, but most of that is needed | Low | Neutral | S | Optional, with #5 |
| 13 | Shrink the tree nodes: `File` is 112 B (24 B `time.Time`, 16 B `Symlink` and 8 B `SharedUsage`, both rarely set). An int64 mtime and moving the rare fields elsewhere gives ~72–80 B. | `file.go`, `pkg/fs` | Memory of every in-memory scan | Medium for memory: est. −25–30 % for file nodes, less GC scan work. Small for time. | **High**: `File`/`Dir` fields are exported public API of `pkg/analyze/v6`; encode/decode, TUI, report and stored analyzers all read them | Worse in the short term (migration) | L | **Done** in #828 (before v6) |

## Not worth doing (checked)

| Candidate | Why not |
|---|---|
| Parallelizing or incrementalizing in-memory `UpdateStats` | 4.2 ms on a 266 k-item tree, < 1 % of the scan, and it fixes the hard-link order |
| Making `GetCurrentDir` snapshots cheaper | 13 ms per call, only when the user opens the preview (`tab`) |
| `ctx.Err()` per entry in `walkDir` | It is an atomic load in current Go (`cancelCtx.err.Load()`) |
| Avoiding `os.ReadDir`'s per-directory sort | Not visible in the CPU profile, and the order is needed (see #5) |
| `fs.HardLinks` mutex during `UpdateStats` | `UpdateStats` is single-threaded and tiny (see above) |
| Ignore-pattern matching | Already split into name set / suffix / tail checks without a regexp in the common case (`internal/ignore/pattern.go`) |

## Notes

1. **SQLite writer (#1, #7, #8, #9)** can ship as one PR. A buffered channel of row
   structs, one goroutine that owns the `Tx`, and inserts of e.g. 64 rows per statement.
   `discardDir` and `persistArchive` must go through the same queue. `AnalyzeDir` closes
   the channel and waits for the writer before `EndBulkInsert`.
   *Outcome (#826):* shipped as one PR, with 128 rows per statement (32–512 made little
   difference). A directory left out by `--min-size` is never inserted, so `discardDir` needs
   no delete.
2. **Badger totals during the scan (#2)** changes which link of a hard-linked file is
   counted: scan time decides by first claim (nondeterministic), the tree path by tree
   order (deterministic). The totals at the root are the same either way. Two ways to
   keep today's behaviour:
   (a) keep the post-scan pass only when the scan met a hard-linked file (`linkTracker`
       non-empty), which is rare on most trees, or
   (b) record the hard-linked entries during the scan and build `fs.HardLinks` from them
       in tree order at the end, without reloading directories that have no links.
   Option (a) is the simplest win with no change in behaviour.
   *Outcome (#827):* option (b). Real trees such as `node_modules` almost always hold hard
   links, so (a) would rarely skip the pass. `UpdateStats` sorts the collected links into tree
   order and rewrites only the directories above a counted link.
3. **The syscall work (#4, #5)** decides in-memory scan speed, but it is also where gdu
   leaves the standard library. Keep it behind one `readDirectory(path) ([]entry, dirStat,
   error)` function per platform, so `walkDir` and `resolveFile` stay the same. Extend
   the existing parity tests (`analyzer_parity_test.go`, `entry_parity*_test.go`) to
   compare the new reader against `os.ReadDir` + `Lstat` on the same tree.
   *Outcome (#829):* `readDirectory(path)` returns a reader, the sorted entries and the
   directory's stats; `r.statEntry` describes a file. Linux uses `getdents` and `fstatat`, the
   BSDs `os` and `fstatat`, macOS `getattrlistbulk` (through `purego`) with `fstatat` and `os`
   as fallbacks, and Windows and Plan 9 keep `os.ReadDir`. New tests compare the reader with
   `os.ReadDir` + `os.Lstat`, and whole-tree exports matched `main` on about 790k entries on
   macOS and 371k on Linux. One change: on macOS a file removed after its directory is listed
   is counted as listed, as its stats come from the listing.
4. **Before implementing anything**, re-run `docs/benchmarks` on a large tree (cold and
   warm, Linux and macOS) for the in-memory, badger and SQLite modes. The old `--db`
   numbers disagree with what was measured here.
   *Outcome:* each PR measured its mode before and after on the trees above (macOS, and
   Linux in Docker for #829). `docs/benchmarks` itself has not been re-run yet.
