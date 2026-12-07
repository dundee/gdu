# Tooling, CI, release & docs review

> **Remaining on main (2026-12-02):** 🟡 6 partly fixed · ⬜ 9 open. Fixed findings are removed; the others keep their numbers, which other files refer to. A 🟡 status line says what remains.

## Findings

### ⬜ 2. [High] Self-update verifies a checksum from the same release, so the existing GPG signature protects nothing (Confirmed)
- **Status:** ⬜ Open: `internal/selfupdate/selfupdate.go` still trusts `sha256sums.txt` from the same release; nothing verifies `sha256sums.txt.asc`.
- **Where:** `pkg/selfupdate/selfupdate.go:179-208` (downloads `sha256sums.txt` from the release it is updating to). The signature is produced at `release.yml:37` and `Makefile:193`.
- **Problem:** The checksum file and the archive come from the same GitHub release, so the check only catches transport corruption. It does not prove the binary is authentic. `sha256sums.txt.asc` is uploaded on every release, but no verifier ever reads it.
- **Why it matters:** Anyone who can write release assets can replace both the archive and its checksum. That includes a compromised maintainer token, or any workflow token with `contents: write` (see finding 3: no permissions blocks, tag-pinned third-party actions). All self-updating installs then run the attacker's binary on their next `--self-update`, often under `sudo`, as the README recommends.
- **Suggestion:** Sign `sha256sums.txt` with an Ed25519 key (minisign/signify format). Embed the public key in `pkg/selfupdate` and verify with stdlib `crypto/ed25519` before trusting any checksum. This adds no new dependency. If you keep GPG, verify the `.asc` with `github.com/ProtonMail/go-crypto`. Either way, `actions/attest-build-provenance` lets users run `gh attestation verify`.

### 🟡 4. [Medium] Release binaries are built with inconsistent flags: only linux/amd64 gets `-trimpath` and PGO (Confirmed)
- **Status:** 🟡 Partly fixed in #767: `build-all` uses `-trimpath` and `-pgo=default.pgo` for every target, so every release binary gets PGO and no build-machine paths remain. The profile stays at the root: in `cmd/gdu`, `-pgo=auto` applies it to `cmd/gdu`'s test only, and a coverage build of `./...` then fails with "fingerprint mismatch" (cmd/go bug). The RPM spec, Docker and `go install` still build without it. Still open: `build.User`/`build.Time` keep releases non-reproducible; the local `make release` path is still documented.
- **Where:** `Makefile:56-85`. `GOFLAGS` is only passed on lines 75-76. gox and the other `go build` calls get no `GOFLAGS`.
- **Problem:** `go version -m` on the local `dist/` shows that `gdu_linux_amd64` and `_static` have `-trimpath=true -pgo=default.pgo`. `gdu_darwin_arm64`, `gdu_windows_amd64.exe`, `gdu_linux_armv7l` and `gdu_freebsd_amd64` have neither. `strings dist/gdu_darwin_arm64` shows `/Users/danielmilde/.asdf/installs/golang/1.27.3/...`. All binaries also embed `build.User` (`id -u -n`) and `build.Time` (`date`), so no release is reproducible. `docs/run-books.md` documents two release paths: local `make` + `make release`, or CI. The local `dist/` binaries were built from a dirty tree (`vcs.modified=true`) and carry the developer's paths and username.
- **Why it matters:**
  - About 28 of 30 published binaries miss the PGO speedup the project optimizes for.
  - Build-host paths and usernames leak into published binaries.
  - Nobody can check that a release binary matches its tag, which matters even more now that binaries replace themselves.
- **Suggestion:**
  - Apply `-trimpath` (and PGO, see finding 5) to every target. The simplest route: move the profile to `cmd/gdu/default.pgo` so `-pgo=auto` (the default since Go 1.21) picks it up for every build, including gox, snap, the RPM spec and `go install`.
  - Drop `build.User`/`build.Time`, or derive them from `SOURCE_DATE_EPOCH` or `vcs.time` in `debug.ReadBuildInfo`.
  - Remove the local `make release` path from the run-book so CI is the only producer of release artifacts.

