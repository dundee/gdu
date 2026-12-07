# `report` review

> **Remaining on main (2026-12-02):** 🟡 4 partly fixed · ⬜ 6 open. Fixed findings are removed; the others keep their numbers, which other files refer to. A 🟡 status line says what remains.

## Findings

### ⬜ 4. [Medium] `-o -` closes `os.Stdout`, and on a TTY the spinner is written into the JSON (Confirmed)
- **Status:** ⬜ Open: `exportDir` still closes any `*os.File` (`internal/report/export.go:239-241`), and progress still shares stdout.
- **Where:** `report/export.go:275-280`, `:290-327`; `cmd/gdu/app/app.go:520-532`.
- **Problem:**
  - `exportDir` closes `exportOutput` whenever it is an `*os.File`, including `os.Stdout` for `-o -`. Anything written to stdout afterwards fails silently: the spinner's final `clearTerminalLine`, and `log` output when `--log-file -` is used, since that also points at `os.Stdout` (`cmd/gdu/main.go:265-279`).
  - Progress is enabled when stdout is a TTY, and progress and JSON then share stdout. Under a pty, the captured output begins `"\r\x1b[2K\r ⠇ Scanning... Total items: 0 size: 0 B[1,2,{"progname":"gdu",…"`. The spinner text is glued onto the JSON, and the closing clear is lost because stdout is already closed.
- **Suggestion:** Only close files the export UI opened itself. Better: have the app own the file and close it (via `defer` or an `io.WriteCloser` passed in). Disable progress when `exportOutput` is the same file as `output`, or write progress to stderr.

### ⬜ 6. [Medium] Import and export each hold the whole document in memory, and import builds a generic `any` tree (Confirmed)
- **Status:** ⬜ Open: `ReadAnalysis` still `buff.ReadFrom` + `json.Unmarshal` into `any` (`pkg/analyze/decode.go:14-23`); export still renders into a `bytes.Buffer`.
- **Where:** `report/import.go:16-24`; `report/export.go:245-273`.
- **Problem:**
  - Import calls `buff.ReadFrom(input)`, then `json.Unmarshal` into `any`: one `map[string]any` per item, with every number boxed as a `float64` interface, and only then `analyze.File` objects. Measured: a 75 MB report with 1M files peaks at **810 MB RSS** (`/usr/bin/time -l gdu -n -s -f big.json`), about 800 B per file and about 11× the file size. A 20M-file export would need about 16 GB. ncdu's format document explicitly recommends a streaming parser.
  - Export renders the full JSON into a `bytes.Buffer` before writing, roughly 75 bytes per item plus `bytes.Buffer` growth slack. That adds GBs on top of the in-memory tree at the scale gdu targets, and gains nothing: a partial file is left behind on error anyway (finding 3).
- **Suggestion:** For export, wrap the destination in a `bufio.NewWriterSize(out, 1<<20)` and `Flush` it. For import, use a `json.Decoder` with `Token()`, walking arrays and objects and decoding each info block into a small typed struct (`struct{Name string; Asize, Dsize *json.Number; …}`). That also fixes the number handling in finding 7.

