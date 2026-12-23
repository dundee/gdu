package analyze

import (
	"log/slog"
	"strings"
	"sync/atomic"
	"time"
)

// sqliteRow is a row of the items table written by a scan, which gives every
// row its id.
type sqliteRow struct {
	id int64
	// parentID is 0 for the scanned root, which has no parent
	parentID  int64
	name      string
	isDir     bool
	size      int64
	usage     int64
	mtime     time.Time
	itemCount int64
	mli       uint64
	flag      rune
}

// sqliteRowColumns is the number of columns a sqliteRow fills.
const sqliteRowColumns = 10

// sqliteBatchRows is the number of rows a scan inserts in one statement. Its
// parameters stay far below SQLite's limit of 32766 per statement.
const sqliteBatchRows = 128

// insertRowsQuery returns the statement inserting n rows.
func insertRowsQuery(n int) string {
	var b strings.Builder
	b.WriteString(`INSERT INTO items (id, parent_id, name, is_dir, size, usage, mtime, item_count, mli, flag) VALUES `)
	for i := range n {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	}
	return b.String()
}

// appendArgs appends the values of the columns of the row to args.
func (r *sqliteRow) appendArgs(args []any) []any {
	var parentID any
	if r.parentID != 0 {
		parentID = r.parentID
	}
	return append(args,
		r.id, parentID, r.name, boolInt(r.isDir), r.size, r.usage, r.mtime.Unix(), r.itemCount, sqliteInode(r.mli), string(r.flag),
	)
}

// sqliteWriter inserts the rows of a scan from a goroutine of its own, many in
// a statement. The goroutines walking the scan hand it their rows and go on,
// rather than waiting for one another to insert theirs: the bulk insert
// transaction takes one statement at a time.
type sqliteWriter struct {
	storage *SqliteStorage
	// failed is set when inserting rows fails
	failed *atomic.Bool
	rows   chan []sqliteRow
	done   chan struct{}
}

// sqliteWriterQueue is the number of handed rows the writer may be behind
// with before the goroutines handing it more wait.
const sqliteWriterQueue = 256

func startSqliteWriter(storage *SqliteStorage, failed *atomic.Bool) *sqliteWriter {
	w := &sqliteWriter{
		storage: storage,
		failed:  failed,
		rows:    make(chan []sqliteRow, sqliteWriterQueue),
		done:    make(chan struct{}),
	}
	go w.run()
	return w
}

// write hands rows to the writer, which owns them from then on.
func (w *sqliteWriter) write(rows []sqliteRow) {
	if len(rows) > 0 {
		w.rows <- rows
	}
}

// close inserts the rows handed to the writer and not inserted yet, and
// stops it.
func (w *sqliteWriter) close() {
	close(w.rows)
	<-w.done
}

func (w *sqliteWriter) run() {
	defer close(w.done)
	pending := make([]sqliteRow, 0, 2*sqliteBatchRows)
	for rows := range w.rows {
		pending = append(pending, rows...)
		if len(pending) >= sqliteBatchRows {
			full := len(pending) / sqliteBatchRows * sqliteBatchRows
			w.insert(pending[:full])
			pending = append(pending[:0], pending[full:]...)
		}
	}
	w.insert(pending)
}

func (w *sqliteWriter) insert(rows []sqliteRow) {
	if len(rows) == 0 {
		return
	}
	if err := w.storage.insertRows(rows); err != nil {
		w.failed.Store(true)
		slog.Warn("storing items", "parent", rows[0].parentID, "err", err)
	}
}
