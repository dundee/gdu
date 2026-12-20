# Context

Glossary for gdu. Terms only — no implementation detail, no decisions.
Architectural decisions live in [`docs/adr/`](docs/adr/).

## Item

Anything gdu can put on a row: a file or a directory. Devices are not items —
they are listed by a separate screen with their own vocabulary.

## Scanned root

A directory named on the command line, i.e. one of the starting points of a
scan. There can be more than one. Scanned roots are labelled by their absolute
path, unlike every other item, which is labelled by its base name.

## Virtual top level directory

The synthetic directory that holds the scanned roots when there is more than
one, so that they can be listed, sorted and compared as siblings. It is not an
item on any filesystem and has no path; every other directory gdu shows does.

## Stopped scan

A scan the user told to schedule no new work, whose results found so far are
kept and browsed as if the scan had finished. Distinct from an abandoned scan,
where the user quits gdu and the results are discarded.

## Stored analysis

The analysis of a scanned root kept in a database, which a later run loads
instead of scanning again. It is **complete**, **stopped** (that of a stopped
scan, kept like one), or **incomplete**: its scan never ended, as when gdu was
killed, or failed to store part of it. An incomplete analysis is not loaded.

## Snapshot

A nested btrfs subvolume that is not mounted, such as those snapper and
timeshift make. It shares its data with the original, so a scan lists it as an
empty item flagged `S` and does not count it. Entering it scans it as its own
scope: data shared between snapshots is counted once, by the first one that
references it, and none of it counts toward the rest of the disk. Snapshots are
read-only, so nothing in one can be deleted.

## Apparent size

The size an item claims to be, i.e. the length of its contents.

## Disk usage

The space an item actually occupies on disk, i.e. its allocated blocks. Differs
from apparent size for sparse files, for files smaller than a block, and for
hard-linked files.

Apparent size and disk usage are interchangeable *metrics*: exactly one of them
is displayed at a time, and the user switches between them.

## Exclusive size

The part of a file's disk usage that it does not share with any other file
(through reflinks, deduplication or snapshots), i.e. what deleting it would
free. When asked for, it takes the place of disk usage everywhere disk usage
is shown. The rest of the file's data is its **shared size**.

## Hard-linked file

A file reachable through several links, identified by its device and inode
number together, as inode numbers repeat across filesystems. Every link is an
item of its own, but the file's size and disk usage are counted once in the
totals, through the first link met. Removing a link frees nothing while
another is left; the file is then counted through the next one.

## Displayed item count

The number of items a row reports.

- For a **directory**: the number of items (files and subdirectories,
  recursively) contained in its tree, **not counting the directory itself**.
- For a **file**: 1 — a file counts itself.

The asymmetry is deliberate. A file row reports the one file it stands for; a
directory row reports what is inside it. A consequence is that an empty
directory reports 0 while a file reports 1.

This is the authoritative count: it is what every frontend renders, and what
ordering by item count sorts on, so the number on screen and the ordering
always agree. It is distinct from the raw internal count, which includes the
directory itself.

## Size bar

The horizontal bar drawn on each row to show that item's magnitude relative to
its siblings, measured in the currently displayed size metric (apparent size or
disk usage).

## Count bar

The horizontal bar drawn on each row to show that item's displayed item count
relative to its siblings. Optional, and only meaningful alongside the item
count column.

## Bar denominator

What a bar is measured against. Two modes, applying to every bar alike:

- **Sum of siblings** (default) — each row's bar shows its share of the total,
  so a full row of bars accounts for 100%.
- **Largest sibling** — the biggest sibling fills the bar and everything else
  is drawn in proportion to it.

Rows the user has ignored are excluded from the denominator and draw an empty
bar.

## Projection

A way of coloring (and, for one projection, regrouping) the web UI treemap
other than by location. Area always stays the item's size; a projection only
changes what the color says.

## Cleanup candidate

An item that is likely safe to remove to free space, because a tool can
regenerate or re-download it. A directory that is a candidate is a unit: the
items inside it show its category, but they are not candidates of their own,
its space is counted once, and the "By category" projection lists only the
unit. A matched directory that holds an excluded path, or a path a more
specific rule matches, is split instead: its children become the units, so
deleting any candidate never takes an excluded item with it.

## Classification

Finding the cleanup candidates of the scanned tree and the space they take
per directory. It runs in the background once a scan ends or the tree
changes; the cleanup projections fill in when it is done.

## Category

What kind of cleanup candidate an item is: build artifact, package cache, app
cache, SDK or toolchain, ML model, installer or archive, or git-ignored.

## Confidence

How safe removing a cleanup candidate is: **safe** (regenerated on demand) or
**review** (probably unneeded, but may hold the only copy of something or need
its own tool to be removed cleanly).
