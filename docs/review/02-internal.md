# `internal/common` (+ `internal/testanalyze`, `internal/testapp`, `internal/testdev`, `internal/testdir`) review

> **Remaining on main (2026-12-02):** 🟡 0 partly fixed · ⬜ 13 open. Fixed findings are removed; the others keep their numbers, which other files refer to. A 🟡 status line says what remains.

## Findings

### ⬜ 3. [Medium] The relative→absolute "twin" embeds the cwd unescaped, so `-I`/`-X` fail in directories like `~/c++` (Confirmed)
- **Status:** ⬜ Open: `regexPatternFragments` still embeds `filepath.Abs(path)` with only `escapePathSeparators` (`ignore.go:47-55`).
- **Where:** `ignore.go:45-48` (`filepath.Abs(path)` then `escapePathSeparators` only).
- **Problem:** For a relative pattern `p`, the code builds `filepath.Abs(p)`, which is `cwd + "/" + p`, and only escapes backslashes. Regex metacharacters in the cwd are left in. Running `gdu -I node_modules` from `/tmp/…/c++` fails with `error parsing regexp: invalid nested repetition operator: '++'` (reproduced). A cwd containing `[`, `(` without a closing `)`, `*`, `?` or `{` fails or mismatches the same way. `filepath.Abs` also runs `Clean` on the **regex**: `foo/./bar` (where `.` means "any character") becomes `foo/bar`, and a trailing `/` is dropped.
- **Why it matters:** Users get a confusing error unrelated to their pattern, which depends on where gdu was started.
- **Suggestion:** `twin := "(?:" + regexp.QuoteMeta(cwd) + `[\\/](?:` + p + "))"`, without cleaning. Also, scanned roots are always absolute (`cmd/gdu/app/app.go:396`), so the absolute→relative twin (`ignore.go:49-52`, `:104-107`) can never match. Drop it to halve the regex size (helps #1).

### ⬜ 4. [Medium] `-G`: patterns with a slash in the middle match at any depth, unlike git (Confirmed, locked in by a test)
- **Status:** ⬜ Open: `gitignore.go` unchanged since the review.
- **Where:** `gitignore.go:80-81` (`!rooted` → `(?:.*[\\/])?` prefix); `stripGitignoreDecorations` (`gitignore.go:105-121`) only treats a *leading* `/` as an anchor. Locked in by the test at `gitignore_test.go:74-78` ("`logs/*.tmp` matches `x/logs/a.tmp`").
- **Problem:** gitignore(5): "If there is a separator at the beginning **or middle** of the pattern, then the pattern is relative to the directory level of the particular .gitignore file itself." gdu anchors only on a leading `/`, so these patterns match anywhere:
  - `build/Release`
  - `docs/_build`
  - `.vuepress/dist`
  - `a/**`, which is reduced to `a` and then matches any directory named `a` (verified)

  The `TranslateGitignorePattern` doc comment says "a name without / matches at any depth", which suggests names *with* `/` are anchored. They are not.
- **Why it matters:** gdu hides directories git would not ignore, so it reports less than is on disk. That is the failure mode the code rejects negations to prevent.
- **Suggestion:** Treat `rooted = strings.Contains(strings.TrimSuffix(pattern, "/"), "/")` (after removing a leading `**/`). Update the test and the doc comment.

### ⬜ 5. [Medium] `-G` rejects any file containing `!`, which rules out many real `.gitignore` files; the stated reason only partly holds (Confirmed)
- **Status:** ⬜ Open: `gitignore.go` unchanged since the review.
- **Where:** `gitignore.go:43-49`, test `gitignore_test.go:198-214`.
- **Problem:** The error says "gdu prunes whole directories, so an already ignored directory cannot be un-ignored". But git has exactly the same rule ("It is not possible to re-include a file if a parent directory of that file is excluded"). What negation actually does is un-ignore a **sibling** that a broader pattern caught, for example:
  - `.yarn/*` + `!.yarn/releases` (GitHub's Node template)
  - `build*/` + `!build-tools/`
  - `!.gitkeep`, `!.vscode/settings.json`

  Evaluating patterns in order with last-match-wins on each directory reproduces git's directory-level result exactly, and it fits pruning. Today `gdu -G .gitignore` aborts on a stock Node, Python (`!…`) or Unity `.gitignore`.
- **Why it matters:** The flag's main use case often fails.
- **Suggestion:** Keep a list of `(matcher, negate)` and evaluate last-match-wins per directory. Alternatively, reuse `github.com/go-git/go-git/v5/plumbing/format/gitignore`, which is already a dependency (`pkg/cleanup/gitignore.go:9`). It implements negation, domain anchoring and dir-only semantics, so this would also fix #4 and #8. It is still far cheaper than the current giant regex when used with tier 2 from #1.

### ⬜ 6. [Low] The match-everything guard is bypassed when scan roots are present (`/*`, `/**`, `/?*`) (Confirmed)
- **Status:** ⬜ Open: `gitignore.go` and its test unchanged since the review.
- **Where:** `gitignore.go:94`, `gitignore.go:143-145`.
- **Problem:** `matchesEveryPath` only tests the sentinels `"\x00\x01"` and `"\x00\x01/\x02\x03"`. A rooted pattern compiles to `(?:/root)[\\/]…`, so the sentinels never match it. `/**` with roots `["/home/me"]` is accepted and matches every directory under the root, which empties the scan. `/*` is also accepted and hides every top-level directory. The test (`gitignore_test.go:216-231`) only checks `roots == nil`, which production never uses (`app.go:356` always passes `paths`).
- **Why it matters:** This is the exact situation the guard was written for, and it fails silently.
- **Suggestion:** Also test `root + "/\x00\x01"` and `root + "/\x00\x01/\x02\x03"` for each root. Add roots to the test table.

### ⬜ 7. [Low] `-i` paths are not cleaned, so `-i /data/cache/` silently ignores nothing (Confirmed)
- **Status:** ⬜ Open: `SetIgnoreDirPaths` still uses the raw argument as the key (`ignore.go:101`).
- **Where:** `ignore.go:97-99`.
- **Problem:** Absolute arguments are used as map keys exactly as typed. The analyzers look up `filepath.Join(parent, name)`, which is always clean. `/data/cache/` (shell completion adds the trailing `/`) and `/data/x//y` never match (verified). Relative arguments happen to work only because `filepath.Abs` cleans them.
- **Suggestion:** `ui.IgnoreDirPaths[filepath.Clean(path)]`. Also add `filepath.Clean` for `-I` patterns that are plain paths, or document that `-I` is a full-path regex.

### ⬜ 8. [Low] `-G` anchors leading-`/` patterns to the *scan roots*, not to the `.gitignore`'s own directory
- **Status:** ⬜ Open: `gitignore.go` unchanged since the review.
- **Where:** `gitignore.go:82-83`, `scanRootPrefix` at `gitignore.go:127-136`; `app.go:356`.
- **Problem:** Git anchors to the directory that contains the `.gitignore`. The README example `gdu -G .gitignore /` (`README.md:139`) anchors `/build` to `/build` on the filesystem root, not to `$PWD/build`. With several roots, one pattern is anchored under every root. Nested `.gitignore` files are not read at all (only one file is supported), which is reasonable but should be documented next to the flag.
- **Suggestion:** Anchor to `filepath.Dir(abs(ignoreFile))` (git semantics). Directories outside that tree are then unaffected by anchored patterns. Document "single file, no nested .gitignore". If scan-root anchoring is intentional (a global ignore file written in gitignore syntax), say so in `--help` and the README.

### ⬜ 9. [Low] Each ignored directory goes through logrus formatting under a global mutex (Confirmed)
- **Status:** ⬜ Open: #764 moves these per-hit logs to `slog.Info`, which still formats each one at the default level; drop them or log at Debug.
- **Where:** `ignore.go:181`, `:190`, `:199`, `:222`, `:251`; `filesystem.go:71`.
- **Problem:** The default log level is Info, and the output is `/dev/null` (`cmd/gdu/main.go:279`), so every hit is fully formatted and then written under `logger.mu`. In a parallel benchmark `IsHiddenDir` cost 672 ns and 10 allocations per hit, compared with about 1 ns for the check itself. With `-H` on a home directory, or `-E`/`-T` (one log line per *file*, `ignore.go:222`/`:251`), this serializes worker goroutines.
- **Suggestion:** Drop per-item logs or guard them with `if log.IsLevelEnabled(log.DebugLevel)` and log at Debug.

### ⬜ 11. [Low] `BLOCK_SIZE` handling differs from GNU du in a few visible ways (Confirmed by code)
- **Status:** ⬜ Open: `SetBlockSizeFromEnvironment` and `blockSizeMultiplier` unchanged (`internal/common/ui.go:86-187`).
- **Where:** `ui.go:66-89`, `ui.go:135-166`.
- **Problem:**
  - `DU_BLOCK_SIZE` is ignored. GNU du checks it before `BLOCK_SIZE`.
  - `KB`/`MB`/… (upper-case K) are rejected. GNU treats `KB` as 1000, and only `kB` is accepted here.
  - `Ki`/`Mi` without `B` are accepted, but GNU rejects them.
  - The `'` thousands-grouping prefix and the `B`/`b`/`c`/`w`, `Z`/`Y`/`R`/`Q` suffixes are not supported.
  - `POSIXLY_CORRECT` (512-byte blocks) is ignored.

  Invalid values are silently ignored, which matches du's behaviour for env vars.
- **Suggestion:** Add `DU_BLOCK_SIZE` first in the lookup chain and accept `KB`→1e3 (cheap). Document the rest as unsupported. Don't accept `Ki` alone, or note it as an extension.

### ⬜ 12. [Low] The ignore closures read live `*UI` fields instead of a snapshot (Suspected latent bug)
- **Status:** ⬜ Open: the closures still read `ui.IgnoreDirPathPatterns` and the other-device mounts at call time. #765 removed the TUI's write to `IgnoreDirPathPatterns`; choosing a device now replaces `otherDevices`, between scans.
- **Where:** `ignore.go:276-303` (closures call `ui.ShouldDirBeIgnoredUsingPattern`, which reads `ui.IgnoreDirPathPatterns` on every call).
- **Problem:** The switch picks a branch based on whether `IgnoreDirPathPatterns != nil` *at creation time*, but the closure dereferences the field *at call time*. If the field becomes `nil` while a func built earlier is still in use (`tui/tui.go:640` sets it to `nil` on error), `(*Regexp)(nil).MatchString` panics. Concurrent writes (TUI) and reads (scan workers) on the field are also a data race in principle.
- **Suggestion:** Capture `paths, re, hidden := ui.IgnoreDirPaths, ui.IgnoreDirPathPatterns, ui.IgnoreHidden` in locals and build the predicate from those. The seven-case switch then collapses into a list of predicates, and a predicate is added only when its option is set.

### ⬜ 13. [Nit] Smaller gitignore glob deviations (Confirmed)
- **Status:** ⬜ Open: `gitignore.go` unchanged since the review.
- `a**b` crosses separators (`gitignore.go:160-162`, asserted by the test at `gitignore_test.go:116-119`). In git, `**` that is not next to slashes is an ordinary `*`.
- `[!x]` and `[/]` can match a separator: `foo[!x]bar` matches `foo/bar` (verified; `gitignore.go:203-207`). In git, wildcards never match `/`.
- `strings.TrimSpace` (`gitignore.go:39`) removes leading whitespace, which git treats as significant. It also removes an *escaped* trailing space before `\` is processed, so `foo\␠` becomes `foo\` and matches a literal backslash (see the test at `gitignore_test.go:121-126`). Git trims only unescaped trailing spaces.

### ⬜ 14. [Nit] `FormatNumber` misformats negative numbers (Confirmed by code)
- **Status:** ⬜ Open: `FormatNumber` unchanged (`internal/common/ui.go:211`).
- **Where:** `ui.go:190-205`. `FormatNumber(-123456)` gives `"-,123,456"`. Current callers pass only item counts, so this is latent. Fix it or document "n ≥ 0". The function belongs with the shared formatter planned in architecture-todo **P1** (still valid).

### ⬜ 15. [Low] Test helpers write fixtures into the source tree and depend on cwd and execution order (Confirmed)
- **Status:** ⬜ Open: `internal/testdir/test_dir.go` and `TestIgnoreFromFile` unchanged.
- **Where:**
  - `internal/testdir/test_dir.go:9-25`
  - `internal/common/ignore_test.go:76-102` (`TestIgnoreFromFile` creates `./ignore` and never removes it; it is only deleted by the *later* `TestIgnoreFromFileWithRelativePaths` at `:236`)
  - `.gitignore:7-8` (`/test_dir`, `/tui/test_dir`)
- **Problem:**
  - `CreateTestDir` is called at 261 sites in 30 test files. It creates `./test_dir` in the package directory and panics on failure.
  - If a test fails before the deferred cleanup runs, or if two `go test` runs hit the same package at once (IDE plus CLI, or concurrent agents), the fixture leaks or two runs fight over it. There is a leftover `tui/test_dir/test_dir/nested` in the tree right now, and `.gitignore` entries hide these leaks.
  - `go test -run 'TestIgnoreFromFile$' ./internal/common` leaves an untracked `ignore` file.
  - Because everything depends on the cwd, none of these tests can use `t.Parallel()`.
- **Suggestion:** Change the API to `testdir.Create(t testing.TB) string`, using `t.Chdir(t.TempDir())` (Go ≥1.24) before creating `test_dir`. The relative names in the 261 call sites keep working, cleanup is automatic, and the source tree stays clean. Migrate mechanically with a thin `CreateTestDir()` shim during the transition. Use `t.TempDir()` in `TestIgnoreFromFile`.

### ⬜ 16. [Low] Mock fidelity issues in `testapp`/`testanalyze`/`testdir` (Confirmed)
- **Status:** ⬜ Open: all sub-items remain; #747 only shrank `MockedAnalyzer` to the new two-method interface, which still ignores its options.
- `MockedApp.SetRoot/SetFocus/SetInputCapture/...` return `nil *tview.Application` (`testapp/app.go:65-99`). Any production code that chains (`app.SetRoot(...).SetFocus(...)`) would pass in production and nil-panic in tests. The root cause is that `TermApplication` returns the concrete `*tview.Application` (`common/app.go:15-22`). The interface should return nothing, or itself.
- `MockedApp.SetBeforeDrawFunc` appends to the exported `BeforeDraws` without the mutex that guards `updateDraws` (`testapp/app.go:102-105`). `GetUpdateDraws` returns the internal slice, which aliases the mock's storage.
- `MockedAnalyzer.AnalyzeDir` ignores the `ignore` and filter arguments, and its tree is internally inconsistent: root usage is `1e12+1`, while the children sum to more (`testanalyze/analyze.go:24-68`). Frontend tests therefore cannot check that filters are passed through.
- `ItemFromDirWithSleep*` sleep 600 ms each (`testanalyze/analyze.go:128-138`). This is timing-based synchronization and adds about 2 s to the suite. Use a channel the test releases.
- `MockedPathChecker` returns `(nil, nil)` (`testdir/test_dir.go:28-30`), which breaks the `os.Stat` contract. Return a stub `fs.FileInfo`.
- `common/ui_test.go:68-130` defines a second `MockedAnalyzer` that duplicates `testanalyze`.
- Doc drift: `testdev/dev.go:15` ("from /proc/mounts") and `testapp/app.go:94` ("QueueUpdateDraw does nothing" on `GetUpdateDraws`).
- The `*_test.go` files in the helper packages mostly assert that stubs return their stubbed values (for example `testapp/app_test.go:76-112`). They add maintenance cost but catch nothing.

## Design suggestions

2. 🟡 **Split `common.UI` into two value objects and stop embedding it (M–L).** (#747: scan settings are now kept in `common.UI` and passed as `analyze.Options` per scan; `UI` is still embedded and still mixes display options)
   `UI` currently mixes:
   - scan filters (`IgnoreDirPaths`, patterns, hidden, other-FS, types);
   - display options (`UseColors`, `UseSIPrefix`, `ShowProgress`, `ShowApparentSize`, `ShowRelativeSize`, block size);
   - analyzer-forwarding setters (`SetFollowSymlinks`, `SetExclusiveSize`, … at `ui.go:40-63`).

   Embedding `*common.UI` in tui, stdout, report and webui promotes about 30 methods into each frontend. That is how they satisfy the fat `app.UI` (architecture-todo **P7**, still valid) and is part of the TUI god object (**P9**, still valid). The forwarding setters create a temporal coupling: they must be called *after* `SetAnalyzer` (`app.go:289-314`), and swapping analyzers loses them, which is why `pkg/analyze/analyzer.go:99` `copySettings` exists.
   Proposed shape:
   - `ScanOptions` (filters plus follow-symlinks, exclusive size, annex, archives, time filter), built once by `cmd/gdu/app`, passed to the analyzer constructor, with `ScanOptions.DirFilter()` returning the compiled matcher from #1/#12;
   - `FormatOptions` (units, block size, SI, colors), which is the natural home for architecture-todo **P1**'s shared formatter (still valid; `FormatNumber` and the prefix constants already live here).

4. ⬜ **Use one gitignore implementation (S–M).**
   `pkg/cleanup` already uses go-git's gitignore matcher with real nested-file and domain semantics. `internal/common` has its own regex translator (209 lines) with the divergences in #4–#6, #8 and #13. Backing `-G` with the same library (patterns parsed with `domain = dir of the ignore file`, evaluated per directory with `isDir=true`) removes the translator and its sentinel heuristics, adds negation support, and puts all gitignore semantics in one place.

5. ⬜ **Replace the seven-case `createPathIgnoreFunc` switch with composed predicates (S).**
   Build `[]func(name, path string) bool` from the options that are set, and return a single closure (or the only element when there is one). Each new filter then needs one line instead of doubling the case count. Snapshot all config into the closure (#12).

## Test gaps

- ⬜ `TranslateGitignorePattern` with **non-empty roots** for `/*`, `/**` and `/?*` (#6).
- ⬜ A git-conformance table: for a fixture tree plus `.gitignore`, compare `CreateIgnoreFunc` results against `git check-ignore --no-index -v` (skip if `git` is missing). It would have caught #4, #5 and #13, and the current tests that lock in non-git behaviour (`gitignore_test.go:74-78`, `:116-119`, `:121-126`) would need revisiting.
- ⬜ `-I`/`-X` from a cwd containing regex metacharacters (`t.Chdir` into `t.TempDir()/c++`) (#3).
- ⬜ `SetIgnoreDirPaths` with a trailing slash and a double slash (#7).
- ⬜ TUI: after `deviceItemSelected`, user `-I`/`-G` patterns still apply, and a mount point named `c++` or `a.b` is handled literally (#2; belongs in `tui` tests).
- ⬜ A benchmark for `CreateIgnoreFunc()` with a realistic 50-line `-G` file and with three `-I` patterns, so the cost from #1 cannot regress unnoticed.
- ⬜ `BLOCK_SIZE`: `DU_BLOCK_SIZE` precedence, `KB`, `'1K` (#11).
- ⬜ `FormatNumber` for `0`, `-1` and `-1000` (#14).
- ⬜ `CreateIgnoreFunc` with `IgnoreOtherFilesystems` called concurrently under `-race`. The cache claims lock-free sharing, but no concurrent test exists; the tests also swap the package-global `getFilesystemID` (`filesystem_test.go:15-21`), which blocks `t.Parallel`.
