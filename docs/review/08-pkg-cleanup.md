# `pkg/cleanup` review

> **Remaining on main (2026-12-02):** 🟡 1 partly fixed · ⬜ 9 open. Fixed findings are removed; the others keep their numbers, which other files refer to. A 🟡 status line says what remains.

## Findings

### ⬜ 2. [Medium] A user rule's **review** confidence is overridden by a default **safe** rule on its children (Confirmed)
- **Status:** ⬜ Open: `pinnedBelow` and rule precedence unchanged.
- **Where:** `classify.go:298-312`, `classify.go:448-461`
- **Problem:** `pinnedBelow` treats *every* path rule as more specific, including lower-priority default rules. Take the user rule `{category: app-cache, confidence: review, path: ~/.cache}`. The default `~/.cache/*` pins it, so it is split. Each child then matches the default `~/.cache/*` rule "on its own" and gets `Safe`. Reproduced: `~/.cache/thing` → `{app-cache safe}`, and `~/.cache` itself → no match. The comment on `Config.Rules` ("evaluated before DefaultRules") suggests that user rules win.
- **Why it matters:** Writing a rule to make something *more* cautious silently has the opposite effect for everything below it.
- **Suggestion:** Only let a rule pin or override inside a split if it is at least as specific *and* comes no later than the split rule. Alternatively, keep the stricter confidence: when a child's own match comes from a rule with a higher index than the carried match, use `min(carried.Confidence, own.Confidence)`.

### ⬜ 3. [Medium] The git-ignored fallback turns whole home directories and nested repos into candidates (Confirmed)
- **Status:** ⬜ Open: git-ignored fallback and `gitignore.go` unchanged.
- **Where:** `classify.go:363-365`, `gitignore.go:22-61`
- **Problem:** Any item a `.gitignore` matches becomes a `GitIgnored` unit, and the walk never descends into it. Three cases were reproduced:
  1. **Dotfiles repo in `$HOME`.** This is a common pattern: `.git` in `~` plus a `.gitignore` of `*` and `!.bashrc`. `~/Documents` and `~/Pictures` become `git-ignored` units, and the root total says everything is git-ignored.
  2. **Meta-repo ignoring a checkout directory**, e.g. `/repos/`. The ignored directory holds other repositories with uncommitted work, yet it is one unit. The nested `.git` is never seen because the walk stops at the unit.
  3. **Small precious files.** Ignored files such as `terraform.tfstate` (often the only copy of infrastructure state), `.env`, `*.pem` and `*.key` are listed as candidates.

  Ignore patterns also say nothing about whether a file is *tracked*: files added with `git add -f` still match. In addition, `.git/info/exclude` and `core.excludesFile` are not read.
- **Why it matters:** Confidence is **review**, but the "By category" projection presents these as space you can reclaim, sometimes the largest one. The unit model means a single click deletes a whole tree.
- **Suggestion:**
  - (a) Do not use the git-ignored signal when the repository root is `$HOME` or `/`, or when a single pattern ignores everything (`*`, `/*`).
  - (b) Split instead of unit-ing an ignored directory that directly contains `.git`, either via `pinnedBelow` or a check on the child names already collected in `walkChildren`.
  - (c) Add a built-in never-candidate list for well-known secret and state names (`*.tfstate*`, `.env*`, `*.pem`, `*.key`, `id_*`), applied before the fallback.

