// Package extent tells how much of a file's disk usage is its own, and how
// much it shares with other files: reflinked copies and snapshots on Linux
// (FIEMAP), clones and snapshots on APFS (getattrlist's private size).
// Elsewhere a file's usage is all its own.
package extent
