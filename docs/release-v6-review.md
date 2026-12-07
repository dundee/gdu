# Release Review: Changes Since `v5.39.0` (v6.0.0 Readiness)

Reviewed range: `v5.39.0` (`505ddc5`) to `645ca65` (45 commits, 382 files changed).

> **Fixed in `Makefile`:** `build-all: export GOFLAGS = $(GOFLAGS_RELEASE)` overrode `$(GOFLAGS)` inside the `build-all` recipe, causing `dist/gdu_linux_amd64` to build without `-buildmode=pie` (identical to `dist/gdu_linux_amd64_static`, and causing `--self-update` to replace it with `_static`). Line 83 of `Makefile` now passes `-buildmode=pie $(GOFLAGS_RELEASE)` explicitly.

---

## High / Medium Findings Remaining

### 1. SQLite backend gaps (Correctness & Guards)
- **Archive guards do not recognize SQLite-loaded archives** (`pkg/analyze/sqlite.go:546-554`, `pkg/analyze/archive.go:14-35`, `internal/remove/deleter.go:192-195`, `internal/tui/actions.go:420-422`, `internal/webui/tree.go:171-192`):
  - `SqliteItem.GetType()` returns `"Directory"` for every `isDir=1` row, and `IsArchiveDir` only checks `*ZipDir`, `*TarDir`, and `*StoredDir`.
  - When browsing a database created with `--db x.sqlite --archive-browsing`, `Deleter` and the TUI/WebUI archive checks do not treat archive subdirectories/entries as archive items. (On disk `os.OpenRoot` still fails with `ENOTDIR`, so archive contents aren't deleted, but UI confirmations and `IsArchiveDir` guards misfire.)
- **Hard-link deletion accounting is wrong in SQLite** (`pkg/analyze/sqlite.go:742,776-803`, `CONTEXT.md`):
  - `SqliteItem.UpdateStats` returns `nil` and `SqliteItem.RemoveFile` subtracts `size`/`usage` unconditionally from ancestors without consulting `*fs.HardLinks` or promoting another remaining hard link (unlike `removeFromTotals` in `pkg/analyze/hardlinks.go:74-89`).
- **Exclusive/shared size not persisted in SQLite** (`pkg/analyze/sqlite.go:54-65,692-724`, `CONTEXT.md`):
  - The `items` schema has no `shared_usage` column, and `SqliteItem.encodeFileJSON` omits `shsize` (unlike `File.EncodeJSON` in `pkg/analyze/encode.go` and `storedEntry` in `pkg/analyze/storage_codec.go`).

### 2. Concurrency & Tree-Locking (ADR 0005)
- **Unguarded `ScannedRootPaths` read in TUI `rescan`** (`internal/tui/actions.go:97-105`, `docs/adr/0005-the-session-owns-the-tree.md`):
  - `rescan` calls `analyze.ScannedRootPaths(dir)` (which iterates `dir.GetFiles(...)`) without holding `ui.readTree()`.
- **`StoredDir.RemoveFile` subtracts totals unconditionally** (`pkg/analyze/stored.go:371-375`):
  - If called with an item not present in `f.Files` (or on an unloaded `StoredDir`), `f.Files.Remove(item)` is a no-op while `removeFromTotals(f, item)` still subtracts the item's stats. (`remove.Deleter` guards membership before calling `RemoveEntry`, so this affects direct callers.)

### 3. Settings & Flag Validation (ADR 0008)
- **`BLOCK_SIZE` / `BLOCKSIZE` resolved inside frontends instead of `settings`** (`internal/common/ui.go:88-111`, `internal/stdout/stdout.go:68-70`, `internal/report/export.go:53-55`, `internal/tui/tui.go:170-172`, `internal/webui/webui.go:107-109`, `docs/adr/0008-settings-are-resolved-once.md`):
  - Each frontend calls `SetBlockSizeFromEnvironment()` during `Create*UI` and mutates `ui.UseSIPrefix` and block-size fields after `cmd/gdu/app/settings.go` resolved settings.
- **Analyzer replaced mid-run for multi-path `stdout`** (`cmd/gdu/app/analyzer.go:17-27`, `internal/stdout/stdout.go:204-206`):
  - `App.analyzer` selects `TopDirAnalyzer` for `frontendStdout` even when `len(paths) > 1`, forcing `stdout.UI.AnalyzePaths` to replace `ui.Analyzer` with `analyze.CreateAnalyzer()`.
- **Remaining silent flag conflicts** (`cmd/gdu/app/settings.go:57-68`, `cmd/gdu/app/app.go:126-147`):
  - `--interactive` is still silently overridden by `--output-file`, `--top`, `--summarize`, `--no-prefix`, `--no-progress`, and `--show-version` in `Flags.ShouldRunInNonInteractiveMode`.
  - `--db` combined with `--input-file` is not rejected in `conflicts` (`App.analyzer` opens/checks the DB before `runAction` reads `--input-file`).

### 4. TUI Navigation Edge Case (ADR 0002)
- **Virtual root cursor selection matches by basename** (`internal/tui/tui.go:642-657`):
  - When exiting a scanned root up to the virtual top-level directory, `fileItemSelected` calls `ui.indexOf(nestedDir.GetName())`. If two scanned roots share a basename (e.g. `/a/data` and `/b/data`), it selects the first matching name rather than the exited item.

### 5. Packaging & Release Trust
- **`gdu.spec` version is stale** (`gdu.spec:2`):
  - Still lists `Version: 5.37.0` (though `%build` flags were updated to `github.com/dundee/gdu/v6`).
- **`--self-update` verifies SHA-256 without GPG signature verification** (`internal/selfupdate/selfupdate.go:179-209`, `docs/adr/0004-self-update-only-for-release-binaries.md:40,54`):
  - By design per ADR 0004, `Updater.download` checks `sha256sums.txt` from the GitHub release rather than `sha256sums.txt.asc`.

---

## Standards & Code Smells (Lower Priority / Cleanup)

- **Stale / incomplete docs**:
  - `internal/webui/webui.go:25-27`: doc comment still says `UI` embeds `*common.UI` *"so that all the generic `Set*` configuration methods are provided for free"*.
  - `docs/architecture-todo.md`: P6 is still listed as open even though `internal/report/export.go` no longer type-asserts `*analyze.Dir`/`*analyze.File`; ADR 0009's note that badger opens per operation was superseded by `#773` in `internal/badgerstore/badgerstore.go:19-32`.
- **Private `set*` wrappers in TUI**: `internal/tui/tui.go:258-414` still routes `apply(s)` through ~30 one-line `set*` methods.
- **Duplicated helpers**:
  - `isPathElement` in `pkg/analyze/archive.go:47-53` and `internal/remove/deleter.go:240-247`.
  - `isArchiveType` / `isArchiveDescendant` in `internal/webui/tree.go:171-192` vs `analyze.IsArchiveDir` / `analyze.IsArchiveEntry` in `pkg/analyze/archive.go:14-35`.
  - `scanObserver()` spinner closure in `internal/stdout/stdout.go:490-508` and `internal/report/export.go:221-239`.
  - `addSqliteString` (`pkg/analyze/sqlite.go:726-733`) vs `addString` (`pkg/analyze/encode.go:154-161`).

---

## Breaking Changes to Call Out in v6.0.0 Release Notes

1. **Go module & public API (`#752`, `#753`, `#757`, `#774`)**: Module path bumped to `github.com/dundee/gdu/v6`; frontends/helpers moved under `internal/`; `fs.Item` is read-only; database drivers moved to `pkg/analyze/badger` and `pkg/analyze/sqlite`.
2. **Existing `--db` databases (`#743`, `#759`)**: Databases written by v5.x (badger and SQLite) are refused with `ErrStoredFormat` and must be re-scanned.
3. **Contradictory flags (`#758`)**: Conflicting flag pairs (including across config files and CLI flags) now return an error instead of silently picking one.
4. **Windows default metric (`#737`)**: Windows now defaults to disk usage instead of apparent size.

---

## Verification Status (at `645ca65` + `Makefile` fix)

- `go test ./...`: passed across all Go packages.
- `go test -race -count=1 ./...`: all packages passed (network/pasteboard packages `internal/selfupdate`, `internal/webui`, `internal/tui` verified outside sandbox).
- `npm --prefix internal/webui/frontend test`: 9 test files, 75 tests passed.
- Cross-compilation (`CGO_ENABLED=0 go build -o /dev/null ./cmd/gdu`) across `darwin/{amd64,arm64}`, `linux/{amd64,arm64,arm}`, `{freebsd,netbsd,openbsd,windows}/amd64`, `windows/arm64`, `android/arm64`: all 11 targets succeeded.
- `linux/amd64` PIE build check (`GOFLAGS="-buildmode=pie -trimpath -mod=readonly -modcacherw -pgo=default.pgo"`): `go version -m` confirmed `-buildmode=pie`, `-pgo=default.pgo`, `-trimpath=true`.
- `make lint` (`golangci-lint`): not run locally (`golangci-lint` not installed).
