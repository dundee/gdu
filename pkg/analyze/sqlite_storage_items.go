package analyze

import (
	"database/sql"
	"database/sql/driver"
	"fmt"
	"log/slog"
	"time"
)

// sqliteInode is an inode number as SQLite stores it. Its integers are signed,
// so a number of 2^63 or more, which filesystems such as mergerfs make up by
// hashing, is stored as the negative integer of the same bits.
type sqliteInode uint64

// Value implements driver.Valuer.
func (i sqliteInode) Value() (driver.Value, error) {
	return int64(i), nil
}

// Scan implements sql.Scanner.
func (i *sqliteInode) Scan(src any) error {
	value, ok := src.(int64)
	if !ok {
		return fmt.Errorf("inode number stored as %T", src)
	}
	*i = sqliteInode(value)
	return nil
}

// GetRootItem returns the root item (item with no parent)
func (s *SqliteStorage) GetRootItem() (*SqliteItem, error) {
	s.m.RLock()
	defer s.m.RUnlock()

	item := &SqliteItem{storage: s}
	var parentID sql.NullInt64
	var isDirInt int
	var mtimeUnix int64
	var flag string

	err := s.db.QueryRow(
		`SELECT id, parent_id, name, is_dir, size, usage, mtime, item_count, mli, flag
		 FROM items WHERE parent_id IS NULL LIMIT 1`,
	).Scan(
		&item.id, &parentID, &item.name, &isDirInt,
		&item.size, &item.usage, &mtimeUnix, &item.itemCount,
		(*sqliteInode)(&item.mli), &flag,
	)
	if err != nil {
		return nil, err
	}

	item.isDir = isDirInt == 1
	item.mtime = time.Unix(mtimeUnix, 0)
	if flag != "" {
		item.flag = rune(flag[0])
	} else {
		item.flag = ' '
	}

	return item, nil
}

// execer runs statements in the bulk insert transaction when one is open,
// and on the database otherwise.
type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
	Prepare(query string) (*sql.Stmt, error)
}

