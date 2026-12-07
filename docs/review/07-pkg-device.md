# `pkg/device` review

> **Remaining on main (2026-12-02):** 🟡 0 partly fixed · ⬜ 9 open. Fixed findings are removed; the others keep their numbers, which other files refer to. A 🟡 status line says what remains.

## Findings

### ⬜ 1. [Medium] Volumes that share storage are listed as separate devices and summed in the TUI total (Confirmed: reproduced)
- **Status:** ⬜ `pkg/device` is unchanged since the review; the TUI footer still sums every device (`internal/tui/show.go:290`).
- **Where:** `pkg/device/dev_freebsd_darwin_other.go:78-97`, `dev_linux.go:118-144`; the sum is in `tui/show.go:296`.
- **Problem:** On this Mac, `go run ./cmd/gdu -d -n` prints `/`, `/System/Volumes/VM`, `/System/Volumes/Preboot`, `/System/Volumes/Update`, `/System/Volumes/Data` and `/Volumes/Recovery`, each with `926.3 GiB / 369.9 GiB used`, because they are volumes in one APFS container that share free space. `xarts`, `iSCPreboot` and `Hardware` are a second container shown three times. On Linux the same happens for btrfs subvolumes (`@`, `@home` from one `/dev/nvme0n1p2`), bind mounts and ZFS datasets of one pool. The TUI footer adds them up, so the total "used" is about 6× too high on a standard Mac.
- **Why it matters:** On the platform ADR 0003 calls the main web-UI audience, the device view shows misleading numbers out of the box.
- **Suggestion:** Remove duplicates before showing the list. Group devices by filesystem identity: `Fsid` from `statfs` on darwin/BSD; on Linux, `FilesystemID` from mountinfo plus `Name`, or the same `(Blocks, Bfree, Fsid)` tuple. Within a group, keep the shortest mount point. At minimum, count each storage pool only once in the footer total. On macOS you can also hide `nobrowse` mounts other than `/System/Volumes/Data`, which is what Finder and Disk Utility do.

### ⬜ 2. [Medium] One failing or hung `statfs` breaks the whole device list (Confirmed from code)
- **Status:** ⬜ `processMounts` still returns on the first `statfs` error; `ignoreErrors` remains.
- **Where:** `pkg/device/dev_linux.go:130-134`, `dev_freebsd_darwin_other.go:84-88`, `dev_netbsd.go:14-18`, `dev_openbsd.go:15-19`.
- **Problem:** `processMounts` returns as soon as any `statfs` fails. `ignoreErrors` is `false` at every production call site and `true` only in tests, so it is a test-only switch. Realistic failures include `EACCES` on a FUSE mount (for example `fuseblk`/ntfs-3g with a `/dev/...` source) owned by another user without `allow_other` (this applies even to root), and `ENOENT` on a mount point that was just unmounted. Explicitly included `nfs`/`nfs4` mounts are worse: a hard mount whose server is unreachable blocks `statfs` forever, so `gdu -d` and the TUI device screen hang. Linux errors also lack the mount point (only OpenBSD wraps them).
- **Suggestion:** Skip and log a mount whose `statfs` fails (or keep it with unknown size), with the error wrapped as `fmt.Errorf("statfs %q: %w", mp, err)`. Run each `statfs` in a goroutine with a short timeout (the goroutine leaks if NFS never returns, but the UI stays usable), or skip remote filesystem types unless requested. Remove the `ignoreErrors` parameter.

### ⬜ 3. [Medium] Block size: `Bsize` is used where POSIX says `Frsize` (Confirmed for NetBSD, partial on Linux)
- **Status:** ⬜ Still `Bsize` on NetBSD and Linux.
- **Where:** `pkg/device/dev_netbsd.go:20-21`, `dev_linux.go:136-137`.
- **Problem:** With `statvfs`, `f_blocks`, `f_bfree` and `f_bavail` are counted in units of `f_frsize`. `f_bsize` is the preferred I/O size. NetBSD FFS typically has `bsize=16–32 KiB` and `frsize=2–4 KiB`, so `Size` and `Free` come out 4–8× too large. `x/sys/unix.Statvfs_t` for NetBSD has a `Frsize` field. On Linux, `statfs` fills `f_frsize` and it usually equals `f_bsize`, but FUSE filesystems can report them differently. coreutils `df` uses `f_frsize ? f_frsize : f_bsize`. Darwin, FreeBSD and OpenBSD `statfs` `f_bsize` is already the fundamental size, so those builds are correct.
- **Suggestion:** On NetBSD use `info.Frsize`. On Linux use `bs := info.Frsize; if bs == 0 { bs = info.Bsize }`.

