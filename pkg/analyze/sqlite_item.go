package analyze

import (
	"fmt"
	"io"
	"iter"
	"log/slog"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/dundee/gdu/v6/pkg/fs"
)

// SqliteItem represents a file or directory stored in SQLite
type SqliteItem struct {
	storage   *SqliteStorage
	id        int64
	parentID  *int64
	name      string
	isDir     bool
	size      int64
	usage     int64
	mtime     time.Time
	itemCount int64
	mli       uint64
	flag      rune
	parent    fs.Item
	m         sync.RWMutex
}

// GetPath returns the full path of the item
func (i *SqliteItem) GetPath() string {
	parent := i.GetParent()
	if parent != nil {
		return filepath.Join(parent.GetPath(), i.name)
	}
	// For root item, get basePath from metadata
	basePath, err := i.storage.GetMetadata("top_dir_path")
	if err != nil {
		return i.name
	}
	return filepath.Join(filepath.Dir(basePath), i.name)
}

// GetName returns the name of the item
func (i *SqliteItem) GetName() string {
	return i.name
}

// GetFlag returns the flag of the item
func (i *SqliteItem) GetFlag() rune {
	return i.flag
}

// IsDir returns true if the item is a directory
func (i *SqliteItem) IsDir() bool {
	return i.isDir
}

// GetSize returns the apparent size
func (i *SqliteItem) GetSize() int64 {
	i.m.RLock()
	defer i.m.RUnlock()
	return i.size
}

// GetType returns the type of the item
func (i *SqliteItem) GetType() string {
	if i.isDir {
		return dirType
	}
	if i.flag == '@' {
		return "Other"
	}
	return "File"
}

// GetUsage returns the disk usage
func (i *SqliteItem) GetUsage() int64 {
	i.m.RLock()
	defer i.m.RUnlock()
	return i.usage
}

// GetMtime returns the modification time
func (i *SqliteItem) GetMtime() time.Time {
	i.m.RLock()
	defer i.m.RUnlock()
	return i.mtime
}

// GetItemCount returns the item count
func (i *SqliteItem) GetItemCount() int64 {
	i.m.RLock()
	defer i.m.RUnlock()
	return i.itemCount
}

// GetParent returns the parent item
func (i *SqliteItem) GetParent() fs.Item {
	i.m.RLock()
	if i.parent != nil {
		defer i.m.RUnlock()
		return i.parent
	}
	if i.parentID == nil {
		defer i.m.RUnlock()
		return nil
	}
	i.m.RUnlock()

	parent, err := i.storage.GetItemByID(*i.parentID)
	if err != nil {
		slog.Warn("loading parent", "id", *i.parentID, "err", err)
		return nil
	}

	i.m.Lock()
	defer i.m.Unlock()
	if i.parent == nil {
		i.parent = parent
	}
	return i.parent
}

// SetParent sets the parent item
func (i *SqliteItem) SetParent(parent fs.Item) {
	i.m.Lock()
	i.parent = parent
	i.m.Unlock()
}

// GetParentLocked returns the in-memory parent without hitting the database.
func (i *SqliteItem) GetParentLocked() *SqliteItem {
	i.m.RLock()
	parent, _ := i.parent.(*SqliteItem)
	i.m.RUnlock()
	return parent
}

// GetMultiLinkedInode returns the multi-linked inode number
func (i *SqliteItem) GetMultiLinkedInode() uint64 {
	return i.mli
}

// EncodeJSON encodes the item to JSON
func (i *SqliteItem) EncodeJSON(writer io.Writer, topLevel bool, attributes fs.JSONAttributes) error {
	if i.isDir {
		return i.encodeDirJSON(writer, topLevel, attributes)
	}
	return i.encodeFileJSON(writer, attributes)
}

func (i *SqliteItem) encodeDirJSON(writer io.Writer, topLevel bool, attributes fs.JSONAttributes) error {
	buff := make([]byte, 0, 128)
	buff = append(buff, `[{"name":`...)

	name := i.GetName()
	if topLevel {
		name = i.GetPath()
	}
	if err := addString(&buff, name); err != nil {
		return err
	}

	children, err := i.storage.GetChildren(i.id)
	if err != nil {
		return err
	}
	// the database keeps the totals only: the directory's own usage is
	// what its entries leave of its total, a hard-linked file being stored
	// with no usage where it is not counted
	ownUsage := i.GetUsage()
	for _, child := range children {
		ownUsage -= child.GetUsage()
	}
	buff = appendDirSizes(buff, attributes, max(ownUsage, 0), i.GetSize(), i.GetUsage(), i.GetItemCount())
	if attributes.Includes("mtime") && !i.GetMtime().IsZero() {
		buff = append(buff, `,"mtime":`...)
		buff = strconv.AppendInt(buff, i.GetMtime().Unix(), 10)
	}
	if i.flag == '!' {
		buff = append(buff, `,"read_error":true`...)
	}
	buff = appendArchiveType(buff, i.flag)

	buff = append(buff, '}')

	if len(children) > 0 {
		buff = append(buff, ',')
	}
	buff = append(buff, '\n')

	if _, err := writer.Write(buff); err != nil {
		return err
	}

	for idx, child := range children {
		if idx > 0 {
			if _, err := writer.Write([]byte(",\n")); err != nil {
				return err
			}
		}
		child.parent = i
		if err := child.EncodeJSON(writer, false, attributes); err != nil {
			return err
		}
	}

	if _, err := writer.Write([]byte("]")); err != nil {
		return err
	}
	return nil
}

