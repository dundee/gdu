package analyze

import (
	"context"
	"database/sql"
	"log/slog"
	"sync/atomic"
)

// SqliteAnalyzer implements Analyzer using SQLite storage
type SqliteAnalyzer struct {
	BaseAnalyzer
	storage *SqliteStorage
	// failed is set when a write of the scan fails
	failed atomic.Bool
}

// NewSqliteAnalyzer returns an analyzer storing its results in the SQLite
// database db, and creates its tables there when missing. The analyzer owns
// db: it closes it when creating the tables fails.
//
// Package github.com/dundee/gdu/v6/pkg/analyze/sqlite opens the database
// with an SQLite driver and creates the analyzer.
func NewSqliteAnalyzer(db *sql.DB) (*SqliteAnalyzer, error) {
	storage, err := newSqliteStorage(db)
	if err != nil {
		return nil, err
	}

	a := &SqliteAnalyzer{
		storage: storage,
	}
	a.Init()
	return a, nil
}

// Close closes the database, as Database says.
func (a *SqliteAnalyzer) Close() error {
	return a.storage.Close()
}

// LoadAnalysis returns the analysis of path stored in the database by an
// earlier scan, as Database says.
func (a *SqliteAnalyzer) LoadAnalysis(path string) (Node, error) {
	if err := checkAnalysis(a.storage, sqliteFormat, path); err != nil {
		return nil, err
	}
	root, err := a.storage.GetRootItem()
	if err != nil {
		return nil, err
	}
	return root, nil
}

// AnalyzeDir scans path into the database, replacing whatever it held, as
// Database says. The totals are stored as the scan goes.
func (a *SqliteAnalyzer) AnalyzeDir(ctx context.Context, path string, opts Options) Node {
	s := a.begin(ctx, opts)
	a.failed.Store(false)

	// recorded first, so that the database is never taken for holding a
	// complete analysis while it is being replaced
	if err := beginAnalysis(a.storage, sqliteFormat, path); err != nil {
		slog.Warn("recording the analysis", "path", path, "err", err)
		a.failed.Store(true)
	}
	if err := a.storage.ClearItems(); err != nil {
		slog.Warn("clearing items", "err", err)
		a.failed.Store(true)
	}
	if err := a.storage.SetMetadata("top_dir_path", path); err != nil {
		slog.Warn("storing metadata", "err", err)
		a.failed.Store(true)
	}

	// Start bulk insert transaction
	if err := a.storage.BeginBulkInsert(); err != nil {
		slog.Warn("starting bulk insert", "err", err)
		a.failed.Store(true)
	}

	writer := startSqliteWriter(a.storage, &a.failed)
	sink := &sqliteSink{a: a, scan: s, writer: writer, links: map[inodeKey]sqliteLink{}}
	root := walkTree[*sqliteDir](&a.BaseAnalyzer, s, sink, path, true)
	if root != nil {
		// a directory is stored when it is added to its parent, and the
		// scanned root has none
		writer.write([]sqliteRow{root.row()})
	}
	writer.close()

	if err := sink.countLinks(); err != nil {
		slog.Warn("counting hard links", "err", err)
		a.failed.Store(true)
	}

	// Commit bulk insert transaction
	if err := a.storage.EndBulkInsert(); err != nil {
		slog.Warn("committing bulk insert", "err", err)
		a.failed.Store(true)
	}

	if root == nil {
		return nil
	}
	if err := endAnalysis(a.storage, sqliteFormat, path, s.isCancelled(), a.failed.Load()); err != nil {
		slog.Warn("recording the analysis", "path", path, "err", err)
	}
	return root.item
}
