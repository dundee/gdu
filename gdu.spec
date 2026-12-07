Name:           gdu
Version:        6.0.0
Release:        1
Summary:        Pretty fast disk usage analyzer written in Go

License:        MIT
URL:            https://github.com/dundee/gdu

Source0:        https://github.com/dundee/gdu/archive/refs/tags/v%{version}.tar.gz

BuildRequires:  golang
BuildRequires:  systemd-rpm-macros
BuildRequires:  git

Provides:       %{name} = %{version}

%description
Pretty fast disk usage analyzer written in Go.

%global debug_package %{nil}

%prep
%autosetup -n %{name}-%{version}

%build
export GOINSECURE=go.opencensus.io
GO111MODULE=on CGO_ENABLED=0 go build \
-trimpath \
-buildmode=pie \
-mod=readonly \
-modcacherw \
-ldflags \
"-s -w \
-X 'github.com/dundee/gdu/v6/build.Version=v%{version}' \
-X 'github.com/dundee/gdu/v6/build.User=$(id -u -n)' \
-X 'github.com/dundee/gdu/v6/build.Time=$(LC_ALL=en_US.UTF-8 date)'" \
-o %{name} github.com/dundee/gdu/v6/cmd/gdu

%install
rm -rf $RPM_BUILD_ROOT
install -Dpm 0755 %{name} %{buildroot}%{_bindir}/%{name}
install -Dpm 0755 %{name}.1 $RPM_BUILD_ROOT%{_mandir}/man1/gdu.1

%check

%post

%preun

%files
%{_bindir}/gdu
%{_mandir}/man1/gdu.1.gz

