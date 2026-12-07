# `pkg/selfupdate` review

> **Remaining on main (2026-12-02):** 🟡 0 partly fixed · ⬜ 9 open. Fixed findings are removed; the others keep their numbers, which other files refer to. A 🟡 status line says what remains.

## Findings

### ⬜ 1. [High] No authenticity check: the binary is trusted if it matches a checksum from the same release (Confirmed; acknowledged in ADR 0004)
- **Status:** ⬜ Open: still only checked against `sha256sums.txt` from the same release; no signature verification.
- **Where:** `selfupdate.go:177-209`; `Makefile:191-193`; `.github/workflows/release.yml:21-37`
- **Problem:** `sha256sums.txt` and the archive come from the same release, so the checksum only detects corruption. Anyone who can upload or replace release assets (a stolen maintainer token, a compromised workflow or action, a malicious collaborator) can ship a binary that every `gdu --self-update` installs. The ADR recommends `sudo gdu --self-update`, so that binary would then run as root. The release workflow *already* produces `sha256sums.txt.asc`, but it is never checked.
- **Why it matters:** Self-update turns a one-time manual download into a standing remote-code-execution channel. It is the only network-facing code that replaces an executable.
- **Suggestion** (finishes ADR 0004's "not checked yet" without reversing it):
  - *Cheapest and stdlib-only.* Sign `sha256sums.txt` with an Ed25519 key (minisign or `signify` format, or a raw 64-byte `sha256sums.txt.sig`). Embed one or more public keys in `pkg/selfupdate`, and verify with `crypto/ed25519` before trusting `expectedChecksum`. fynelabs also supports `Options{PublicKey: ed25519.PublicKey, Signature: ...}` natively if you prefer to sign the binary.
  - *Reuse the existing GPG key.* Verify `sha256sums.txt.asc` with `github.com/ProtonMail/go-crypto/openpgp`. This costs a new dependency.
  - Note: today the GPG private key and passphrase are GitHub Actions secrets, available to the same workflow that uploads assets. To protect against a compromised workflow, the signing key must live outside it. The alternative is Sigstore/GitHub artifact attestations verified against the workflow identity, which needs heavier dependencies.
  - Also pin `gox` (`go install github.com/mitchellh/gox@latest`, `release.yml:20`) and the third-party actions to versions or SHAs. They run in the job that holds the signing key.

### ⬜ 2. [Medium] Nothing checks that the new binary runs, and there is no rollback after a "successful" swap (Confirmed)
- **Status:** ⬜ Open: no `OldSavePath` and no `--version` check after `Apply`.
- **Where:** `selfupdate.go:211-231`; `fynelabs/selfupdate@v0.2.1/apply.go:110-176`
- **Problem:**
  - Once both renames succeed, `.gdu.old` is deleted (or hidden on Windows) and the update counts as done.
  - The installed binary is never executed before then. A wrong asset choice (a future Makefile change, Rosetta, a GOARM edge case) leaves a binary that cannot run, and so does a short write.
  - fynelabs ignores the errors from `fp.Sync()` and `fp.Close()` (`apply.go:123-126`), so a deferred write error on network filesystems goes unnoticed.
  - On Unix, `Restart` then `exec`s the broken file. The user is left with no working `gdu` and has to reinstall by hand.
- **Suggestion:** Pass `OldSavePath` so the old binary is kept. After `Apply`, run `ExecPath --version` with a short timeout and check that its output contains `rel.TagName`. On failure, rename the old file back. Delete `OldSavePath` only after the check passes.

### ⬜ 3. [Medium] Managed-install detection: a substring false positive and missing locations (Confirmed / Suspected)
- **Status:** ⬜ Open: `managed.go` still has the bare `"conda"` substring and no new locations.
- **Where:** `managed.go:11-28`
- **Problem:**
  - (a) `"conda"` has no path separators, so `/home/u/secondary/bin/gdu` and `/opt/condado/gdu` are refused with "installed by a package manager" (Confirmed: `strings.Contains("…/secondary/…", "conda")`). The message is misleading.
  - (b) Several tools install the *unchanged release binary* and are missing from the list (Suspected, based on their documented layouts):
    - eget/ubi/stew/`bin` (marcosnils): user-chosen directories, cannot be detected by path;
    - webi: `~/.local/opt/`;
    - pkgx: `~/.pkgx/`;
    - proto: `~/.proto/tools/`;
    - zinit: `~/.local/share/zinit/`;
    - AUR `-bin`-style packages, which put the release binary in `/usr/bin`, a location the ADR deliberately allows.

    Updating such an install silently de-syncs the package database. The ADR treats this list as only a second line of defence, but for these tools it is the *only* line.
- **Suggestion:** Anchor every entry as a path segment: `"/conda/"`, `"/miniconda3/"`, `"/anaconda3/"`, `"/miniforge3/"`, `"/mambaforge/"`, `"/envs/"`. Add `"/.local/opt/"`, `"/.pkgx/"`, `"/.proto/"` and `"/zinit/"`. For `/usr/...`, add a best-effort ownership query before replacing: `dpkg -S`, `rpm -qf`, `pacman -Qo`, `apk info --who-owns`. Refuse if the file is owned by a package. Add negative tests for paths that merely contain these substrings.

### ⬜ 4. [Low] The swap is not atomic on Unix, and the temporary file is handled loosely (Confirmed; library behaviour)
- **Status:** ⬜ Open: still uses fynelabs `Apply` with its two-rename swap.
- **Where:** `selfupdate.go:217-220` → `fynelabs/selfupdate@v0.2.1/apply.go:110-149`
- **Problem:**
  - fynelabs renames `target → .gdu.old` and then `.gdu.new → target`. Between the two renames *no file exists at the target*, so a concurrently started `gdu` (or a cron job) fails with ENOENT. ADR 0004 says "swapped atomically", which is not quite true.
  - `.gdu.new` has a predictable name and is opened with `O_CREATE|O_WRONLY|O_TRUNC`, without `O_EXCL` or `O_NOFOLLOW`. In a directory that other users can write to (a group-shared `bin`), a pre-planted symlink makes a `sudo gdu --self-update` truncate and overwrite an arbitrary file.
  - It is left behind on a copy error.
  - Two concurrent updates share the same `.new` and `.old` names.
  - The directory is not fsynced after the renames.
- **Suggestion:** On Unix, write the binary yourself with `os.CreateTemp(dir, ".gdu-update-*")` (which is O_EXCL), then `Chmod`, `Sync`, `Close` with error checks, and `os.Rename(tmp, target)` directly, which is atomic. Fsync the directory. Keep fynelabs only for Windows. Alternatively, refuse to update when the directory is group- or world-writable without the sticky bit. Correct the ADR's wording either way.

### ⬜ 5. [Low] HTTPS and hosts are not enforced; the shared default client has no transport timeouts (Confirmed)
- **Status:** ⬜ Open: still `http.DefaultClient` (internal/selfupdate/selfupdate.go:74), no scheme/host check.
- **Where:** `selfupdate.go:74`, `selfupdate.go:150-153`, `selfupdate.go:233-260`
- **Problem:** `browser_download_url` is used as returned, and `http.DefaultClient` follows redirects to any scheme, including `https → http`. GitHub never does this today. But if any hop ever went to plain HTTP, an on-path attacker could replace *both* `sha256sums.txt` and the archive, since they are checked only against each other. `http.DefaultClient` is also process-global state, and it has no `TLSHandshakeTimeout` or `ResponseHeaderTimeout`, so a stalled connection takes the full 5-minute context before failing.
- **Suggestion:** Use a dedicated `&http.Client{Transport: …timeouts…, CheckRedirect: …}` that rejects non-`https` URLs and limits hosts to `github.com`, `api.github.com`, `objects.githubusercontent.com` and `release-assets.githubusercontent.com`. Validate asset URLs before requesting them.

### ⬜ 6. [Low] GitHub API failures are opaque, and "latest" may be older than the running version (Confirmed)
- **Status:** ⬜ Open: API errors unchanged; `selfupdate.Run` (moved from the app in #752) still prints "is the latest version"; no major-version guard. This now matters: the module is v6 (#774), so once v6 is released and marked latest, every v5 install's `--self-update` jumps to v6 with its breaking changes (refused old databases, changed flags and export). A guard added now only protects v6 → v7; for v5 users, warn in the v6 release notes or release a last v5 that stays within v5.
- **Where:** `selfupdate.go:164-175`, `selfupdate.go:249-251`, `selfupdate.go:101-104`; boundary: `cmd/gdu/app/selfupdate.go:48-49`
- **Problem:**
  - Unauthenticated API calls are limited to 60 per hour per IP, a limit shared behind NATs and in CI. When it is hit, the user sees `GET …/releases/latest: 403 Forbidden`; the JSON `message` and the `X-RateLimit-*` headers are discarded. `GITHUB_TOKEN` is not supported.
  - `/releases/latest` is whichever release the maintainer marked "latest". After a backport (say v5.38.1 published after v5.39.0), `latest` is older than the current version. The app layer then prints "gdu v5.39.0 is the latest version", which is wrong, though harmless.
  - Nothing stops an update across major versions (v5 → v6). With arguments present, the new major is then exec'd with the user's v5 flags.
- **Suggestion:**
  - Include the API `message` in the error and add a hint on 403/429 when `X-RateLimit-Remaining: 0`. Send `Authorization: Bearer $GITHUB_TOKEN` when the variable is set.
  - Report "latest release vX is not newer than vY" separately from "up to date".
  - Either stay within the current major version, or update across majors only when `--self-update` is the only argument.

### ⬜ 7. [Low] Running under `sudo` changes the binary's owner (Confirmed)
- **Status:** ⬜ Open: no `Chown` after the swap.
- **Where:** `selfupdate.go:211-220`
- **Problem:** Only the permission bits are kept (`info.Mode().Perm()`). If a user runs `sudo gdu --self-update` on a binary in their own `~/bin`, the result is a root-owned file. Any setgid bit or file capability on the binary (`setcap cap_dac_read_search+ep`, which some users add so gdu can read every directory) is also lost.
- **Suggestion:** When `os.Geteuid() == 0`, `Chown` the new file to the old file's uid/gid. Mention lost capabilities in the success message if `getxattr security.capability` was set.

### ⬜ 8. [Nit] Windows details
- **Status:** ⬜ Open: Windows `.old` cleanup and "sudo" message unchanged.
- **Where:** `restart_windows.go:13-31`, `selfupdate.go:139`
- **Problem:**
  - After a successful update, the hidden `.gdu.exe.old` stays next to the binary until the next update.
  - The permission error says "re-run … (e.g. sudo)"; on Windows that should read "run as Administrator".
  - `Restart` calls `os.Exit` from library code. That is acceptable at this call site (nothing is deferred yet), but it should be documented on the exported function.
- **Suggestion:** Try to remove the stale `.old` file at the start of `Update`, and make the error message depend on the OS.

### ⬜ 9. [Nit] Size limits are far above reality and the binary is held in memory three times
- **Status:** ⬜ Open: limits still 200 MB / 500 MB.
- **Where:** `selfupdate.go:32-35`, `asset.go:17`
- **Problem:** Release archives are about 10 MB, yet the limits are 200 MB for the archive and 500 MB for the extracted binary. fynelabs also `ReadAll`s the update into memory again. On a small ARM board, a hostile or broken release could use around 1 GB of RAM before failing.
- **Suggestion:** Lower the limits to something like 64 MB for the archive and 128 MB for the binary.

## Design suggestions

- ⬜ **Pin asset naming with a test (S).** `assetName` copies the Makefile's naming by hand. Its `pie` detection works only because `Makefile:75` overwrites gox's `gdu_linux_amd64` with a PIE build. Add a test that parses the `-o dist/...` and gox `-output` targets from the Makefile and checks that `assetName` gives each one. Alternatively, have `build-all` write a manifest (`assets.json`) into the release and let the updater choose from it.
- ⬜ **Avoid the API (S/M).** `https://github.com/dundee/gdu/releases/latest/download/<asset>` plus the redirect's `Location` (which gives the tag) needs no API call and no rate limit. You would lose asset listing, but you can still fetch `sha256sums.txt` and the signature the same way.
- ⬜ **Verification as a separate step (S).** Expose `verify(sums, sig, archive) error` as a pure function so that the signature logic from finding 1 can be unit-tested with fixed vectors (good signature, bad signature, unknown key, rotated key).
- ⬜ **Rosetta (S).** A `darwin_amd64` binary running under Rosetta on Apple Silicon (`sysctl.proc_translated == 1`) could switch to `darwin_arm64` when updating.

## Test gaps

- ⬜ `isManagedPath` negatives for substring collisions (`/home/u/secondary/bin/gdu`, `/opt/condado/gdu`), plus the newly added locations.
- ⬜ An oversize response for each of the three fetches, a non-200 response carrying a rate-limit body, and a redirect to `http://`, all of which must fail.
- ⬜ The `latest` tag older than the current version, and the `latest` tag in another major version.
- ⬜ `defaultAsset()` against a real cross-compiled binary's build info: `go version -m` on the `build-all` outputs in CI.
- ⬜ A test that replaces a binary whose new content fails a `--version` check and is rolled back (after finding 2).
- ⬜ On Unix: `Restart` via a helper-process test (`TestMain` re-exec pattern) to check argv and environment propagation. On Windows: exit-code propagation.
- ⬜ Signature verification vectors once finding 1 is implemented.