### ⬜ 5. [Medium] `default.pgo` is stale and does not cover the default non-interactive analyzer (Confirmed)
- **Status:** ⬜ Open: `default.pgo` last changed in `ad3cd17`; `make pgo` still merges.
- **Where:** `default.pgo`, last changed in `ad3cd17` (2024-02-12). `Makefile:118-121`.
- **Problem:**
  - The profile header says it was recorded 2024-02-12, as a 60 s TUI scan (`tui.(*UI).AnalyzePath`, `ParallelAnalyzer.processDir` at 71% cumulative).
  - Since then there have been 78 commits to `pkg/analyze`, 34 of them to the hot files (`parallel.go`, `file.go`, `dir_linux-openbsd.go`).
  - `ParallelAnalyzer.updateProgress` no longer exists.
  - The hottest node, `runtime/internal/syscall.Syscall6` (40% flat), was moved to `internal/runtime/syscall` in Go 1.23, so it can no longer match.
  - The profile has **no** samples for `TopDirAnalyzer`, which non-interactive mode uses by default (`stdout/stdout.go:68`) and which `gdu -npc` in `docs/benchmarks` measures. The same goes for the SQLite and stored analyzers.
  - With `-d=pgodebug=1`, the compiler still finds a few hot callsites (`processDir`, `alreadyCounted`, `setDirPlatformSpecificAttrs`), so the profile is only partly effective.
  - `make pgo` *merges* new samples into the old profile, so stale samples never go away.
- **Why it matters:** PGO is part of the documented performance story, but it only applies to an interactive Linux code path from 2024.
- **Suggestion:** Regenerate the profile, replacing rather than merging. Use a scripted workload that covers `gdu -npc` (TopDir) and the TUI parallel scan, for example `go test -run=^$ -bench=. -cpuprofile` over a large synthetic tree plus a real scan. Add a run-book step to refresh it each minor release.

### 🟡 6. [Medium] Man page drift: committed `gdu.1` lacks `--self-update`, and both man sources call the web UI "read-only" (Confirmed)
- **Status:** 🟡 Partly fixed in #762: `gdu.1` regenerated from `gdu.1.md`, `--self-update` included. Still open: "read-only" for the web UI, `gdu.1.tgz` tracked, no CI check that `gdu.1` matches its source.
- **Where:** `gdu.1` (flag set compared with `gdu.1.md`: only `--self-update` is missing), `gdu.1.md` (`--web`: "serves a read-only browser interface"), `gdu.spec:42` (installs the committed `gdu.1`), `Makefile:87-94`.
- **Problem:**
  - `a7b3243` updated `gdu.1.md` without regenerating `gdu.1`.
  - The RPM spec installs the committed `gdu.1` from the GitHub tag archive.
  - The release job only rebuilds `gdu.1` if make sees `gdu.1.md` as newer (mtime after checkout), so the shipped man page can be stale.
  - The "read-only" wording contradicts `README.md:211-226`, `configuration.md:118-125` and `webui/server.go:73` (`DELETE /api/v1/nodes`).
  - `gdu.1.tgz` at the repo root is a tracked copy of an older `gdu.1`. Nothing references it (`make man` writes to `dist/`).
- **Why it matters:** A user who trusts the man page may think `--web` is safe to expose or to use for browsing only, but it can permanently delete files.
- **Suggestion:**
  - Fix the `--web` wording. Mention deletion and trash, and point to `--no-delete`.
  - Add a CI step that runs `make gdu.1` (with pandoc) and `git diff --exit-code gdu.1`, the same pattern `webui.yml` uses. Alternatively generate the OPTIONS section from cobra (`github.com/spf13/cobra/doc.GenMan`) so flags can't drift.
  - `git rm gdu.1.tgz`.