%changelog
* Mon Dec 7 2026 Daniel Milde - 6.0.0-1
- feat!: major version bump by @dundee in #774
- fix!: one database contract, with a completion marker by @dundee in #759
- perf!: shrink the tree nodes by @dundee in #828
- perf!: open the badger database once per run instead of per operation by @dundee in #773
- refactor!: resolve the settings once and build the frontends from them by @dundee in #758
- refactor!: fs.Item only reads the tree by @dundee in #757
- refactor!: move the database drivers out of pkg/analyze by @dundee in #753
- refactor!: keep a small public Go API, and the rest internal by @dundee in #752
- feat: add minimum file size filter by @aminya in #786
- feat: tell on stderr which directories a scan could not read, as du does by @dundee in #763
- feat: add --self-update for binaries from GitHub releases by @dundee in #738
- feat: support --exclusive-size on macOS (APFS clones) by @rofrol in #729
- fix: exit when terminal is gone after shell by @jmichelsen in #823
- fix: keep large inode IDs exact when importing JSON by @pcbeingused33 in #815
- fix: refuse exporting a file path instead of writing it as a directory by @pcbeingused33 in #814
- fix: preserve file paths in top JSON exports by @pcbeingused33 in #805
- fix: apply time filters to direct file scans by @pcbeingused33 in #806
- fix: respect false file flags in imported JSON by @kelpforge in #783
- fix: let --no-cross run on Windows by @MankhongGarden in #784
- fix: show shell completion in help by @aminya in #787
- fix: fix vulnerabilities in Otel by @aminya in #788
- fix: keep empty directories in ZIP archives by @spicysharkco in #792
- fix: accept POSIX character classes in .gitignore patterns by @minilan677-netizen in #794
- fix: clean up dead code and duplication and fix analyzer, TUI, and web UI bugs by @ShivamB25 in #795
- fix: attribute hard links in name order by @tonycoder-hub in #797
- fix: preserve shared size in filtered JSON exports by @pcbeingused33 in #799
- fix: build linux/amd64 release binary as PIE by @dundee in #800
- fix: mark unreadable directories in SQLite exports by @spicysharkco in #777
- fix: show disk usage by default on Windows by @MankhongGarden in #737
- fix: do not ask before quitting when the results are in a database by @dundee in #769
- fix: move to the Linux trash on NFS, FUSE and old kernels too by @dundee in #768
- fix: crashes, hangs and unbounded work: reveal, mouse, archives, file viewer, quitting by @dundee in #766
- fix: choosing a device keeps the user's patterns and leaves out every other mount by @dundee in #765
- fix: ncdu-compatible export, fast .gitignore matching, archive totals, LM Studio rule by @dundee in #762
- fix: require the token on every API request by @dundee in #761
- fix: keep archive entry and imported names inside their directory by @dundee in #760
- fix: --db and -o no longer destroy files, Ctrl keys no longer delete, null config, build constraints by @dundee in #755
- fix: guard the tree with one lock owned by the session by @dundee in #750
- fix: count hard links by device and inode, and keep them counted when a link is removed by @dundee in #749
- fix: resolve every scanned file in one place for all analyzers by @dundee in #746
- fix: badger storage crashes, lost archives and empty exports; a third of the memory by @dundee in #742
- fix: restore --read-from-storage by running scans through one shared session by @dundee in #740
- fix: route every deletion through one guarded deleter by @dundee in #739
- fix: remove custom wait by @dundee in #735
- fix: remove queued items from their own parent by @ShivamB25 in #728
- fix: drop marks when filter rows change by @ShivamB25 in #727
- perf: faster directory reading on Unix and macOS by @dundee in #829
- perf: total directories during the scan into badger by @dundee in #827
- perf: faster scans into SQLite and split sqlite.go by @dundee in #826
- perf: avoid os.Stat alloc in dirStats and duplicate join in walkDir by @dundee in #817
- perf: lazily join entry path in resolveFile by @dundee in #816
- perf: add *File fast path in aggregateDirEntries by @dundee in #818
- perf: pre-normalize file type filter into extension map by @dundee in #819
- perf: avoid allocations in archive extension checks by @dundee in #820
- perf: encode badger records as protobuf instead of gob by @dundee in #743
* Fri Nov 6 2026 Daniel Milde - 5.39.0-1
- feat: add option to configure shell opened with b key by @timbretimber in #722
- feat: add --exclusive-size to report bytes not shared by reflinks by @jamesbraid in #710
- feat: mark unreadable directories in the JSON export by @jamesbraid in #712
- feat: trash for MacOS by @dundee in #698
- feat: highlight files that are safe to clean up by @dundee in #697
- fix: keep tui open after shell exit on windows by @timbretimber in #721
- fix: honor configured sorting in non-interactive listings by @kok-o in #703
- fix: -x does not cross into btrfs subvolumes and snapshots by @simon04 in #711
- fix: mark empty and unreadable top-level directories by @LuisFigueroaG in #716
- fix: use on-disk size for compressed and sparse files on Windows by @nk-batman21 in #713
- fix: clarify export shortcut in quit warning by @voidsipp in #717
- fix: count root-level hard links only once by @mabunemeh in #709
- fix: resolve symlinks in the scanned root for --no-cross by @itssali in #705
- fix: report actual st_blocks for directories (XFS inline dirs) by @shivampwm2020 in #694
- fix: print the displayed item count with --show-item-count by @LuisFigueroaG in #691
- fix: zero disk usage instead of apparent size for online-only files by @AdamMagued in #692
* Mon Oct 5 2026 Daniel Milde - 5.38.0-1
- feat: add -G/--ignore-from-gitignore for .gitignore-style patterns by @TigerZCoder in #673
- feat: quit on second ctrl+c during a scan by @dundee in #665
- feat: allow ctrl+c to quit instead of stopping the scan by @dundee in #664
- feat: allow scanning multiple directories by @dundee in #653
- feat: add --trash-command option by @dundee in #652
- feat: show bar for item count by @dundee in #649
- feat: copy path of selected item to clipboard by @addielaruee in #645
- feat: add treemap to the web UI by @mikhail-angelov in #651
- feat: add delete and reveal actions to the web UI treemap by @mikhail-angelov in #659
- fix: support ino in --output-attrs to preserve hardlinks by @AdamMagued in #686
- fix: escape path separators in generated absolute path alternatives by @TigerZCoder in #672
- fix: honor apparent-size flag in --top ranking by @VXNCXNX in #669
- fix: honor --top and --depth when reading an input file by @VXNCXNX in #668
- fix: skip macOS mounts reached through the Data volume with --no-cross by @anandghegde in #670
- fix: honor --summarize and --depth for stored and archived items by @VXNCXNX in #660
- fix: honor apparent-size flag in depth sort by @VXNCXNX in #630
- fix: include same-filesystem bind mounts with --no-cross by @fzlzjerry in #662
- fix: panic exporting top files from archives or a persistent DB by @VXNCXNX in #631
- fix: prevent export progress from wrapping by @sjh9714 in #646
- fix: StoreDir fixes by @dundee in #644
* Tue Aug 18 2026 Daniel Milde - 5.37.0-1
- feat: add web UI by @dundee in #617
- feat: preview results found so far during a scan (Tab) by @ultranity in #594
- feat: stop scanning and keep partial results by @ShivamB25 in #606
- feat: show symlink target by @yurenchen000 in #612
- feat: move items to XDG trash with D key by @phaethix in #608
- feat: config option to change colors for marked items by @dundee in #566
- feat: load /etc/gdu.yaml as system-wide config by @graysky2 in #567
- feat: show numeric percentage on usage bars by @dundee in #590
- feat: confirm before quitting when a long scan would be lost by @ultranity in #593
- feat: honor block size environment variables by @ShivamB25 in #604
- feat: customize JSON export attributes by @ShivamB25 in #605
- feat: excluding OneDrive online file storage sizes by @tpill90 in #609
- fix: various import, export and analyzer fixes by @dundee and others
* Wed Apr 29 2026 Daniel Milde - 5.36.1-1
- perf: top dir analyzer optimizations by @dundee in #562
- perf: replace progress channel with atomic counters and ticker polling in all analyzers by @dundee in #563
- refactor: analyzers and improve SQLite backend by @dundee in #549
- fix: improve SQLite storage and analyzer implementation by @dundee in #541
* Sun Apr 27 2026 Daniel Milde - 5.36.0-1
- feat: top-dir analyzer for non-interactive mode by @dundee in #557
- feat: implement deletion, JSON encoding, and query optimizations for SQLite storage by @dundee in #536
* Tue Mar 31 2026 Daniel Milde - 5.35.0-1
- feat: show progress bar when analysing the whole disk/partition by @dundee in #523
- feat: print marked items to stdout by @dundee in #528
- feat: add support for browsing tar archives by @dundee in #513
- feat: force interactive mode by @dundee in #533
- fix: create parent dir for sqlite db by @dundee in #511
- fix: use smaller value log file size for 32bit systems by @dundee in #519
- fix: make itemCount 64bit by @dundee in #520
* Mon Mar 9 2026 Daniel Milde - 5.34.0-1
- feat: add interactive file type filtering via -T key by @ShivamB25 in #493
- feat: allow navigating above launch directory by @ShivamB25 in #494
- feat: add --no-view-file flag for interactive viewer (#428) by @ShivamB25 in #496
- fix: enable --show-item-count in non-interactive mode (#431) by @ShivamB25 in #495
- fix: align columns in non-interactive mode by @dundee in #500
- fix: support for sqlite db on all platforms by @dundee in #507
* Sat Feb 14 2026 Daniel Milde - 5.33.0-1
- feat: add SQLite analyzer and some assorted changes by @quetz in #484
- feat: add --archive-browsing flag to show zip/jar files as dirs, add --collapse-path flag to for collapsing single-child directory
- feat: add --depth flag by @sguptasf in #485
- feat: add options to force output units by @shuaixr in #464
- feat: allow excluding file(s) by their type by @AmauMaill in #472
- feat: bump version of go and badger by @joy4eg in #438
- feat: time filters by @Sarke in #425
- feat: bump versions of dependencies by @dundee in #450
- chains by @bingoohuang in #434
- fix: non-deterministic ordering in ParallelAnalyzer by @ShivamB25 in #445
* Sat Nov 22 2025 Daniel Milde - 5.32.0-1
- feat: Add --no-spawn-shell flag to disable shell access by @ShivamB25 in #440
- feat: Add --reverse-sort flag for non-interactive mode by @ShivamB25 in #436
- feat: switch mouse flag name, mimic default ncdu behavior by @shantanugadgil in #420
- feat: bump version of tcell, drop support for Golang 1.22 by @dundee in #432
- fix: make 'no' the default button in delete/empty confirmation dialogs by @ShivamB25 in #437
- fix: reorder --mouse option by @shantanugadgil in #433
- fix: ulikunitz/xz package update to fix vulnerability by @jullianow in #446
- ci: use Golang 1.24.4 by @shantanugadgil in #421
- refactor: struct align by @dundee in #442
- docs: fix link to configuration.md by @joliss in #392
* Fri Jun 6 2025 Daniel Milde - 5.31.0-1
- feat: relative path ignore support by @s0up4200 in #398
- feat: Add support showing size of absent git-annexed files by @stv0g in #404
- fix: ctrl_z corruption #253 by @yurenchen000 in #406
- fix: item count for --show-item-count by @dundee in #416
- fix: automatically run non-interactive when related flag set by @dundee in #418
* Tue Feb 4 2025 - Danie de Jager - 5.30.1-2
- fix: set "GOINSECURE=go.opencensus.io"
* Mon Dec 30 2024 Daniel Milde - 5.30.1-1
- fix: set default colors when config file does not exist
* Mon Dec 30 2024 Daniel Milde - 5.30.0-1
- feat: show top largest files using -t or --top option in #391
- feat: introduce more style options in #396
* Mon Jun 17 2024 Daniel Milde - 5.29.0-1
- feat: support for reading gzip, bzip2 and xz files by @dundee in #363
- feat: add --show-mtime (-M) option by @dundee in #350
- feat: add option --no-unicode to disable unicode symbols by @dundee in #362
- fix: division by zero error in formatFileRow by @xroberx in #359
* Sun Apr 21 2024 Danie de Jager - 5.28.0-1
- feat: delete/empty items in background by @dundee in #336
- feat: add --show-item-count (-C) option by @ramgp in #332
- feat: add --no-delete option by @ramgp in #333
- feat: ignore item by pressing I by @dundee in #345
- feat: delete directory items in parallel by @dundee in #340
- feat: add --sequential option for sequential scanning by @dundee in #322
* Sun Feb 18 2024 Danie de Jager - 5.27.0-1
- feat: export in interactive mode by @kadogo in #298
- feat: handle vim-style navigation in confirmation by @samihda in #283
- fix: panic with Interface Conversion Nil Error by @ShivamB25 in #274
- fix: Enter key properly working when reading analysis from file by @dundee in #312
- fix: check if type matches for selected device by @dundee in #318
- ci: package gdu in docker container by @rare-magma in #313
- ci: add values for building gdu with tito by @daniejstriata in #288
- ci: change Winget Releaser job to ubuntu-latest by @sitiom in #271
* Tue Feb 13 2024 Danie de Jager - 5.26.0-1
- feat: use key-value store for analysis data in #297
- feat: use profile-guided optimization in #286
* Fri Dec 1 2023 Danie de Jager - 5.25.0-2
- Improved SPEC to build on AL2023.
* Tue Jun 6 2023 Danie de Jager - 5.25.0-1
- feat: use unicode block elements in size bar in #255
* Thu Jun 1 2023 Danie de Jager - 5.24.0-1
- feat: add ctrl+z for job control by @yurenchen000 in #250
- feat: upgrade dependencies by @dundee in #252
* Thu May 11 2023 Danie de Jager - 5.23.0-2
- Compiled with golang 1.19.9
* Tue Apr 11 2023 Danie de Jager - 5.23.0-1
- feat: added configuration option to change CWD when browsing directories by @leapfog in #230
- fix: do not show help modal when confirm modal is already opened by @dundee in #237
* Mon Feb 6 2023 Danie de Jager - 5.22.0-1
- feat: added option to follow symlinks in #206
- fix: ignore mouse events when modal is opened in #205
- Updated SPEC file used for rpm creation by @daniejstriata in #198
* Mon Jan 9 2023 Danie de Jager - 5.21.1-2
- updated SPEC file to support builds on Fedora
* Mon Jan 9 2023 Danie de Jager - 5.21.1-1
- fix: correct open command for Win
* Wed Jan 4 2023 Danie de Jager - 5.21.0-1
- feat: mark multiple items for deletion by @dundee in #193
- feat: move cursor to next row when marked by @dundee in #194
- Use GNU tar on Darwin to fix build error by @sryze in #188
* Mon Oct 24 2022 Danie de Jager - 5.20.0-1
- feat: set default sorting using config option
- feat: open file or directory in external program
- fix: check reference type
* Wed Sep 28 2022 Danie de Jager - 5.19.0-1
- feat: upgrade all dependencies
- feat: bump go version to 1.18
- feat: format negative numbers correctly
- feat: try to read config from ~/.config/gdu/gdu.yaml first
- test: export formatting
- docs: config file default locations
* Sun Sep 18 2022 Danie de Jager - 5.18.1-1
- fix: correct config file option regex
- fix: read non-default config file properly in #175
- feat: crop current item path to 70 chars in #173
- feat: show elapsed time in progress modal
- feat: configuration option for setting maximum length of the path for current item in the progress modal in #174
* Tue Sep 13 2022 Danie de Jager - 5.17.1-1
- fix: nul log file for Windows (#171)
- fix: increase the vertical size of the progress modal (#172)
- feat: added possibility to change text and background color of the selected row by @dundee in #170
* Thu Sep 8 2022 Danie de Jager - 5.16.0-1
- feat: support for reading (and writing) configuration to YAML file
- feat: initial mouse support by @dundee in #165
- add mtime for Windows by @mcoret in #157
- openbsd fixes by @dundee in #164
* Wed Aug 10 2022 Danie de Jager - 5.15.0-1
- feat: show sizes as raw numbers without prefixes by @dundee in #147
- feat: natural sorting by @dundee in #156
- fix: honor --summarize when reading analysis by @Riatre in #149
- fix: upgrade dependencies by @phanirithvij in #153
- ci: generate release tarballs with vendor directory by @CyberTailor in #148
* Mon Jul 18 2022 Danie de Jager - 5.14.0-2
* Thu May 26 2022 Danie de Jager - 5.14.0-1
- sort items by name if usage/size/count is the same (#143)
* Mon Feb 21 2022 Danie de Jager - 5.13.2
- able to go back to devices list from analyzed directory
* Thu Feb 10 2022 Danie de Jager - 5.13.1
- properly count only the first hard link size on a rescan
- do not panic if path does not start with a slash
* Sat Jan 29 2022 Danie de Jager - 5.13.0-1
- lower memory usage
- possibility to toggle between bar graph relative to the size of the directory or the biggest file
- added option --si for showing sizes with decimal SI prefixes
- fixed freeze when r key binding is being hold
* Tue Dec 14 2021 Danie de Jager - 5.12.1-1
- Bump to 5.12.1-1
- fixed listing devices on NetBSD
- escape file names (#111)
- fixed filtering
* Fri Dec 3 2021 Danie de Jager - 5.12.0-1
- Bump to 5.12.0-1
* Fri Dec 3 2021 Danie de Jager - 5.11.0-2
- Compile with go 1.17.4
* Sun Nov 28 2021 Danie de Jager - 5.11.0-1
- Bump to 5.11.0
* Tue Nov 23 2021 Danie de Jager - 5.10.1-1
- Bump to 5.10.1
* Wed Nov 10 2021 Danie de Jager - 5.10.0-1
- Bump to 5.10.01
* Mon Oct 25 2021 Danie de Jager - 5.9.0-1
- Bump to 5.9.0
* Mon Sep 27 2021 Danie de Jager - 5.8.1-2
- Remove pandoc requirement.
* Sun Sep 26 2021 Danie de Jager - 5.8.1-1
- Bump to 5.8.1
* Thu Sep 23 2021 Danie de Jager - 5.8.0-2
- Bump to 5.8.0
* Tue Sep 7 2021 Danie de Jager - 5.7.0-1
- Bump to 5.7.0
* Sat Aug 28 2021 Danie de Jager - 5.6.2-1
- Bump to 5.6.2
- Compiled with go 1.17
* Fri Aug 27 2021 Danie de Jager - 5.6.1-1
- Bump to 5.6.1
* Mon Aug 23 2021 Danie de Jager - 5.6.0-1
- Bump to 5.6.0
* Fri Aug 13 2021 Danie de Jager - 5.5.0-2
- Compiled with go 1.16.7
* Mon Aug 2 2021 Danie de Jager - 5.5.0-1
- Bump to 5.5.0
* Mon Jul 26 2021 Danie de Jager - 5.4.0-1
- Bump to 5.4.0
* Thu Jul 22 2021 Danie de Jager - 5.3.0-2
- First release