### 🟡 7. [Medium] Hard-link inodes are decoded through `float64` and without `dev`, so sizes are silently dropped (Confirmed)
- **Status:** 🟡 Partly fixed: `dev` is now imported and exported where it changes, and links are keyed by `(dev, ino)` (#749). Remaining: `ino` still decoded via `float64` and read even without `hlnkc` (`pkg/analyze/decode.go:86-88`).
- **Where:** `report/import.go:80-85`; and at the boundary `pkg/analyze/encode.go:108-110` (no `dev` written).
- **Problem:**
  - `ino` passes through `float64`, so values above 2^53 lose precision. Two distinct inodes (9007199254740992 and 9007199254740993) collide, and the second file's size is discarded (test: `size=10, want 20`). 64-bit inode numbers occur on NFS, ZFS, CephFS and Lustre.
  - `ino` is read even when `hlnkc` is absent. ncdu exports older than 1.16 write `ino` for every file, so every file becomes a hard-link candidate.
  - `dev` is ignored, so files on different filesystems that share an inode number are merged. Test: two devices with `ino:12` give `size=10, want 20`.
  - gdu's own export omits `dev`, so ncdu has the same cross-device problem with gdu files.
- **Suggestion:** Decode numbers with `UseNumber` or typed `uint64` fields. Set `Mli` only when `hlnkc == true` or `nlink > 1`. Key hard links by `(dev, ino)`; this needs the `HardLinkedItems` key in `pkg/fs` widened, which is architecture-todo P4 territory. Emit `dev` in the export when the scan crossed filesystems.

### ⬜ 8. [Medium] `--top` export flattens files under the root by base name, and ranks differently from `-n` (Confirmed)
- **Status:** ⬜ Open: `topDir` still re-parents by name and ranks by apparent size (`internal/report/export.go:167-178`).
- **Where:** `report/export.go:204-215`.
- **Problem:**
  - Top files are re-parented directly under the root with only `GetName()`. `gdu -o - --top 3 tree` writes three sibling entries all named `"f.bin"` (reproduced): the paths are lost, duplicate names appear, and the paths the importer reconstructs (`tree/f.bin`) do not exist. Deleting one of those rows in a TUI import would target the wrong file.
  - Ranking uses apparent size because the export UI is never told about `--show-apparent-size` (comment at `:205-206`), while `gdu -n --top` ranks by disk usage. The two commands select different files.
  - The root's totals are recomputed from the top N only (`:213`).
- **Suggestion:** Keep the directory skeleton of each selected file: walk up `GetParent()` and materialise only the ancestor directories, each copied with `exportedDir` so the real totals are kept. Alternatively, emit a flat list under a non-ncdu key. Pass the size metric into `CreateExportUI` and rank by it.

### ⬜ 9. [Low] `hlnkc` and `notreg` are tested for presence, not truth (Confirmed)
- **Status:** ⬜ Open: still presence checks at `pkg/analyze/decode.go:81`, `:89`.
- **Where:** `report/import.go:75-85`.
- **Problem:** `if _, ok := item["hlnkc"].(bool); ok` sets `'H'` for `"hlnkc": false`, and `"notreg": false` sets `'@'` (both reproduced). ncdu writes these keys only when they are true, but the spec defines them as booleans, and other producers (e.g. dua, or hand-written tools) may emit `false`. `read_error` is already handled correctly at `:139`.
- **Suggestion:** `if v, ok := item["hlnkc"].(bool); ok && v`.

### ⬜ 10. [Low] No validation of version, numbers, or unexpected element types (Confirmed)
- **Status:** ⬜ Open: no version check, `int64(float64)` conversions, silent skips unchanged (`pkg/analyze/decode.go`).
- **Where:** `report/import.go:26-37`, `:53-98`, `:63-73`.
- **Problem:**
  - `[99,99,"x",[…]]` is accepted. ncdu requires major version `1`, and metadata must be an object.
  - `asize: 1e30` becomes `int64(1e30)`, which is implementation-defined: it saturates to `MaxInt64` on arm64 (observed) and gives `MinInt64` on amd64. Negative sizes (`dsize: -5`) are accepted. A few such values overflow the parent sums.
  - Elements that are neither an object nor an array (`"junk"`, `42`, `null`) are silently skipped.
  - Error messages carry no location ("file name is not a string"), so a broken 2 GB file cannot be debugged.
  - Trees deeper than about 9,998 levels can be exported by gdu but not re-imported, because of the `encoding/json` depth limit.
- **Suggestion:** Check `major == 1`. Reject negative values and values ≥ 2^63, as the spec's accepted ranges require. Return errors that include the path of the offending entry. A streaming decoder (finding 6) can also lift the depth limit.

### 🟡 11. [Low] Real ncdu exports import with wrong directory sizes and lose metadata (Confirmed)
- **Status:** 🟡 Partly fixed in #762: an ncdu export's directory `dsize` is taken as its own usage (header `progname`), so totals match ncdu. Still open: `excluded`, file-level `read_error`, the root `/` label.
- **Where:** `report/import.go:99-117`, `:136-161`.
- **Problem:**
  - For ncdu-produced files, a directory's `dsize` is its own usage. `exportedOwnUsage` computes `max(own − Σchildren, 0)`, which is 0 for every non-empty directory, so all their own blocks are dropped. The directory's `asize` is discarded entirely. In a test, the root showed usage 8192 where ncdu shows 16384.
  - `excluded` items are imported as ordinary 0-byte files.
  - File-level `read_error` is ignored.
  - A root named `/` becomes `Name: ""`, so `gdu -n -s -f` prints an empty label.
- **Suggestion:** This is fixed together with finding 1 (the `gdu_*` keys say which semantics apply). Map `excluded` to a distinct flag and file `read_error` to `'!'`. Special-case the root `/`.

### ⬜ 12. [Low] The `--depth`/`--top` transforms drop `shsize` and symlink targets are never exported (Confirmed)
- **Status:** ⬜ Open: `exportedFile` still omits `SharedUsage` (`internal/report/export.go:151-165`); `File.EncodeJSON` writes no symlink target.
- **Where:** `report/export.go:188-202`; `pkg/analyze/encode.go:81-118`.
- **Problem:**
  - `exportedFile` copies `Symlink` but not `SharedUsage`, so `--exclusive-size --depth N -o` loses `shsize` for files inside the depth limit.
  - `Symlink` is copied, but `File.EncodeJSON` never writes it, so `--show-symlink-target` on an imported report shows nothing.
  - Names go through `json.Marshal`, which replaces invalid UTF-8 with U+FFFD. Non-UTF-8 filenames are therefore exported lossily (ncdu writes the raw bytes), and a re-imported tree points at paths that do not exist.
- **Suggestion:** Copy `SharedUsage` through an optional interface, `interface{ GetSharedUsage() int64 }`, the same way as `fs.SymlinkItem`. Add a gdu-private `"gdu_target"` key. For non-UTF-8 names, either document the loss or add an escape scheme.

### 🟡 14. [Low] Interface stubs and dead `ReadFromStorage` (Confirmed, architecture-todo P7 still valid)
- **Status:** 🟡 `ReadFromStorage` is wired up (#740). #758 shrinks `app.UI` to six methods, removing the `SetCollapsePath`/`SetShowSymlinkTarget` stubs. Remaining: the `ListDevices`/`ReadAnalysis` refusals, which the flag validation now keeps from being called.
- **Where:** `report/export.go:78-122`.
- **Problem:** `StartUILoop`, `SetCollapsePath`, `SetShowSymlinkTarget`, `ListDevices` and `ReadAnalysis` exist only to satisfy `app.UI`. `ReadFromStorage` has no production caller at all: `--read-from-storage` goes through `AnalyzePath`, and the only callers of `ReadFromStorage` are in tests.
- **Suggestion:** Split `app.UI` (P7). Delete `ReadFromStorage` from the interface and its implementations unless it is wired up.

### 🟡 15. [Nit] Smaller issues
- **Status:** 🟡 Partly fixed: the stale sorting comment and the immediately-joined scan goroutine are gone (#740). Remaining: unescaped `build.Version`, the always-true `currentDepth+1 <= ui.depth`, `summarizeDir`, global `color.NoColor`, duplicated formatters.
- `export.go:250-251`: `build.Version` is spliced into JSON unescaped. A version string containing a quote would produce invalid JSON; use `addString` or `strconv.Quote`.
- `export.go:231`: `currentDepth+1 <= ui.depth` is always true inside the `currentDepth < depth` branch.
- `export.go:243`: stale comment ("Sorting is now handled by GetFiles…").
- `export.go:238-240`: `summarizeDir` is a one-line pass-through.
- `export.go:71-73`: `color.NoColor` is set globally (P8 still valid).
- `export.go:126-151`: the scan runs in a goroutine that is joined immediately.
- `export.go:330-382`: a byte-for-byte copy of `stdout`'s size formatters (P1 still valid; P1's claim that there is "no direct format test" is stale, since `TestFormatSize`/`TestFormatSizeDec` now exist).

## Design suggestions

1. 🟡 **Split the package (S–M).** Move the codec (`ReadAnalysis`, plus the JSON-writing logic now spread over `pkg/analyze/encode.go`, `stored.go`, `sqlite.go` and others) into a `pkg/ncdujson` package that owns the format: version, keys, and the ncdu-versus-gdu semantics. `report` then becomes only the export frontend. This removes the `stdout → report` edge (stdout imports `report` solely for the parser), puts both directions of the format in one module so finding 1 cannot recur, and makes compatibility testable in one place. (#740: `ReadAnalysis` moved to `pkg/analyze` next to `EncodeJSON`, `stdout` no longer imports `report`; no dedicated codec package)
2. ⬜ **Streaming codec (M).** Encode through `bufio.Writer`, and decode with `json.Decoder.Token` into typed info blocks. This fixes findings 6, 7 and 10 together, and roughly halves peak memory for both `-o` and `-f`.
3. ⬜ **The app owns file lifecycles (S).** `createUI` would pass an opener, `func() (io.WriteCloser, error)`, instead of an open file. The export creates a temp file, writes, closes, and renames on success. This fixes findings 3 and 4 and the leaked handle.
4. ⬜ **Shared output-mode resolution and walker (M, architecture-todo P5 still valid).** Precedence differs from `stdout` (`summarize > top > depth` here, `top > depth > summarize` there), and `limitDirByDepth` duplicates `stdout.printDirWithDepth`.
5. ⬜ **Return `fs.Item` from `ReadAnalysis` (S, P6 partially done).** The export side no longer type-asserts. The import side still returns `*analyze.Dir`, and the `tui` and `webui` callers depend on that.

## Test gaps

- ⬜ A compatibility test against ncdu semantics: sum own `dsize` over the tree and compare with gdu's root total. With an `ncdu` binary on `PATH`, an optional integration test of `ncdu -f gdu.json -o -` re-export.
- 🟡 Hostile import names (`"/etc"` as a subdirectory, `"../x"`, `"."`, `""`): the import should reject them, or `GetPath()` should stay under the root. (#739: the `Deleter` test refuses them; no import-side test)
- ⬜ `-o -`: stdout must not be closed. An app-level test that a failed run does not truncate an existing `-o` file, including `-f X -o X`.
- 🟡 Import of `hlnkc:false`, `notreg:false`, inodes above 2^53, and identical `ino` on different `dev`. (#749: devices round-trip and count separately; the rest untested)
- ⬜ A version check (major ≠ 1 rejected), and negative or out-of-range sizes.
- ⬜ `--top` export: preserved paths and no duplicate sibling names; ranking parity with `stdout`.
- ⬜ `--depth` export with `--exclusive-size`: `shsize` survives.
- ⬜ A memory benchmark for importing about 1M entries, to guard a future streaming decoder.
- ⬜ Test hygiene: `TestExportToFile*` write `output.json` into the package directory. Use `t.TempDir()`.