### 🟡 8. [Medium] Docker image: amd64 only, blank version on main builds, `.git` in build context
- **Status:** 🟡 Partly fixed: (a) Dependabot now tracks the `docker` ecosystem and moved the builder to `golang:1.27.4` (#781). Still open: no `platforms:`, no `VERSION` build arg, no `.dockerignore`, README example unchanged.
- **Where:** `Dockerfile:1-9`, `docker.yml:36-42`, `README.md:39`.
- **Problem:**
  - (b) Confirmed: no `platforms:` is set, so only amd64 is published.
  - (c) Suspected: `make build-static` gets `VERSION` from `git describe --tags` inside the container. On `main` pushes, `actions/checkout` does a shallow clone without tags, so `VERSION` is empty and `-X build.Version=` overrides the `"development"` default with `""`.
  - (d) There is no `.dockerignore`, so `COPY . .` sends `.git`, `dist/`, `webui/frontend/node_modules` and any local `*.badger` into the build context.
  - (e) The README suggests `--privileged --volume /:/mnt/root`, a read-write mount of the whole host, with deletion enabled.
- **Suggestion:**
  - Pass `VERSION` as a build arg from `docker/metadata-action` and add a `.dockerignore` that excludes `.git`, `dist`, `node_modules`, `*.badger`, `*.sqlite`.
  - Set `platforms: linux/amd64,linux/arm64` (needs `setup-qemu`/`setup-buildx`), plus `provenance: mode=max` and `sbom: true`.
  - Change the README example to `--volume /:/mnt/root:ro` and drop `--privileged` unless it is needed.

### 🟡 9. [Medium] CI never builds or tests Windows/BSD/32-bit, and `CONTRIBUTING.md` overstates race coverage (Confirmed)
- **Status:** 🟡 Partly: the `CONTRIBUTING.md` layout section now covers `pkg/` and `internal/` (#752, still no `build/`); tests still run on ubuntu/macOS only (a cross-compile job comes with #755), lint only on linux, and "with the race detector" (`CONTRIBUTING.md:56-57`) still overstates.
- **Where:** `test.yml:25-46`, `CONTRIBUTING.md:22-23,51-52`.
- **Problem:**
  - Tests run on ubuntu (1.26 and 1.27) and macOS (1.27) only.
  - The repo has 7 `*_windows*.go` files, 2 Windows test files, and 24 files with `windows` build constraints, none of which CI ever compiles.
  - Cross-builds for Windows, BSD, Android and 32-bit ARM happen for the first time in `release.yml` *after* a tag is pushed.
  - `-race` only runs in the `coverage` job (ubuntu, 1.27). `CONTRIBUTING.md:51` says the full suite runs "with the race detector".
  - golangci-lint only runs with `GOOS=linux`, so darwin and windows files are never linted.
  - The project layout section (`CONTRIBUTING.md:22`) omits `pkg/selfupdate`, `internal/` and `build/`.
- **Suggestion:**
  - Add `windows-latest` to the test matrix.
  - Run golangci-lint with `GOOS=windows` and `GOOS=darwin`.
  - Correct the CONTRIBUTING text.

### 🟡 10. [Low] gox (archived, unpinned) silently skips modern platforms (Confirmed)
- **Status:** 🟡 #755 fixes the build constraint (netbsd/arm64 and openbsd/arm, ppc64 and riscv64 build again) and adds a CI job building every released target. gox is still used, so releases still miss linux/riscv64, linux/loong64 and others.
- **Where:** `Makefile:59-73`, `release.yml:20`, `Makefile:200`.
- **Problem:** gox uses a hardcoded platform table. The local `dist/` from `make build-all` has no `linux/riscv64`, `linux/loong64`, `freebsd/arm64` or `openbsd/arm64`, though all of them compile (verified with `go build`). `netbsd/arm64` and `freebsd/riscv64` **do not compile**: `pkg/analyze/sqlite_modernc.go`'s build constraint lists targets that `modernc.org/sqlite` doesn't support (see [05-pkg-analyze-storage.md](05-pkg-analyze-storage.md); re-verified by the lead reviewer). The cross-compile CI job suggested above would have caught this. The snap builds riscv64, but GitHub releases don't. gox also produces `gdu_linux_arm`, a duplicate of the explicit `armv7l` build. Asset names are a contract with `pkg/selfupdate/asset.go:36-48`, and no test enforces it.
- **Suggestion:** Replace gox with an explicit platform list in the Makefile (`go tool dist list` filtered) or with GoReleaser, which also produces checksums, an SBOM and signatures. Keep one list of asset names and test `assetName` against it.

### ⬜ 11. [Low] Snap is probably missing plugs for `--web` (Suspected)
- **Status:** ⬜ Open: `snapcraft.yaml` still plugs only `mount-observe` and `system-backup`.
- **Where:** `snapcraft.yaml:31-35`.
- **Problem:** The strictly confined app only plugs `mount-observe` and `system-backup`. Since 5.37 (`--web`), gdu binds a TCP listener and may launch a browser. Under strict confinement that needs the `network-bind` plug (and `desktop` or `xdg-open` for `--web-open`). Not tested in a snap environment.
- **Suggestion:** Add `network-bind` (and `desktop`), or document that `--web` is unsupported in the snap. Also make the snap version consistent with the Makefile: `git describe` here vs `git describe --tags` there.

### ⬜ 12. [Low] RPM spec, tito metadata and INSTALL targets are stale (Confirmed)
- **Status:** ⬜ Open: `gdu.spec` still `5.37.0` with `GOINSECURE` and man page `0755`; `.tito` still `5.25.0-1`; `INSTALL.md` still lists the EOL COPR targets (#778 only fixed the dead link).
- **Where:** `gdu.spec:2,26,42`, `.tito/packages/gdu`, `INSTALL.md:15,90-154`.
- **Problem:**
  - `gdu.spec` is at `5.37.0` (its import paths were moved to `v6` in #774) while `v5.39.0` is tagged and the module is now v6.
  - `.tito/packages/gdu` says `5.25.0-1`.
  - `export GOINSECURE=go.opencensus.io` is a leftover. opencensus is no longer in the module graph, and the variable turns off checksum-DB and TLS checks for that path.
  - The man page is installed with mode `0755`.
  - The spec builds without PGO and has an empty `%check`.
  - `INSTALL.md` lists COPR repos for EPEL 7 and Fedora 38/39, all end-of-life, and they are unlikely to build with the `go 1.26` minimum (Fedora's `GOTOOLCHAIN=local`; suspected).
  - The Debian link points to `bullseye`.
- **Suggestion:** Bump the spec as a release step (or generate it from the tag), delete `GOINSECURE`, use `install -Dpm 0644` for the man page, prune the EOL COPR sections, and either delete `.tito` or keep it updated.

### 🟡 13. [Low] Dependency hygiene: unmaintained or duplicate modules and heavy optional backends (Confirmed)
- **Status:** 🟡 Partly fixed in #764: `github.com/pkg/errors` and `logrus` are gone (`fmt.Errorf` with `%w`, `log/slog`). Still open: `gopkg.in/yaml.v3`, go-git for the gitignore parser, the size of the optional backends.
- **Where:** `go.mod`.
- **Problem:**
  - `gopkg.in/yaml.v3` (archived upstream) is imported only in `cmd/gdu/main.go:17`. `go.yaml.in/yaml/v3`, the maintained drop-in, is already in the graph via testify, though only in tests.
  - `github.com/pkg/errors` (archived) is used in 4 files, only for `errors.Wrap` (`pkg/analyze/sqlite.go`, `storage.go`, `tui/show_file.go`, `tui/clipboard.go`).
  - `logrus` (maintenance mode) appears in 18 files, but the code only calls `Print`/`Printf`/`Errorf`/`SetOutput`.
  - `go-git/go-git/v5` is used only for `plumbing/format/gitignore` in `pkg/cleanup/gitignore.go`. It pulls in 6 modules (go-billy, gcfg, warnings.v0, x/net, jbenet/go-context) and attracts frequent advisories.
  - SQLite (~3.9 MB measured) and Badger (~2.5–3 MB estimated) make up roughly a quarter of the binary, though most users use neither.
  - `fynelabs/selfupdate` does not compile on aix (`osext.executable` is undefined). That doesn't affect current release targets.
- **Suggestion:**
  - Switch to `go.yaml.in/yaml/v3`.
  - Replace `errors.Wrap` with `fmt.Errorf("...: %w", err)`.
  - Move to `log/slog` or stdlib `log`.
  - Consider vendoring a small gitignore matcher.
  - Add a `depguard` rule so these packages can't come back.
  - See Design suggestions for build tags.

### ⬜ 14. [Low] Undocumented config surface (Confirmed)
- **Status:** ⬜ Open: `configuration.md` still has none of the 14 keys nor `/etc/gdu.yaml`/`~/.config/gdu/gdu.yaml`.
- **Where:** `configuration.md`, `gdu.1.md`, `README.md:360`. Code: `cmd/gdu/main.go:147-174,216-230`.
- **Problem:**
  - The system-wide `/etc/gdu.yaml` (loaded first, `main.go:147`) is documented nowhere except the `gdu.spec` changelog.
  - `configuration.md` has no entry for these 14 YAML keys, all defined in code: `archive-browsing`, `collapse-path`, `db`, `exclude-type`, `max-age`, `min-age`, `no-unicode`, `output-attrs`, `show-annexed-size`, `style.progress-modal.show-disk-progress-bar`, `show-in-kib`, `show-mtime`, `since`, `until`.
  - `configuration.md:11` says `--write-config` writes `$HOME/.gdu.yaml`, but it writes `~/.config/gdu/gdu.yaml` when that file exists (`main.go:223-226`).
  - The man page's `--config-file` default (`$HOME/.gdu.yaml`) has the same omission.
- **Suggestion:** Add a "Config file locations and precedence" section (system → user → `--config-file` → flags), document the missing keys, and consider a test that walks the `yaml:` tags of `app.Flags` and checks `configuration.md`.

### ⬜ 15. [Low] Makefile and .gitignore hygiene (Confirmed)
- **Status:** ⬜ Open: `clean` still runs `go mod tidy`; `.PHONY` still lists `dev-build`; `.gitignore` only had `tui/test_dir` renamed (#752).
- **Where:** `Makefile:29-34,84-85,181-186,203`, `.gitignore`.
- **Problem:**
  - `clean` runs `go mod tidy`, and `release.yml:30` calls `make clean`, so a release can be built from a tree that no longer matches the tag.
  - `build-all` re-tars its own outputs if run twice: the local `dist/` contains `*.tgz.tgz` and `*.exe.zip.zip`, and `make release` would upload `./dist/*`.
  - `.PHONY` lists a non-existent `dev-build` and leaves out `vendor`/`tarball`. Because `vendor` depends only on `go.mod go.sum`, an existing `vendor/` dir can make the source tarball stale.
  - `.gitignore` doesn't cover files the Makefile creates: `cpu.pprof`, `merged.pprof`, `trace.out`, `gdu.1.date.md`, `tmp.badger`/`tmp.db` (benchmark targets).
  - `-extldflags '-static'` does nothing with `CGO_ENABLED=0`.
- **Suggestion:** Remove `go mod tidy` from `clean`. Add a separate `tidy` target and a CI check with `go mod tidy -diff`. Use `for f in $(ls gdu_* | grep -v '\.\(tgz\|zip\)$')`, fix `.PHONY`, and extend `.gitignore`.

### ⬜ 16. [Low] CodeQL scans only Go (Confirmed)
- **Status:** ⬜ Open: `codeql-analysis.yml:31` still `language: [ 'go' ]`.
- **Where:** `codeql-analysis.yml:31`.
- **Problem:** The React/TypeScript web UI talks to an HTTP API that can delete files, but it is not analyzed.
- **Suggestion:** Set `language: ['go', 'javascript-typescript']` and add an explicit `permissions: security-events: write`.

### ⬜ 17. [Nit] Stray tracked and remote artifacts (Confirmed)
- **Status:** ⬜ Open: `.opencode/package-lock.json` and `gdu.1.tgz` still tracked; remote tag `untagged-5645a685f1f539d60629` still exists.
- `.opencode/package-lock.json` is tracked (added in #617) even though `.opencode/.gitignore` ignores it. Untrack it.
- `gdu.1.tgz` (see finding 6).
- Remote tag `untagged-5645a685f1f539d60629` (left by a draft release) points at the same commit as `v5.39.0`. `git describe --tags` prefers the annotated tag today, but a stray lightweight tag is a trap for `VERSION` and therefore for self-update version parsing. Delete it with `git push origin :refs/tags/untagged-…`.

### ⬜ 18. [Nit] `.golangci.yml` carries template leftovers and leaves out gosec
- **Status:** ⬜ Open: `.golangci.yml` still has `dupl` settings, `gosec`/`.resolvers.go`/`///Block` leftovers, gosec not enabled.
- **Where:** `.golangci.yml:29-30,94,98,100-103,112-116`.
- **Problem:**
  - It sets `dupl` settings, but `dupl` is not enabled.
  - Exclusions name `gochecknoglobals` and `gosec`, but neither is enabled.
  - It has a gqlgen `.resolvers.go` rule and a `///Block` comment, neither of which applies to this repo.
  - `funlen.lines: 500` effectively turns off the line limit.
  - gosec is the most relevant missing linter given the code's surface: `exec` of a user shell or trash command, `os.RemoveAll`, an HTTP server, self-replacing binaries.
- **Suggestion:** Delete the dead rules. Enable `gosec` (initially with per-rule excludes) and `depguard` (finding 13).

## Design suggestions

- ⬜ **Single release pipeline with GoReleaser or a declarative Makefile list (M).** One platform list, uniform `-trimpath`/PGO/ldflags, checksums, SBOM (syft), `actions/attest-build-provenance`, and optionally cosign keyless signatures. Removes gox, the duplicated `shasums` logic in `release.yml:35-37` vs `Makefile:191-193`, and the local `make release` path. Export the asset-name list for a `pkg/selfupdate` test.
- ⬜ **Signed checksum manifest verified by self-update (S–M).** Ed25519 via stdlib keeps the binary small (finding 2). Record the key rotation procedure in `docs/run-books.md`.
- ⬜ **Generate docs from cobra (M).** `cobra/doc` can generate the man page OPTIONS section and the README usage block, or at least a `go test` in `cmd/gdu` that fails when a flag is missing from `gdu.1.md` or README, or when a YAML key is missing from `configuration.md`. Most of the drift above (findings 1, 6, 14) is the kind a mechanical check catches.
- ⬜ **Optional storage backends via build tags (M).** `-tags nosqlite` / `-tags nobadger` would save about 3.9 MB / about 2.5–3 MB for size-sensitive packagers (embedded, Android, Docker). `pkg/analyze/sqlite_other.go` already shows the pattern; it only needs a tag-based variant next to the GOOS/GOARCH-based one.
- ⬜ **Restrict release secrets to an environment (S).** A `release` GitHub Environment with a tag-pattern rule for `PRIVATE_GPG_KEY`/`GPG_PASSPHRASE`/`WINGET_TOKEN` keeps workflow edits on other branches away from the secrets.

## Test gaps

- ⬜ **Docs drift test** (`cmd/gdu/main_test.go`): iterate `rootCmd.Flags()` and assert each `--name` appears in `gdu.1.md`, `README.md` and the committed `gdu.1`. Iterate the `yaml:` tags of `app.Flags` and assert each appears in `configuration.md`.
- ⬜ **Asset-name contract test:** assert `selfupdate.assetName` for every published GOOS/GOARCH/GOARM combination matches the names `make build-all` produces. A shared list is needed first (see Design suggestions).
- ⬜ **CI cross-compile/vet** for windows, BSDs, plan9, android and 386/arm. Today Windows-only tests (`pkg/analyze/dir_windows_test.go`, `pkg/remove/trash_command_windows_test.go`) never run.
- ⬜ **`go mod tidy -diff`** as a CI step (`govulncheck` runs since #767).
- ⬜ **Man page regeneration check** in CI, mirroring the `webui/dist` check.