### ⬜ 5. [Low-Medium] "Used" includes reserved blocks and does not match `df` (Confirmed from code)
- **Status:** ⬜ `GetUsage()` still `Size - Free`; `internal/stdout/stdout.go:187` still divides by `Size` unguarded.
- **Where:** `pkg/device/dev.go:20-22` together with every `processMounts` (`Free = Bsize*Bavail`).
- **Problem:** `GetUsage() = Size - Free`, with `Free` taken from `Bavail` (space available to unprivileged users). On ext4 with the default 5% reserve, "used" on a 2 TB disk is about 100 GB higher than `df` shows, and an empty filesystem shows 5% used. `df` reports used as `blocks - bfree` and avail as `bavail`.
- **Suggestion:** Add a `Used` field (`(Blocks-Bfree)*frsize`) and keep `Free` as `Bavail`. Compute the percentage as `used/(used+avail)` like `df`, so stdout (`stdout/stdout.go:185`) and the TUI bar agree with system tools. Check that the `stdout/stdout.go:185` division does not divide by zero when `Size == 0`, which can happen once finding 2 keeps mounts with unknown size.

### ⬜ 6. [Low] Mountinfo unescaping handles only `\040` (Confirmed from code)
- **Status:** ⬜ Unchanged.
- **Where:** `pkg/device/dev_linux.go:146-148`; `Name` (`parts[separator+2]`) is not unescaped at all.
- **Problem:** The kernel's `mangle()` escapes space, tab, newline and backslash as `\040`, `\011`, `\012` and `\134`. A mount point containing a backslash or tab (for example created by udisks from a volume label) does not match, so `--no-cross` silently scans into it. Sources with spaces, such as FUSE `sshfs#host:/my dir`, are shown escaped.
- **Suggestion:** Decode general octal escapes:
  ```go
  func unescapeString(s string) string {
      if !strings.Contains(s, `\`) { return s }
      var b strings.Builder
      for i := 0; i < len(s); i++ {
          if s[i] == '\\' && i+3 < len(s) && isOct(s[i+1]) && isOct(s[i+2]) && isOct(s[i+3]) {
              b.WriteByte((s[i+1]-'0')<<6 | (s[i+2]-'0')<<3 | (s[i+3] - '0')); i += 3; continue
          }
          b.WriteByte(s[i])
      }
      return b.String()
  }
  ```
  Apply it to the source as well.

### ⬜ 7. [Low] darwin and BSD scrape `/sbin/mount` text instead of calling `getfsstat` (Confirmed from code)
- **Status:** ⬜ Unchanged.
- **Where:** `pkg/device/dev_freebsd_darwin_other.go:26-76`, `dev_bsd.go:24-72`.
- **Problem:**
  - It costs a fork and exec every time.
  - Any line the regex does not match makes `GetMounts` fail completely (`"cannot parse mount output"`), and with it `--no-cross`. Examples are a mount point containing `)` or a newline, or a localised or unusual output format.
  - Mount points containing `" on /"` are split incorrectly, because the first group is greedy.
  - `regexp.MustCompile` runs again for every line.
  - `FilesystemID` is never set on these platforms, so the same-filesystem bind-mount rule from #662 does not apply there (nullfs on FreeBSD).
  - The doc comment on `BSDDevicesInfoGetter` in `dev_bsd.go:15` says "Darwin".
- **Suggestion:** Use `unix.Getfsstat(buf, unix.MNT_NOWAIT)`. It returns `Mntonname`, `Mntfromname`, `Fstypename`, block counts and `Fsid` in one syscall, with no parsing and no escaping problems, and it also fixes the duplicate removal in finding 1. Fill in `FilesystemID` from `unix.Stat(mountpoint).Dev` so the bind-mount rule works the same on all platforms.

### ⬜ 8. [Low] Filesystems are selected by name heuristics (Confirmed from code)
- **Status:** ⬜ Unchanged.
- **Where:** `pkg/device/dev_linux.go:122-129`.
- **Problem:**
  - `strings.Contains(mp, "/snap/")` also hides legitimate mounts such as `/mnt/snap/backup` or `/home/u/snap/...` disk images.
  - The `/dev` prefix plus a {zfs, nfs, nfs4} allowlist leaves out cifs/smb3, `fuse.sshfs`, `fuse.mergerfs`, 9p (WSL2 Windows drives), virtiofs, ceph and glusterfs.
  - It includes every `/dev/loop*` (AppImage and ISO mounts).
- **Suggestion:** Filter squashfs on `/snap/` by prefix and fstype. Use a denylist of pseudo filesystems (proc, sysfs, cgroup*, tmpfs, devtmpfs, overlay, autofs, …, roughly what `df` treats as dummy filesystems) instead of a source-name allowlist, perhaps with a `--all-devices` escape hatch.