// InsertItem inserts a file/directory item into the database
func (s *SqliteStorage) InsertItem(
	parentID *int64, name string, isDir bool, size, usage int64, mtime time.Time, itemCount int64, mli uint64, flag rune,
) (int64, error) {
	s.m.Lock()
	defer s.m.Unlock()
	result, err := s.execer().Exec(
		`INSERT INTO items (parent_id, name, is_dir, size, usage, mtime, item_count, mli, flag)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		parentID, name, boolInt(isDir), size, usage, mtime.Unix(), itemCount, sqliteInode(mli), string(flag),
	)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

// UpdateItem updates an existing item's stats
func (s *SqliteStorage) UpdateItem(id, size, usage, itemCount int64, mtime time.Time, flag rune) error {
	s.m.Lock()
	defer s.m.Unlock()
	_, err := s.execer().Exec(
		`UPDATE items SET size = ?, usage = ?, item_count = ?, mtime = ?, flag = ? WHERE id = ?`,
		size, usage, itemCount, mtime.Unix(), string(flag), id,
	)
	return err
}

// execer returns the bulk insert transaction when one is open, and the
// database otherwise. The caller holds s.m.
func (s *SqliteStorage) execer() execer {
	if s.tx != nil {
		return s.tx
	}
	return s.db
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// insertRows inserts the rows of a scan, sqliteBatchRows in a statement, in
// the bulk insert transaction when one is open.
func (s *SqliteStorage) insertRows(rows []sqliteRow) error {
	s.m.Lock()
	defer s.m.Unlock()
	args := make([]any, 0, sqliteRowColumns*min(len(rows), sqliteBatchRows))
	for len(rows) > 0 {
		n := min(len(rows), sqliteBatchRows)
		args = args[:0]
		for i := range rows[:n] {
			args = rows[i].appendArgs(args)
		}
		var err error
		if n == sqliteBatchRows && s.batchStmt != nil {
			_, err = s.batchStmt.Exec(args...)
		} else {
			_, err = s.execer().Exec(insertRowsQuery(n), args...)
		}
		if err != nil {
			return err
		}
		rows = rows[n:]
	}
	return nil
}

// addSizes adds the deltas, keyed by item id, to the sizes of the items, in
// the bulk insert transaction when one is open.
func (s *SqliteStorage) addSizes(deltas map[int64]linkDelta) error {
	s.m.Lock()
	defer s.m.Unlock()
	stmt, err := s.execer().Prepare(`UPDATE items SET size = size + ?, usage = usage + ? WHERE id = ?`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for id, delta := range deltas {
		if _, err := stmt.Exec(delta.size, delta.usage, id); err != nil {
			return err
		}
	}
	return nil
}

// deleteItemTree removes an item and all its descendants from the database within the given transaction.
func (s *SqliteStorage) deleteItemTree(tx *sql.Tx, id int64) error {
	query := `
	WITH RECURSIVE to_delete(id) AS (
		SELECT ?
		UNION ALL
		SELECT items.id FROM items JOIN to_delete ON items.parent_id = to_delete.id
	)
	DELETE FROM items WHERE id IN (SELECT id FROM to_delete)
	`
	_, err := tx.Exec(query, id)
	return err
}

func (s *SqliteStorage) withTx(fn func(*sql.Tx) error) error {
	s.m.Lock()
	defer s.m.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		if rollbackErr := tx.Rollback(); rollbackErr != nil {
			slog.Error("rolling back transaction", "err", rollbackErr)
		}
		return err
	}
	return tx.Commit()
}

func updateAncestors(tx *sql.Tx, id, sizeDelta, usageDelta, itemCountDelta int64) error {
	const query = `
	WITH RECURSIVE ancestors(id, parent_id) AS (
		SELECT parent_id, NULL FROM items WHERE id = ?
		UNION ALL
		SELECT i.parent_id, NULL FROM items i JOIN ancestors a ON i.id = a.id WHERE i.parent_id IS NOT NULL
	)
	UPDATE items
	SET size = size - ?, usage = usage - ?, item_count = item_count - ?
	WHERE id IN (SELECT id FROM ancestors)
	`
	_, err := tx.Exec(query, id, sizeDelta, usageDelta, itemCountDelta)
	return err
}

// RemoveItemAndUpdateStats removes an item and updates all its ancestors' stats in the database
func (s *SqliteStorage) RemoveItemAndUpdateStats(id, size, usage, itemCount int64) error {
	return s.withTx(func(tx *sql.Tx) error {
		if err := updateAncestors(tx, id, size, usage, itemCount); err != nil {
			return err
		}
		return s.deleteItemTree(tx, id)
	})
}

// replaceItemAndUpdateStats updates one item row and subtracts the given
// deltas from all of its ancestors in a single transaction.
func (s *SqliteStorage) replaceItemAndUpdateStats(
	id int64,
	name string,
	size, usage, itemCount int64,
	mtime time.Time,
	flag rune,
	sizeDelta, usageDelta, itemCountDelta int64,
) error {
	return s.withTx(func(tx *sql.Tx) error {
		if err := updateAncestors(tx, id, sizeDelta, usageDelta, itemCountDelta); err != nil {
			return err
		}
		_, err := tx.Exec(
			`UPDATE items SET name = ?, size = ?, usage = ?, item_count = ?, mtime = ?, flag = ? WHERE id = ?`,
			name, size, usage, itemCount, mtime.Unix(), string(flag), id,
		)
		return err
	})
}

// GetChildByName returns a child item by its name and parent ID
func (s *SqliteStorage) GetChildByName(parentID int64, name string) (*SqliteItem, error) {
	s.m.RLock()
	defer s.m.RUnlock()

	item := &SqliteItem{storage: s}
	var pID sql.NullInt64
	var isDirInt int
	var mtimeUnix int64
	var flag string

	err := s.db.QueryRow(
		`SELECT id, parent_id, name, is_dir, size, usage, mtime, item_count, mli, flag
		 FROM items WHERE parent_id = ? AND name = ? LIMIT 1`,
		parentID, name,
	).Scan(
		&item.id, &pID, &item.name, &isDirInt,
		&item.size, &item.usage, &mtimeUnix, &item.itemCount,
		(*sqliteInode)(&item.mli), &flag,
	)
	if err != nil {
		return nil, err
	}

	if pID.Valid {
		item.parentID = &pID.Int64
	}
	item.isDir = isDirInt == 1
	item.mtime = time.Unix(mtimeUnix, 0)
	if flag != "" {
		item.flag = rune(flag[0])
	} else {
		item.flag = ' '
	}

	return item, nil
}

// GetChildren returns all children of a given parent ID
func (s *SqliteStorage) GetChildren(parentID int64) ([]*SqliteItem, error) {
	s.m.RLock()
	defer s.m.RUnlock()

	rows, err := s.db.Query(
		`SELECT id, parent_id, name, is_dir, size, usage, mtime, item_count, mli, flag
		 FROM items WHERE parent_id = ?`,
		parentID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []*SqliteItem
	for rows.Next() {
		item := &SqliteItem{storage: s}
		var parentID sql.NullInt64
		var isDirInt int
		var mtimeUnix int64
		var flag string

		err := rows.Scan(
			&item.id, &parentID, &item.name, &isDirInt,
			&item.size, &item.usage, &mtimeUnix, &item.itemCount,
			(*sqliteInode)(&item.mli), &flag,
		)
		if err != nil {
			return nil, err
		}

		if parentID.Valid {
			item.parentID = &parentID.Int64
		}
		item.isDir = isDirInt == 1
		item.mtime = time.Unix(mtimeUnix, 0)
		if flag != "" {
			item.flag = rune(flag[0])
		} else {
			item.flag = ' '
		}
		items = append(items, item)
	}

	return items, rows.Err()
}

// GetItemByID returns an item by its ID
func (s *SqliteStorage) GetItemByID(id int64) (*SqliteItem, error) {
	s.m.RLock()
	defer s.m.RUnlock()

	item := &SqliteItem{storage: s}
	var parentID sql.NullInt64
	var isDirInt int
	var mtimeUnix int64
	var flag string

	err := s.db.QueryRow(
		`SELECT id, parent_id, name, is_dir, size, usage, mtime, item_count, mli, flag
		 FROM items WHERE id = ?`,
		id,
	).Scan(
		&item.id, &parentID, &item.name, &isDirInt,
		&item.size, &item.usage, &mtimeUnix, &item.itemCount,
		(*sqliteInode)(&item.mli), &flag,
	)
	if err != nil {
		return nil, err
	}

	if parentID.Valid {
		item.parentID = &parentID.Int64
	}
	item.isDir = isDirInt == 1
	item.mtime = time.Unix(mtimeUnix, 0)
	if flag != "" {
		item.flag = rune(flag[0])
	} else {
		item.flag = ' '
	}

	return item, nil
}
