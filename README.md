# go DiskUsage()

<img src="./gdu.png" alt="Gdu " width="200" align="right">

[![Codecov](https://codecov.io/gh/dundee/gdu/branch/main/graph/badge.svg)](https://codecov.io/gh/dundee/gdu)
[![Maintainability](https://qlty.sh/gh/dundee/projects/gdu/maintainability.svg)](https://qlty.sh/gh/dundee/projects/gdu)
[![CodeScene Code Health](https://codescene.io/projects/13129/status-badges/code-health)](https://codescene.io/projects/13129)

Pretty fast disk usage analyzer written in Go.

Gdu is intended primarily for SSD disks where it can fully utilize parallel processing.
However HDDs work as well, but the performance gain is not so huge.

[![asciicast](https://asciinema.org/a/382738.svg)](https://asciinema.org/a/382738)

<a href="https://repology.org/project/gdu/versions">
    <img src="https://repology.org/badge/vertical-allrepos/gdu.svg" alt="Packaging status" align="right">
</a>

## Installation

Head for the [releases page](https://github.com/dundee/gdu/releases) and download the binary for your system.

Using curl:

    curl -L https://github.com/dundee/gdu/releases/latest/download/gdu_linux_amd64.tgz | tar xz
    chmod +x gdu_linux_amd64
    mv gdu_linux_amd64 /usr/bin/gdu

Binaries downloaded from the releases page can update themselves with `gdu --self-update`
(prefix it with `sudo` if the binary is not writable by you).
Gdu installed by a package manager has to be updated with that package manager.

See the [installation page](./INSTALL.md) for other ways how to install Gdu to your system.

Or you can use Gdu directly via Docker:

    docker run --rm --init --interactive --tty --privileged --volume /:/mnt/root ghcr.io/dundee/gdu /mnt/root

## Usage

```
  gdu [flags] [directory_to_scan...]
  gdu [command]

Available Commands:
  completion  Generate the autocompletion script for the specified shell
  help        Help about any command

Flags:
      --archive-browsing               Enable browsing of zip/jar/tar archives (tar, tar.gz, tar.bz2, tar.xz)
      --collapse-path                  Collapse single-child directory chains
      --config-file string             Read config from file (default is $HOME/.gdu.yaml)
      --ctrl-c-quits                   Quit gdu when Ctrl+C is pressed during a scan instead of stopping the scan and keeping results (Esc always stops the scan)
  -D, --db string                      Store analysis in database (*.sqlite for SQLite, *.badger for BadgerDB)
      --depth int                      Show directory structure up to specified depth in non-interactive mode (0 means the flag is ignored); also limits entries inside browsed archives
      --enable-profiling               Enable collection of profiling data and provide it on http://localhost:6060/debug/pprof/
  -E, --exclude-type strings           File types to exclude (e.g., --exclude-type yaml,json)
      --exclusive-size                 Linux and macOS only: report file usage as the bytes not shared with other files (reflinks, APFS clones), i.e. what deleting them frees
  -L, --follow-symlinks                Follow symlinks for files, i.e. show the size of the file to which symlink points to (symlinks to directories are not followed)
  -h, --help                           help for gdu
  -i, --ignore-dirs strings            Paths to ignore (separated by comma). Can be absolute or relative to current directory (default [/proc,/dev,/sys,/run]; none on Windows)
  -I, --ignore-dirs-pattern strings    Path patterns to ignore (separated by comma)
  -X, --ignore-from string             Read path patterns to ignore from file
  -G, --ignore-from-gitignore string   Read directories to ignore from file with .gitignore-style patterns
  -f, --input-file string              Import analysis from JSON file
      --interactive                    Force interactive mode even when output is not a TTY
  -l, --log-file string                Path to a logfile (default "/dev/null")
      --max-age string                 Include files with mtime no older than DURATION (e.g., 7d, 2h30m, 1y2mo)
  -m, --max-cores int                  Set max cores that Gdu will use, at most 8; 0 leaves it to Go, which follows container limits
      --min-age string                 Include files with mtime at least DURATION old (e.g., 30d, 1w)
      --min-size int                   Ignore files smaller than this size in bytes and directories without matches
      --mouse                          Use mouse
      --no-bidi                        Leave right-to-left text in stored order, for terminals that reorder it themselves
  -c, --no-color                       Do not use colorized output
      --no-confirm-quit                Do not ask for confirmation before quitting after a long scan
  -x, --no-cross                       Do not cross filesystem boundaries
      --no-delete                      Do not allow deletions
  -H, --no-hidden                      Ignore hidden directories (beginning with dot)
      --no-prefix                      Show sizes as raw numbers without any prefixes (SI or binary) in non-interactive mode
  -p, --no-progress                    Do not show progress in non-interactive mode
      --no-spawn-shell                 Do not allow spawning shell
  -u, --no-unicode                     Do not use Unicode symbols (on by itself when the terminal cannot show them)
      --no-view-file                   Do not allow viewing file contents
  -n, --non-interactive                Do not run in interactive mode
      --output-attrs string            Export only selected JSON attributes (name,asize,dsize,shsize,items,mtime,notreg,ino,dev)
  -o, --output-file string             Export all info into file as JSON
  -r, --read-from-storage              Show the analysis stored by an earlier scan in the database (--db) instead of scanning
      --reverse-sort                   Reverse the sorting order in non-interactive mode (smallest to largest by default)
      --self-update                    Update gdu to the latest release, then run the rest of the command with it (only binaries from GitHub releases)
      --sequential                     Use sequential scanning (intended for rotating HDDs)
      --shell string                   Set the shell spawned with the b key
  -A, --show-annexed-size              Use apparent size of git-annex'ed files in case files are not present locally (real usage is zero)
  -a, --show-apparent-size             Show apparent size
  -d, --show-disks                     Show all mounted disks
  -k, --show-in-kib                    Show sizes in KiB (or kB with --si) in non-interactive mode
  -C, --show-item-count                Show number of items in directory
  -M, --show-mtime                     Show latest mtime of items in directory
  -B, --show-relative-size             Show relative size
      --show-symlink-target            Show symlink target (name -> target) in the file list
      --si                             Show sizes with decimal SI prefixes (kB, MB, GB) instead of binary prefixes (KiB, MiB, GiB)
      --since string                   Include files with mtime >= WHEN. WHEN accepts RFC3339 timestamp (e.g., 2025-08-11T01:00:00-07:00) or date only YYYY-MM-DD (calendar-day compare; includes the whole day)
  -s, --summarize                      Show only a total in non-interactive mode
  -t, --top int                        Show only top X largest files in non-interactive mode
      --trash-command string           Command used to move items to trash instead of the built-in trash (e.g. 'trash-put --trash-dir ~/mytrash')
  -T, --type strings                   File types to include (e.g., --type yaml,json)
      --until string                   Include files with mtime <= WHEN. WHEN accepts RFC3339 timestamp or date only YYYY-MM-DD
  -v, --version                        Print version
      --web                            Run the web UI (serves a browser interface instead of the terminal UI)
      --web-listen string              Address for the web UI to listen on (default: localhost with a random free port)
      --web-open                       Open the web UI in the default browser on start (default true)
      --write-config                   Write current configuration to file (default is $HOME/.gdu.yaml)

Basic list of actions in interactive mode (show help modal for more):
  ↑ or k                              Move cursor up
  ↓ or j                              Move cursor down
  → or Enter or l                     Go to highlighted directory
  ← or h                              Go to parent directory
  d                                   Delete the selected file or directory
  D                                   Move the selected file or directory to trash
  e                                   Empty the selected directory
  n                                   Sort by name
  s                                   Sort by size
  c                                   Show/hide item count
  ?                                   Show help modal
```

## Shell completion

Generate and load completions for the current shell session:

```bash
source <(gdu completion bash) # requires bash-completion
```

```fish
gdu completion fish | source
```

```zsh
source <(gdu completion zsh)
```

Run `gdu completion <shell> --help` for persistent installation instructions. To scan a directory
named `completion`, use `gdu ./completion`.

## Examples

    gdu                                   # analyze current dir
    gdu -a                                # show apparent size instead of disk usage
    gdu --exclusive-size                  # on XFS/btrfs/APFS: count only bytes not shared by reflinks or clones
    gdu --no-delete                       # prevent write operations
    gdu --no-view-file                    # prevent viewing file contents
    gdu --trash-command 'trash-put --trash-dir ~/mytrash'   # use own trash command for the D key
    gdu --trash-command 'mv -f "$1" ~/mytrash/'             # trash by moving items with mv
    gdu --shell /usr/bin/fish             # set the shell spawned with the b key
    gdu <some_dir_to_analyze>             # analyze given dir
    gdu dir_a dir_b dir_c                 # analyze several dirs at once
    gdu -d                                # show all mounted disks
    gdu -l ./gdu.log <some_dir>           # write errors to log file
    gdu -i /sys,/proc /                   # ignore some paths
    gdu -I '.*[abc]+'                     # ignore paths by regular pattern
    gdu -X ignore_file /                  # ignore paths by regular patterns from file
    gdu -G .gitignore /                   # ignore dirs by .gitignore-style patterns from file
    gdu -c /                              # use only white/gray/black colors

    gdu -n /                              # only print stats, do not start interactive mode
    gdu --interactive / | tee out.txt     # force interactive mode even when stdout is piped
    gdu -p /                              # do not show progress, useful when using its output in a script
    gdu -ps /some/dir                     # show only total usage for given dir
    gdu -t 10 /                           # show top 10 largest files
    gdu --reverse-sort -n /               # show files sorted from smallest to largest in non-interactive mode
    gdu / > file                          # write stats to file, do not start interactive mode

    gdu -o- / | gzip -c >report.json.gz   # write all info to JSON file for later analysis
    zcat report.json.gz | gdu -f-         # read analysis from file

    gdu --db=tmp.badger /                 # use persistent key-value storage for saving analysis data
    gdu --db=tmp.db /                     # use persistent SQLite storage for saving analysis data
    gdu -r --db=tmp.badger /              # show the analysis saved earlier instead of scanning again

    gdu --web /                           # analyze and browse the results in a web browser
    gdu --web --web-listen localhost:8080 /   # serve the web UI on a fixed address
    gdu --web --web-open=false /          # print the URL but do not open a browser

    gdu --self-update                     # update gdu downloaded from GitHub releases to the latest version
    gdu --self-update /                   # update, then analyze / with the new version

## Scanning multiple directories

More than one directory can be given on the command line, which is useful when only a subset of a large directory is of interest:

    gdu ~/projects/alpha ~/projects/beta ~/projects/gamma

The directories are scanned one after another and presented together under a virtual top level directory named `(multiple)`, so they can be compared and sorted like ordinary siblings. They are listed by their absolute path, so directories that share a base name stay distinguishable. Each of them keeps its real path, so rescanning, deletion and opening a shell work as usual once you navigate into one of them.

The virtual top level directory itself has no counterpart on disk, so operations that need a real path are unavailable while it is shown: `--change-cwd`, spawning a shell, browsing to the parent directory (`--browse-parent-dirs`) and exporting to JSON. Rescanning it rescans every directory below it.

Directories that are nested in one another are rejected, since scanning both would count the nested part twice. Exporting (`-o`) and database storage (`--db`) accept a single directory only.

## Modes

Gdu has three modes: interactive (default), non-interactive and export.

Non-interactive mode is started automatically when TTY is not detected (using [go-isatty](https://github.com/mattn/go-isatty)), for example if the output is being piped to a file, or it can be started explicitly by using a flag. Use `--interactive` to disable this automatic fallback and force interactive mode.

In non-interactive mode (and without `--top` and `--depth` flags), gdu uses a memory-efficient analyzer that only tracks top-level directory totals.
This means memory usage stays constant regardless of how large the scanned directory tree is.
When `--top` or `--depth` flags are used, the full directory tree is built in memory as in interactive mode.

Directories gdu cannot read are flagged with `!`. In non-interactive mode gdu also reports each of them on stderr, as `du` does (`gdu: cannot read directory '/root/x': Permission denied`); the listing on stdout and the exit status stay as they are. The export (`-o`) marks them with `"read_error":true`, as ncdu does.

Export mode (flag `-o`) outputs all usage data as JSON, which can be later opened using the `-f` flag. In interactive mode, press `Esc` or `Ctrl+C` during a scan to stop scheduling new work and keep the results found so far; pressing `Ctrl+C` again while the scan is stopping quits gdu. If you would rather have the first `Ctrl+C` quit gdu outright, use `--ctrl-c-quits`; `Esc` keeps working either way.

Combining `--top` with `-o` exports the selected files and the directory hierarchy needed to preserve their paths.

The export is in ncdu's format, so `ncdu -f` opens it too. As ncdu reads it, a directory's `dsize` is the disk usage of the directory itself; its totals, which gdu reads back, are in `gdu_asize`, `gdu_dsize` and `items`, keys ncdu ignores. Exports written by earlier gdu versions, with the totals in `asize` and `dsize`, and exports written by ncdu are read as they were meant. By default the export includes every attribute. Use `--output-attrs=asize,dsize` to emit only selected optional attributes; `name` is always included. Available attributes are `asize`, `dsize`, `shsize`, `items`, `mtime`, `notreg`, and `ino`. A directory that could not be read in full carries `"read_error":true`. When importing, `notreg` and `hlnkc` mark a non-regular or hard-linked file only when they are `true`; an explicit `false` is treated like an omitted flag.

Gdu honors `BLOCK_SIZE` and `BLOCKSIZE` in terminal output. `BLOCK_SIZE` takes precedence; both accept GNU coreutils block-size values such as `1K`, `kB`, `human-readable`, and `si`. Explicit size-format flags override these environment variables. Exported JSON always retains raw byte values.

Hard links are counted only once.

## Web UI

Gdu can serve a browser-based interface instead of the terminal UI. Run:

```
gdu --web /some/dir
```

Gdu scans the directory, prints the URL, and (by default) opens it in your
default browser. The interface shows an animated donut chart of the current
directory's contents alongside a sortable table with size bars, breadcrumb
navigation, and a disk-usage/apparent-size toggle. Switch to the full-window
treemap to explore the complete nested subtree, select files or directories,
and double-click a directory to open it. Details too small to display are
folded into their nearest visible parent directory. Scan progress is streamed
live while the analysis runs.

In the treemap, press `O` to reveal the selected item in the system file
manager (Finder and Explorer select it, Linux file managers open its
directory; it is never opened itself), `D` (or `Delete`) to permanently delete it after confirmation, or `?`
to show the keyboard shortcuts. In the donut view, each row of the table has
its own reveal and delete buttons that act on that item; deletion asks for
confirmation with the same dialog. The deletion dialog can suppress further
confirmations for the current browser session, for both the treemap and the
table, so with "permanent" chosen a single click on a row's delete button
deletes immediately. Deletion runs in the background: the item is drawn
hatched right away, more items can be deleted meanwhile, and a failed deletion
puts the item back with the reason. A deleted item stays in place,
cross-hatched, so the layout does not jump; the directory is reloaded when you
open another one. You can keep browsing while deletions run; an item that is
being deleted cannot be opened. The `--no-delete` flag and
filtered-scan deletion restrictions apply to the web UI as well as the
terminal UI. Reveal remains available with `--no-delete` because it does not
modify scanned data. To deliberately allow deletion while filters are active,
set `GDU_ALLOW_DELETE_WITH_FILTER=1`; the displayed tree may then omit files
that are still present on disk.

### Cleanup projections

The treemap's projection selector (or `P`) recolors it to help free space
without touching anything important. Area always stays size.

- **Location** - the default coloring by top-level directory.
- **Cleanup** - everything grey except cleanup candidates: strong orange for
  *safe* ones (regenerated by their tool, e.g. `node_modules` next to
  `package.json`, `target` next to `Cargo.toml`, `__pycache__`, the Go, Gradle,
  Cargo, npm, uv and Homebrew caches, app caches)
  and muted gold for ones to *review first* (downloaded ML models, installed
  toolchains such as `~/.rustup` or `~/.nvm`, installers,
  virtualenvs, `dist`/`build`, git-ignored files). A directory is tinted by the
  share of candidates inside it, including files too small to draw.
- **Age** - colored by the latest change inside an item.
- **By category** - candidates within the current directory regrouped by
  category, so cache space scattered over many small directories shows up as
  one block.

The legend shows how much each category takes within the current directory;
click a category to single it out: its items are drawn in the category's color
and outlined, everything else fades (`Esc` shows all again). Hovering a candidate
shows what it is and how to remove it cleanly (e.g. `ollama rm` for Ollama
models). Build-like directories only count next to a project marker, and
anything ignored by a repository's `.gitignore` is flagged for review (ignored
`dist`/`build` output counts as safe). Candidates are found in the background
after a scan, while the header shows "classifying…". They are only
highlighted: deleting stays a deliberate action.

Paths can be excluded and rules added in the `cleanup` section of the config
file, see [configuration.md](configuration.md#cleanupexclude):

```yaml
cleanup:
  exclude: [~/work/current-project]
```

By default the server binds to `localhost` on a random free port. Use
`--web-listen` (or the `web.listen` config option) to pin a fixed address.

The compiled web assets are embedded in the binary, so no extra files or network
access are required.

**Security:** the URL gdu prints carries a random token, generated fresh for
each server run and never served over the API. Every request for scan data
needs it, so other users of the machine cannot list the scanned tree even
though they can find the port; this matters when gdu runs as root. Reveal and
delete actions need more: the request must also originate from a loopback
address. The URL is printed to this process's terminal and passed to the
configured browser launcher. On Linux, a cold-started browser may retain that
URL in its world-readable command line; custom browser commands may do the
same on any platform. On a multi-user machine, use `--web-open=false` and open
the printed URL from an already-running browser. A page opened without the
token shows an error; open the printed URL again. Pages on another origin or
browser tab are rejected even if they can reach the port. Binding to a
non-loopback address lets anyone on the network with the URL read the scan
details, over unencrypted HTTP, and prints a warning.

## File flags

Files and directories may be prefixed by a one-character
flag with following meaning:

* `!` An error occurred while reading this directory.

* `.` An error occurred while reading a subdirectory, size may be not correct.

* `@` File is symlink or socket. Symlinks can be shown as `name -> target` (the link target is displayed next to the name, like `ls -l`).

* `H` Same file was already counted (hard link).

* `e` Directory is empty.

## Reflinks and shared extents

On filesystems with reflink support (XFS, btrfs, bcachefs, APFS, ...) many files
can share the same data. Disk usage as reported by `stat` counts shared data once
per file, so the sum can exceed what the filesystem uses and deleting a file
frees less than its size.

With `--exclusive-size` (Linux and macOS) Gdu reports for each regular file only
the bytes it does not share with other files, i.e. what deleting the file would
free, ignoring what other files still reference. On Linux it asks the kernel
for the file's extent map (`FS_IOC_FIEMAP`) and reports the total length of the
extents that are not flagged as shared; macOS is covered below. The figure
replaces the disk usage figure, so sorting, size bars, totals and `-o` exports
(`dsize`) all use it; apparent size (`-a`) is unchanged. Details:

* Data shared with another file counts as zero in every file sharing it, so a
  directory holding only the clones of a file elsewhere shows nothing, and the
  last copy standing shows its full size only once the others are gone.
* On btrfs, data shared with a snapshot is flagged as shared too, so files in a
  snapshotted subvolume count as zero until they are changed. Deleting them
  frees nothing while the snapshot still holds the data.
* Holes in sparse files count as nothing. Preallocated, delayed-allocation and
  inline extents count as the file's own unless they are flagged as shared.
  Sizes are logical: compressed extents (btrfs, ...) are counted uncompressed.
* Hard links are counted once, as without the flag.
* Where FIEMAP cannot be used (unsupported filesystem such as tmpfs or NFS, the
  file cannot be opened, ...) the file keeps its allocated-blocks figure.
  Files and filesystems that do not report shared extents (ext4) show close to
  the same figure as without the flag: the extent map leaves out the blocks the
  filesystem keeps for its own bookkeeping, such as extent trees and extended
  attributes. Symlinks and directories are not measured, and neither are
  archives shown by their contents (`--archive-browsing`). Other platforms
  ignore the option without a warning, so a configuration file can be shared
  between machines.
* On macOS the figure comes from `getattrlist(2)` instead of FIEMAP: its
  `ATTR_CMNEXT_PRIVATESIZE` is "the number of bytes that are not trapped inside
  a clone or snapshot, and which would be freed immediately if the file were
  deleted", and the rest of the file's allocated blocks is reported as shared.
  As on btrfs, data a snapshot (Time Machine's local snapshots, ...) still holds
  counts as shared. A file compressed by the filesystem (`UF_COMPRESSED`, as
  many application bundles are) keeps its allocated-blocks figure: APFS reports
  its private size as 0 although no other file shares it, so clones of such a
  file each count in full. Filesystems that do not report the attribute (HFS+,
  exFAT, network shares) keep the figure too.
* On Linux it costs an `open` and at least one `ioctl` per file with allocated
  blocks; once a filesystem has refused FIEMAP, the rest of its files are not
  asked. On macOS it costs one `getattrlist` per such file.
* The exported `dsize` does not record which metric produced it. Each file
  that was measured and shares data also carries `shsize`, the shared bytes
  (the shared extents on Linux, the allocated blocks beyond the private size on
  macOS), so an export holds both halves of the file's allocated data. Readers that do not know the key ignore it. Directories do
  not add `shsize` up, and the SQLite storage (`--db *.sqlite`) does not keep
  it, so exports made with it have none.

## Configuration file

Gdu can read (and write) YAML configuration file.

`$HOME/.config/gdu/gdu.yaml` and `$HOME/.gdu.yaml` are checked for the presence of the config file by default.

See the [full list of all configuration options](configuration.md).

### Examples

* To configure gdu to permanently run in gray-scale color mode:

```
echo "no-color: true" >> ~/.gdu.yaml
```

* To set default sorting in configuration file:

```
sorting:
    by: name # size, name, itemCount, mtime
    order: desc
```

* To configure gdu to set CWD variable when browsing directories:

```
echo "change-cwd: true" >> ~/.gdu.yaml
```

* To set the shell spawned with the `b` key:

```
echo "shell: /usr/bin/fish" >> ~/.gdu.yaml
```

* To configure the web UI (bind address and browser behavior):

```
web:
    listen: "localhost:8080"  # empty (default) = localhost + random free port
    open-browser: true        # open the default browser on start
    browser: ""               # override launcher command; empty = OS default
```

* To save the current configuration

```
gdu --write-config
```

## Styling

There are wide options for how terminals can be colored.
Some gdu primitives (like basic text) adapt to different color schemas, but the selected/highlighted row does not.

If the default look is not sufficient, it can be changed in configuration file, e.g.:

```
style:
    selected-row:
        text-color: black
        background-color: "#ff0000"
    marked:
        text-color: white
        background-color: "#6600cc"
```

## Deletion in background and in parallel (experimental)

Gdu can delete items in the background, thus not blocking the UI for additional work.
To enable:

```
echo "delete-in-background: true" >> ~/.gdu.yaml
```

Directory items can be also deleted in parallel, which might increase the speed of deletion.
To enable:

```
echo "delete-in-parallel: true" >> ~/.gdu.yaml
```

## Saving analysis data to database

Gdu can store the analysis data to a database file instead of just memory.
This allows you to save and reload analysis results later.
Both SQLite and BadgerDB are supported.

```
gdu --db analysis.sqlite /        # saves analysis data to SQLite database
gdu --db analysis.badger /        # saves analysis data to BadgerDB
gdu -r --db analysis.sqlite /     # reads saved data, does not run analysis again
```

Reading saved data (`-r`) needs the database and the directory the analysis was
saved for; gdu reports an error for a missing database or another directory.
The analysis of a stopped scan is read like any other. One whose scan never
ended, because gdu was killed, or that failed to save part of it, is refused,
as is a database written by another version of gdu: scan again.
Without `-r`, `--db` always scans and replaces what the database held. gdu only
replaces a database it created: it refuses a `--db` path holding any other file
or directory, and leaves the database alone when a run does not scan into it
(`-f`, `--sequential`). A BadgerDB database is open for the whole run, so a
second gdu cannot open it at the same time; it reports that another process is
using it.

## Running tests

    make install-dev-dependencies
    make test

## Profiling

Gdu can collect profiling data when the `--enable-profiling` flag is set.
The data are provided via embedded http server on URL `http://localhost:6060/debug/pprof/`.

You can then use e.g. `go tool pprof -web http://localhost:6060/debug/pprof/heap`
to open the heap profile as SVG image in your web browser.

## Benchmarks

Benchmarks were performed on 90G directory (100k directories, 400k files) on 500 GB SSD using [hyperfine](https://github.com/sharkdp/hyperfine).
See `benchmark` target in [Makefile](Makefile) for more info.

### Cold cache

Filesystem cache was cleared using `sync; echo 3 | sudo tee /proc/sys/vm/drop_caches`.

![Cold cache: horizontal bar chart of Mean Wall Time per tool](https://x-cmd.com/draw/echarts?w=1280&h=700&d=%7B"backgroundColor":"%23FAF8F4","title":%7B"text":"Cold%20cache%20%E2%80%94%20Mean%20Wall%20Time%20per%20tool","left":"center","top":10,"textStyle":%7B"fontSize":30,"color":"%23262626"%7D%7D,"grid":%7B"left":292,"right":95,"top":118,"bottom":76%7D,"xAxis":%7B"type":"value","name":"Mean%20Wall%20Time%20%28s%29","nameLocation":"middle","nameGap":46,"nameTextStyle":%7B"color":"%236F6A63","fontSize":18%7D,"axisLabel":%7B"color":"%236F6A63","fontSize":18%7D,"axisLine":%7B"lineStyle":%7B"color":"%23D8D1C6"%7D%7D,"axisTick":%7B"lineStyle":%7B"color":"%23D8D1C6"%7D%7D,"splitLine":%7B"lineStyle":%7B"color":"%23EAE4DA"%7D%7D%7D,"yAxis":%7B"type":"category","data":%5B"du%20-hs","ncdu%20-0%20-o%20%2Fdev%2Fnull","duc%20index","dua","dust%20-d0","gdu%20-npc%20--db%3Dtmp.db","pdu","gdu%20-npc%20--db%3Dtmp.badger","gdu%20-npc","diskus","GOMAXPROCS%3D80%20gdu%20-npc"%5D,"axisLabel":%7B"color":"%23262626","fontSize":18%7D,"axisLine":%7B"lineStyle":%7B"color":"%23D8D1C6"%7D%7D,"axisTick":%7B"show":false%7D%7D,"graphic":%5B%7B"type":"rect","x":292,"y":78,"shape":%7B"width":14,"height":14,"rx":2%7D,"style":%7B"fill":"%234F8A86"%7D%7D,%7B"type":"text","x":313,"y":78,"style":%7B"text":"gdu","fill":"%236F6A63","fontSize":17%7D%7D,%7B"type":"rect","x":375.05,"y":78,"shape":%7B"width":14,"height":14,"rx":2%7D,"style":%7B"fill":"%23D9814C"%7D%7D,%7B"type":"text","x":396.05,"y":78,"style":%7B"text":"gdu%20--db%20%28persistent%20cache%29","fill":"%236F6A63","fontSize":17%7D%7D,%7B"type":"rect","x":682.5,"y":78,"shape":%7B"width":14,"height":14,"rx":2%7D,"style":%7B"fill":"%23B9B2A6"%7D%7D,%7B"type":"text","x":703.5,"y":78,"style":%7B"text":"Other%20tools","fill":"%236F6A63","fontSize":17%7D%7D%5D,"series":%5B%7B"type":"bar","barWidth":22,"clip":false,"itemStyle":%7B"borderRadius":%5B0,5,5,0%5D%7D,"label":%7B"show":true,"position":"right","distance":10,"color":"%23262626","fontSize":16,"fontWeight":"bold"%7D,"data":%5B%7B"value":14.497,"itemStyle":%7B"color":"%23B9B2A6"%7D,"label":%7B"formatter":"14.50%20s"%7D%7D,%7B"value":14.11,"itemStyle":%7B"color":"%23B9B2A6"%7D,"label":%7B"formatter":"14.11%20s"%7D%7D,%7B"value":14.019,"itemStyle":%7B"color":"%23B9B2A6"%7D,"label":%7B"formatter":"14.02%20s"%7D%7D,%7B"value":3.715,"itemStyle":%7B"color":"%23B9B2A6"%7D,"label":%7B"formatter":"3.71%20s"%7D%7D,%7B"value":3.655,"itemStyle":%7B"color":"%23B9B2A6"%7D,"label":%7B"formatter":"3.65%20s"%7D%7D,%7B"value":3.611,"itemStyle":%7B"color":"%23D9814C"%7D,"label":%7B"formatter":"3.61%20s"%7D%7D,%7B"value":3.529,"itemStyle":%7B"color":"%23B9B2A6"%7D,"label":%7B"formatter":"3.53%20s"%7D%7D,%7B"value":3.344,"itemStyle":%7B"color":"%23D9814C"%7D,"label":%7B"formatter":"3.34%20s"%7D%7D,%7B"value":3.263,"itemStyle":%7B"color":"%234F8A86"%7D,"label":%7B"formatter":"3.26%20s"%7D%7D,%7B"value":3.049,"itemStyle":%7B"color":"%23B9B2A6"%7D,"label":%7B"formatter":"3.05%20s"%7D%7D,%7B"value":2.961,"itemStyle":%7B"color":"%234F8A86"%7D,"label":%7B"formatter":"2.96%20s"%7D%7D%5D%7D%5D%7D)

| Command | Mean Wall Time [s] | Relative |
|:---|---:|---:|
| `GOMAXPROCS=80 gdu -npc ~` | 2.961 ± 0.124 | 1.00 |
| `diskus ~` | 3.049 ± 0.027 | 1.03 |
| `gdu -npc ~` | 3.263 ± 0.109 | 1.10 |
| `gdu -npc --db=tmp.badger ~` | 3.344 ± 0.016 | 1.13 |
| `pdu ~` | 3.529 ± 0.014 | 1.19 |
| `gdu -npc --db=tmp.db ~` | 3.611 ± 0.118 | 1.22 |
| `dust -d0 ~` | 3.655 ± 0.011 | 1.23 |
| `dua ~` | 3.715 ± 0.211 | 1.25 |
| `duc index ~` | 14.019 ± 0.349 | 4.73 |
| `ncdu -0 -o /dev/null ~` | 14.110 ± 0.036 | 4.77 |
| `du -hs ~` | 14.497 ± 3.179 | 4.90 |

### Warm cache

![Warm cache: horizontal bar chart of Mean Wall Time per tool](https://x-cmd.com/draw/echarts?w=1280&h=700&d=%7B"backgroundColor":"%23FAF8F4","title":%7B"text":"Warm%20cache%20%E2%80%94%20Mean%20Wall%20Time%20per%20tool","left":"center","top":10,"textStyle":%7B"fontSize":30,"color":"%23262626"%7D%7D,"grid":%7B"left":292,"right":95,"top":118,"bottom":76%7D,"xAxis":%7B"type":"value","name":"Mean%20Wall%20Time%20%28s%29","nameLocation":"middle","nameGap":46,"nameTextStyle":%7B"color":"%236F6A63","fontSize":18%7D,"axisLabel":%7B"color":"%236F6A63","fontSize":18%7D,"axisLine":%7B"lineStyle":%7B"color":"%23D8D1C6"%7D%7D,"axisTick":%7B"lineStyle":%7B"color":"%23D8D1C6"%7D%7D,"splitLine":%7B"lineStyle":%7B"color":"%23EAE4DA"%7D%7D%7D,"yAxis":%7B"type":"category","data":%5B"gdu%20-npc%20--db%3Dtmp.db","ncdu%20-0%20-o%20%2Fdev%2Fnull","duc%20index","du%20-hs","gdu%20-npc%20--db%3Dtmp.badger","dua","dust%20-d0","GOMAXPROCS%3D100%20gdu%20-npc","gdu%20-npc","pdu","diskus"%5D,"axisLabel":%7B"color":"%23262626","fontSize":18%7D,"axisLine":%7B"lineStyle":%7B"color":"%23D8D1C6"%7D%7D,"axisTick":%7B"show":false%7D%7D,"graphic":%5B%7B"type":"rect","x":292,"y":78,"shape":%7B"width":14,"height":14,"rx":2%7D,"style":%7B"fill":"%234F8A86"%7D%7D,%7B"type":"text","x":313,"y":78,"style":%7B"text":"gdu","fill":"%236F6A63","fontSize":17%7D%7D,%7B"type":"rect","x":375.05,"y":78,"shape":%7B"width":14,"height":14,"rx":2%7D,"style":%7B"fill":"%23D9814C"%7D%7D,%7B"type":"text","x":396.05,"y":78,"style":%7B"text":"gdu%20--db%20%28persistent%20cache%29","fill":"%236F6A63","fontSize":17%7D%7D,%7B"type":"rect","x":682.5,"y":78,"shape":%7B"width":14,"height":14,"rx":2%7D,"style":%7B"fill":"%23B9B2A6"%7D%7D,%7B"type":"text","x":703.5,"y":78,"style":%7B"text":"Other%20tools","fill":"%236F6A63","fontSize":17%7D%7D%5D,"series":%5B%7B"type":"bar","barWidth":22,"clip":false,"itemStyle":%7B"borderRadius":%5B0,5,5,0%5D%7D,"label":%7B"show":true,"position":"right","distance":10,"color":"%23262626","fontSize":16,"fontWeight":"bold"%7D,"data":%5B%7B"value":1681.5,"itemStyle":%7B"color":"%23D9814C"%7D,"label":%7B"formatter":"1681.5%20s"%7D%7D,%7B"value":1347,"itemStyle":%7B"color":"%23B9B2A6"%7D,"label":%7B"formatter":"1347.0%20s"%7D%7D,%7B"value":834.9,"itemStyle":%7B"color":"%23B9B2A6"%7D,"label":%7B"formatter":"834.9%20s"%7D%7D,%7B"value":736.3,"itemStyle":%7B"color":"%23B9B2A6"%7D,"label":%7B"formatter":"736.3%20s"%7D%7D,%7B"value":723.3,"itemStyle":%7B"color":"%23D9814C"%7D,"label":%7B"formatter":"723.3%20s"%7D%7D,%7B"value":440.2,"itemStyle":%7B"color":"%23B9B2A6"%7D,"label":%7B"formatter":"440.2%20s"%7D%7D,%7B"value":364,"itemStyle":%7B"color":"%23B9B2A6"%7D,"label":%7B"formatter":"364.0%20s"%7D%7D,%7B"value":301.6,"itemStyle":%7B"color":"%234F8A86"%7D,"label":%7B"formatter":"301.6%20s"%7D%7D,%7B"value":236.3,"itemStyle":%7B"color":"%234F8A86"%7D,"label":%7B"formatter":"236.3%20s"%7D%7D,%7B"value":193.8,"itemStyle":%7B"color":"%23B9B2A6"%7D,"label":%7B"formatter":"193.8%20s"%7D%7D,%7B"value":182.5,"itemStyle":%7B"color":"%23B9B2A6"%7D,"label":%7B"formatter":"182.5%20s"%7D%7D%5D%7D%5D%7D)

| Command | Mean Wall Time [ms] | Relative |
|:---|---:|---:|
| `diskus ~` | 182.5 ± 3.3 | 1.00 |
| `pdu ~` | 193.8 ± 2.9 | 1.06 |
| `gdu -npc ~` | 236.3 ± 12.7 | 1.29 |
| `GOMAXPROCS=100 gdu -npc ~` | 301.6 ± 20.5 | 1.65 |
| `dust -d0 ~` | 364.0 ± 8.9 | 1.99 |
| `dua ~` | 440.2 ± 13.4 | 2.41 |
| `gdu -npc --db=tmp.badger ~` | 723.3 ± 12.6 | 3.96 |
| `du -hs ~` | 736.3 ± 2.4 | 4.03 |
| `duc index ~` | 834.9 ± 3.5 | 4.57 |
| `ncdu -0 -o /dev/null ~` | 1347.0 ± 4.2 | 7.38 |
| `gdu -npc --db=tmp.db ~` | 1681.5 ± 11.5 | 9.21 |

## Alternatives

* [ncdu](https://dev.yorhel.nl/ncdu) - NCurses based tool written in pure `C` (LTS) or `zig` (Stable)
* [godu](https://github.com/viktomas/godu) - Analyzer with a carousel like user interface
* [dua](https://github.com/Byron/dua-cli) - Tool written in `Rust` with interface similar to gdu (and ncdu)
* [diskus](https://github.com/sharkdp/diskus) - Very simple but very fast tool written in `Rust`
* [duc](https://duc.zevv.nl/) - Collection of tools with many possibilities for inspecting and visualising disk usage
* [dust](https://github.com/bootandy/dust) - Tool written in `Rust` showing tree like structures of disk usage
* [pdu](https://github.com/KSXGitHub/parallel-disk-usage) - Tool written in `Rust` showing tree like structures of disk usage

## Notes

[HDD icon created by Nikita Golubev - Flaticon](https://www.flaticon.com/free-icons/hdd)