func (i *SqliteItem) encodeFileJSON(writer io.Writer, attributes fs.JSONAttributes) error {
	buff := make([]byte, 0, 128)
	buff = append(buff, `{"name":`...)
	if err := addString(&buff, i.GetName()); err != nil {
		return err
	}
	if attributes.Includes("asize") && i.GetSize() > 0 {
		buff = append(buff, `,"asize":`...)
		buff = strconv.AppendInt(buff, i.GetSize(), 10)
	}
	if attributes.Includes("dsize") && i.GetUsage() > 0 {
		buff = append(buff, `,"dsize":`...)
		buff = strconv.AppendInt(buff, i.GetUsage(), 10)
	}
	if attributes.Includes("mtime") && !i.GetMtime().IsZero() {
		buff = append(buff, `,"mtime":`...)
		buff = strconv.AppendInt(buff, i.GetMtime().Unix(), 10)
	}

	if attributes.Includes("notreg") && i.flag == '@' {
		buff = append(buff, `,"notreg":true`...)
	}
	if attributes.Includes("ino") && i.flag == 'H' {
		buff = append(buff, `,"ino":`...)
		buff = strconv.AppendUint(buff, i.mli, 10)
		buff = append(buff, `,"hlnkc":true`...)
	}

	buff = append(buff, '}')

	if _, err := writer.Write(buff); err != nil {
		return err
	}
	return nil
}

// itemStats returns item statistics - hard links already handled during scan
func (i *SqliteItem) itemStats(*fs.HardLinks, bool) (itemCount, size, usage int64) {
	return i.itemCount, i.size, i.usage
}

// UpdateStats does nothing for SqliteItem: the totals are computed, and hard
// links counted once, during the scan.
func (i *SqliteItem) UpdateStats(bool) *fs.HardLinks { return nil }

// AddFile adds a child file (no-op for SQLite items - children are in DB)
func (i *SqliteItem) AddFile(item fs.Item) {
	// Children are stored in database via parent_id relationship
}

// GetFiles returns children as a sorted iterator
func (i *SqliteItem) GetFiles(sortBy fs.SortBy, order fs.SortOrder) iter.Seq[fs.Item] {
	return func(yield func(fs.Item) bool) {
		children, err := i.storage.GetChildren(i.id)
		if err != nil {
			slog.Warn("loading entries", "id", i.id, "err", err)
			return
		}

		// Convert to fs.Files for sorting
		files := make(fs.Files, len(children))
		for idx, child := range children {
			child.parent = i
			files[idx] = child
		}

		sortFiles(files, sortBy, order)

		for _, item := range files {
			if !yield(item) {
				return
			}
		}
	}
}

// RemoveFile removes a child file, updating both in-memory stats and the database in one pass.
func (i *SqliteItem) RemoveFile(item fs.Item) {
	sqliteItem, ok := item.(*SqliteItem)
	if !ok {
		return
	}
	size := item.GetSize()
	usage := item.GetUsage()
	itemCount := item.GetItemCount()

	if err := i.storage.RemoveItemAndUpdateStats(sqliteItem.id, size, usage, itemCount); err != nil {
		slog.Error("removing item", "err", err)
		return
	}

	i.subtractAncestorStats(size, usage, itemCount)
}

func (i *SqliteItem) replaceFile(old, entry fs.Item) error {
	oldItem, ok := old.(*SqliteItem)
	if !ok || oldItem.isDir || entry.IsDir() {
		return fmt.Errorf("replacing %s: %w", old.GetPath(), ErrNotChangeable)
	}
	sizeDelta := oldItem.GetSize() - entry.GetSize()
	usageDelta := oldItem.GetUsage() - entry.GetUsage()
	itemCountDelta := oldItem.GetItemCount() - entry.GetItemCount()

	if err := i.storage.replaceItemAndUpdateStats(
		oldItem.id,
		entry.GetName(),
		entry.GetSize(),
		entry.GetUsage(),
		entry.GetItemCount(),
		entry.GetMtime(),
		entry.GetFlag(),
		sizeDelta,
		usageDelta,
		itemCountDelta,
	); err != nil {
		return err
	}

	oldItem.m.Lock()
	oldItem.name = entry.GetName()
	oldItem.size = entry.GetSize()
	oldItem.usage = entry.GetUsage()
	oldItem.itemCount = entry.GetItemCount()
	oldItem.mtime = entry.GetMtime()
	oldItem.flag = entry.GetFlag()
	oldItem.m.Unlock()

	i.subtractAncestorStats(sizeDelta, usageDelta, itemCountDelta)
	return nil
}

func (i *SqliteItem) subtractAncestorStats(size, usage, itemCount int64) {
	cur := i
	for {
		cur.m.Lock()
		cur.size -= size
		cur.usage -= usage
		cur.itemCount -= itemCount
		cur.m.Unlock()

		parent := cur.GetParentLocked()
		if parent == nil {
			break
		}
		cur = parent
	}
}