### ⬜ 9. [Low] A mountinfo line longer than 64 KiB aborts parsing (Suspected)
- **Status:** ⬜ Unchanged.
- **Where:** `pkg/device/dev_linux.go:58`, `dev_freebsd_darwin_other.go:50`, `dev_bsd.go:46`.
- **Problem:** `bufio.Scanner` defaults to 64 KiB tokens. Overlay mounts carry the whole `lowerdir=` chain in the super options. With containerd snapshot paths of about 80 bytes and hundreds of layers, a line gets close to or over that limit. `scanner.Err()` then returns `token too long`, and both `-d` and `--no-cross` fail with "loading mount points".
- **Suggestion:** `scanner.Buffer(make([]byte, 0, 64<<10), 1<<20)`. Fields after `-` beyond the source are not needed anyway.

### ⬜ 10. [Nit] Smaller issues
- **Status:** ⬜ Unchanged.
- `dev.go:55-58`: for a relative `path`, `filepath.Rel(".", "/mnt")` fails, so the function quietly returns no exclusions. Callers currently pass absolute paths (`cmd/gdu/app/app.go:396`). Call `filepath.Abs` or document the requirement.
- `mountpoint_alias_darwin.go:11-16`: an alias is made for *every* mount, but only firmlinked top-level directories (`/usr/share/firmlinks`: `/Users`, `/Volumes`, `/opt`, `/private`, …) really appear under the Data volume. In the rare case of a real directory at `/System/Volumes/Data/<mountpoint>` that is not firmlinked, it would be excluded. This is harmless today, but reading the firmlinks file would make it exact.
- `dev_other.go:15,20`: the messages say "Only Linux platform is supported" although darwin and the BSDs are supported. They are also capitalised, which goes against Go error style.
- Linux has no fallback to `/proc/mounts` when `/proc/self/mountinfo` cannot be opened. The parser supports the format but `Getter` never tries it. Mountinfo exists on every kernel that matters (2.6.26+), so this is minor. Either try `/proc/mounts` when opening fails, or delete the legacy branch from `readMountsFile`.
- `Device.FilesystemID`'s comment says "Linux device number" while `GetFilesystemID` (which runs on all Unix platforms) is compared against it. That is fine as is, but needs updating once finding 7 fills it in on darwin and BSD.

## Design suggestions

- ⬜ **Split "mount table" from "device usage" (S).** `DevicesInfoGetter` has `GetMounts` (complete and cheap) and `GetDevicesInfo` (filtered, with `statfs`). Callers mix them up (finding 4). Make `GetNestedMountpointsPaths` take a getter or a `MountTable` type, and keep `Devices` for display only.
- ⬜ **One `statfs` normaliser (S).** Four copies of `processMounts` differ only in the syscall and field names, and they have already diverged (`Bsize` versus `Frsize`, error wrapping only on OpenBSD). A per-OS `func usage(mp string) (size, used, avail int64, fsid uint64, err error)` plus one shared filter and dedup loop fixes findings 1, 2, 3 and 5 in one place.
- ⬜ **Use `getfsstat` on darwin and BSD (M).** See finding 7. It removes the subprocess, the regex and most of the parsing tests, and gives `Fsid` for dedup and `FilesystemID`.
- ⬜ **Feed the guard in `pkg/remove` (S).** `GetNestedMountpointsPaths(itemPath, GetMounts())` is the right building block for refusing recursive deletes that would cross into a mount (see `docs/review/06-pkg-remove.md`, finding 2). Expose it as `ContainsMountpoint(path) (bool, error)`.

## Test gaps

- ⬜ `unescapeString` with `\011`, `\012` and `\134`, plus source-field unescaping.
- ⬜ Removing duplicate devices: two `Devices` with the same filesystem identity, and an APFS-style set of mounts.
- ⬜ `processMounts` when one mount's `statfs` fails: the rest must still be returned. The tests currently pass `ignoreErrors=true`, which skips the production behaviour.
- ⬜ `Frsize` versus `Bsize`. This needs a seam for the `statfs` call (inject `func(string, *unix.Statfs_t) error`), so the arithmetic can be tested with `Bsize != Frsize`.
- ⬜ `readMountsFile` with a line longer than 64 KiB.
- ⬜ darwin/BSD `readMountOutput` with one line it cannot parse among valid ones, and with a mount point containing `" on /"`.
- ⬜ TUI device selection: the exclusion list must contain a tmpfs nested under the selected device, and existing `-I` patterns must survive. This test belongs in `tui`.
- ⬜ `GetNestedMountpointsPaths` with a relative path, which currently returns nothing silently.