### ⬜ 4. [Medium] Classification cost is dominated by glob matching: ≈33 µs per item inside a repository with a large `.gitignore` (Confirmed)
- **Status:** ⬜ Open: matching unchanged; `gitIgnored` still builds a matcher per item.
- **Where:** `gitignore.go:51-61`, `classify.go:349-367`, `classify.go:369-405`
- **Problem:** For every item outside a unit, `classify` runs `filepath.Match` against about 100 rules: around 55 absolute-path globs and around 20 file-name globs. It also calls `gitIgnored`, which builds a new `gitignore.NewMatcher`, calls `filepath.Rel` and `strings.Split`, and runs every pattern of every `.gitignore` on the path against every path component (go-git's `simpleNameMatch` loops over components). Measured with a throwaway test on Apple Silicon:
  - 1.1 M items (100 k dirs × 10 files), no repo: about 1.3 s of CPU in `classify`, about 1.2 s of it in `filepath.Match`.
  - The same tree inside a repo with a 300-line `.gitignore`: **37 s**, of which 28 s is in `gitIgnored`.

  The web UI runs `Analyze` again from scratch after every scan, rescan or tree generation change. It also *discards* a run that overlaps a deletion (`webui/cleanup.go:117-141`), so a slow classification may never finish while the user keeps deleting.
- **Why it matters:** gdu targets tens of millions of files. Minutes of background CPU after every change is a lot, and the category projections stay at 503 the whole time.
- **Suggestion:**
  - Pre-split the rules. Literal path rules (most of them) go into a `map[string]*Rule` looked up by exact path, `"/*"` rules into a map keyed by the parent path. Dir and File rules go into maps keyed by literal name or suffix (`*.gguf` → `.gguf`), with globs as the fallback.
  - Skip all path rules when the item is not under `home` and no user path rule exists.
  - Cache one `gitignore.Matcher` per pattern-stack change instead of one per item.
  - Consider splitting the walk across goroutines per top-level child; the walker state is per path.

### ⬜ 5. [Medium] `Forget` can re-walk huge subtrees synchronously while holding both the result write lock and the web UI cache mutex (Confirmed)
- **Status:** ⬜ Open: `Forget` still calls `reclassifyChildren` under `r.mu` and the web UI's `cleanup.mu`, now also under the tree read lock (#750).
- **Where:** `classify.go:163-177`, `classify.go:211-239`; caller `webui/cleanup.go:184-191`
- **Problem:** Removing any file whose name is a marker (`Makefile`, `package.json`, `requirements.txt`, `setup.cfg`, `*.cabal`, …), a `.gitignore` or a `.git` calls `reclassifyChildren(parent)`. That re-walks *the whole subtree of every sibling*, including the expensive gitignore matching from finding 4, and reads `.gitignore` files from disk. All of this happens under `r.mu.Lock()` and, in the web UI, under `ui.cleanup.mu`, inside the DELETE request. For example, deleting `Makefile` at the top of a big monorepo, or a stray `package.json` in `~`, blocks every `/nodes` request (`cleanupResult` takes `c.mu`) for the duration of a full re-walk.
- **Why it matters:** The UI freezes for seconds or minutes after a routine deletion.
- **Suggestion:** For a marker removal, classify again only the direct siblings whose classification can depend on that marker, i.e. siblings with a name matched by a `Dir` rule listing it. Walk into a sibling only if it stops being a unit. Keep the full re-walk for `.gitignore`/`.git`, and do it outside the lock: compute the new totals on a copy, then swap them in.

### ⬜ 6. [Medium] Browsed archives escape `File` rules, and their contents are classified (Confirmed from code)
- **Status:** ⬜ Open: `walk` does not treat archive dirs as leaves; `analyze.IsArchiveDir` now exists (#742) but cleanup does not use it.
- **Where:** `classify.go:376-379`, `classify.go:313-316`
- **Problem:** `File:` rules require `!it.IsDir()`. With archive browsing on, a `.zip` or `.tar.gz` in `~/Downloads` is a `ZipDirectory`/`TarDirectory` (a `Dir`), so it loses its `Installer` classification. The walk then descends into it, and entries inside can become candidates: a `node_modules` next to a `package.json` inside the archive, `*.gguf` files, git-ignored entries. `readGitignore` is even tried on synthetic in-archive paths. The web UI refuses to delete archive descendants, but the totals and the "By category" projection count space that deleting those entries would not free.
- **Suggestion:** In `walk`, treat archive roots as leaves: classify them with `File` rules against their name and do not descend. Expose an `analyze.IsArchiveDir(it)` helper so the check does not depend on type-name strings.

### ⬜ 7. [Low] `*.pth` matches Python path-configuration files (Confirmed)
- **Status:** ⬜ Open: `File: "*.pth"` rule unchanged, no hints.
- **Where:** `rules.go:165`
- **Problem:** `File: "*.pth"` is an ML-model rule, but every `site-packages` contains `.pth` files such as `distutils-precedence.pth`, `easy-install.pth` and `_virtualenv.pth`. Deleting them breaks the interpreter or the virtualenv. Reproduced: `/usr/lib/python3/site-packages/distutils-precedence.pth` → `ml-model/review`. None of the File ML rules has a hint either, so the UI explains nothing.
- **Suggestion:** Add a guard, e.g. a minimum size for File-model rules, or exclude parents named `site-packages`/`dist-packages`. Add hints such as "May be your own trained checkpoint; the only copy if not downloaded".

### ⬜ 8. [Low] Exclusions and path rules are matched lexically and fail silently (Confirmed)
- **Status:** ⬜ Open: `Exclude`/`Path`/`Under` and marker validation unchanged.
- **Where:** `classify.go:53-55`, `classify.go:436-443`, `rules.go:86-107`
- **Problem:**
  - `Exclude`, `Path` and `Under` are compared as strings. Relative entries (`work/foo`, `node_modules`), a mis-cased path on case-insensitive APFS/NTFS (`~/Work` vs `~/work`), and paths reached through a different spelling (a symlinked home, `/System/Volumes/Data/...`) never match, and nothing reports it.
  - Marker globs are not validated: a bad glob matches nothing.
  - With `home == ""` (`userHomeDir` failed), `~/x` turns into the relative path `x`.

  Excludes are the user's safety net, so failing silently here is the dangerous direction.
- **Suggestion:** In `NewClassifier`, reject `Exclude`/`Path`/`Under` that are not absolute after `~` expansion, and validate `Markers` with `filepath.Match`. Also reject `~/` entries when `home` is empty. Consider `filepath.EvalSymlinks` on the excludes, and compare case-insensitively on darwin/windows.

### ⬜ 9. [Low] `Forget` leaves entries for removed subtrees, which keeps deleted subtrees reachable (Confirmed)
- **Status:** ⬜ Open: `Forget` still uses the three `delete` calls instead of `r.clear(it)`.
- **Where:** `classify.go:168-171`
- **Problem:** "entries of its descendants are unreachable from now on and left in place". The map keys are `fs.Item` pointers, so every removed unit or split below `it` keeps its whole deleted subtree alive until the next generation change. For example, deleting `~/projects` with a thousand `node_modules` keeps all of them in memory.
- **Suggestion:** Replace the three `delete` calls with `r.clear(it)`. It already exists, only descends where there are entries, and the removed item still has its `Files`.

### 🟡 10. [Low] The locking contract of `Forget` is implicit (Suspected hazard)
- **Status:** 🟡 Partly, #750: per-directory locks are gone, `Forget` reads children without locking and documents that the caller holds the tree read lock (order: tree lock, then `r.mu`, ADR 0005), so the deadlock cycle cannot occur; the "call after detaching" precondition is still undocumented.
- **Where:** `classify.go:163-177`, `classify.go:217`, `classify.go:252`
- **Problem:** `Forget` takes `r.mu` (write) and then directory read locks (`GetFilesLocked`). Web handlers take directory read locks first (`collectUnits` iterating `GetFilesLocked`) and then `r.mu` (read) through `Match`/`Totals`. Because `sync.RWMutex` blocks new readers once a writer is waiting, any tree writer waiting on one of those directories (`subtractStats`, `updateStats`) closes a deadlock cycle. Today this is avoided only because `webui` serialises tree writers with `actionMu`.
  - The doc also does not say that `Forget` must be called *after* the item is detached from its parent. Otherwise `childNames` still contains the removed marker and nothing is reclassified; `TestForgetInsideMatchedDirectory` calls it before `RemoveFile`.
- **Suggestion:** Document both preconditions on `Forget`. Better, take a snapshot of the child lists before acquiring `r.mu`.

### ⬜ 11. [Nit] Scanned roots are given each other as siblings
- **Status:** ⬜ Open: `walkChildren` still passes `names` as siblings under the virtual root.
- **Where:** `classify.go:321-342`
- **Problem:** Under the virtual top-level directory, the `names` passed as siblings are the base names of unrelated scanned roots, so markers can "match" across them. For example, with `gdu ~/a/DerivedData ~/b/Foo.xcodeproj`, `DerivedData` becomes a safe build artifact.
- **Suggestion:** Pass `nil` siblings when `virtual` is true.

## Design suggestions

- ⬜ **Index the rules (M).** Split `rules` into exact-path, parent-path (`/*`), dir-name, file-suffix and glob buckets at `NewClassifier` time. This makes `classify` roughly O(1) per item and removes most of the cost in finding 4.
- ⬜ **Fixed-size totals (S/M).** `Totals` is a `map[Category]Amount` for every directory that holds candidates, plus a fresh copy on every `addToAncestors` step. A `[numCategories]Amount` array (112 B, no hashing) is cheaper on whole-disk scans where `__pycache__` appears everywhere. Convert it to a map only at the JSON boundary.
- ⬜ **Make the safety-relevant data immutable (S).** `DefaultRules` and `Categories` are exported mutable slices. `NewClassifier` copies `DefaultRules`, but any importer can change them. Expose `DefaultRules()` that returns a copy.
- ⬜ **go-git dependency (S).** Only `plumbing/format/gitignore` is used, but it brings go-git into `go.mod`. A roughly 150-line gitignore matcher, or a narrower module, would cut binary size and let you add the fast paths above.
- ⬜ **Separate "regenerable" from "ignored" (M).** The git-ignored category mixes "not committed" with "safe to delete". Using it only to raise confidence for real artifact rules (as `safeWhenIgnored` already does), and showing the fallback category only for directories above a size threshold, would cut both noise and risk.

## Test gaps

- ⬜ Pin data-safety false positives as tests: `~/.cache/lm-studio/conversations`, `site-packages/*.pth`, `.env`/`*.tfstate` under a repo, a repo in `$HOME` with `*` ignored, and an ignored directory containing a nested `.git`.
- ⬜ A user rule with `confidence: review` on a parent of a default path rule (finding 2).
- ⬜ Archive roots (`ZipDir`/`TarDir`) in `~/Downloads`: still `Installer`, not descended into.
- ⬜ A rule validation table for relative `Exclude`/`Path`/`Under`, bad marker globs, and an empty `home`.
- ⬜ A benchmark (`BenchmarkAnalyze`) over a synthetic 1 M-item tree with and without a repo, so regressions in finding 4 are visible.
- ⬜ `Forget` on a split directory itself, and on the scanned root's direct child under the virtual root.
