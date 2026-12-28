package analyze

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/dundee/gdu/v6/pkg/fs"
)

// ReadAnalysis reads an analysis exported as JSON (the ncdu format EncodeJSON
// writes) and returns its top directory.
//
// An export may come from anywhere, so it is refused when the name of an
// entry is no single name, such as "..", "" or "a/b": its path would lie
// elsewhere than in its directory. Only the top directory is named by its
// path.
//
// A directory's asize and dsize are what the directory itself takes, as ncdu
// writes them, with its totals under gdu_asize and gdu_dsize (see
// appendDirSizes). gdu wrote the totals as asize and dsize before; such an
// export is read as it was written.
func ReadAnalysis(input io.Reader) (dir *Dir, err error) {
	var data any

	// The decoder reads straight from input: it buffers the whole value
	// anyway, so reading input into memory first would hold the export twice.
	// Numbers stay json.Number so that integers above 2^53, such as inode
	// IDs, are not rounded through float64.
	decoder := json.NewDecoder(input)
	decoder.UseNumber()
	if err := decoder.Decode(&data); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, errors.New("unexpected end of JSON input")
		}
		return nil, err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		// a failure to read the rest of input is no data after the value
		if _, syntax := errors.AsType[*json.SyntaxError](err); err != nil && !syntax {
			return nil, err
		}
		return nil, errors.New("unexpected data after top level JSON value")
	}

	dataArray, ok := data.([]any)
	if !ok {
		return nil, errors.New("JSON file does not contain top level array")
	}
	if len(dataArray) < 4 {
		return nil, errors.New("top level array must have at least 4 items")
	}

	items, ok := dataArray[3].([]any)
	if !ok {
		return nil, errors.New("array of maps not found in the top level array on 4th position")
	}

	return decodeDir(items, nil, writtenByGdu(dataArray[2]))
}

// writtenByGdu reports whether the header meta of an export says gdu wrote
// it, as it does unless it names another program.
func writtenByGdu(meta any) bool {
	header, ok := meta.(map[string]any)
	if !ok {
		return true
	}
	program, ok := header["progname"].(string)
	return !ok || program == "gdu"
}

// decodeDir decodes a directory of parent, or the top directory when parent
// is nil. It lies on the device of parent, unless the export tells another.
// byGdu tells that gdu wrote the export.
func decodeDir(items []any, parent *Dir, byGdu bool) (dir *Dir, err error) {
	if len(items) == 0 {
		return nil, errors.New("directory array is empty")
	}

	var stats exportedStats
	dir, stats, err = parseDirectoryMetadata(items[0], parent == nil, byGdu)
	if err != nil {
		if parent != nil {
			return nil, fmt.Errorf("%s: %w", parent.GetPath(), err)
		}
		return nil, err
	}
	if dev, ok := jsonUint(items[0].(map[string]any)["dev"]); ok {
		dir.Dev = dev
	} else if parent != nil {
		dir.Dev = parent.Dev
	}
	if parent != nil {
		dir.Parent = parent
	}

	for _, v := range items[1:] {
		switch item := v.(type) {
		case map[string]any:
			file := &File{}
			name, ok := item["name"].(string)
			if !ok {
				return nil, errors.New("file name is not a string")
			}
			if !isPathElement(name) {
				return nil, fmt.Errorf("%s: invalid file name %q", dir.GetPath(), name)
			}
			file.Name = name

			if asize, ok := jsonInt(item["asize"]); ok {
				file.Size = asize
			}
			if dsize, ok := jsonInt(item["dsize"]); ok {
				file.Usage = dsize
			}
			if shsize, ok := jsonInt(item["shsize"]); ok {
				file.SetSharedUsage(shsize)
			}
			if mtime, ok := jsonInt(item["mtime"]); ok {
				file.SetMtime(time.Unix(mtime, 0))
			}
			if notreg, ok := item["notreg"].(bool); ok && notreg {
				file.Flag = '@'
			} else {
				file.Flag = ' '
			}
			if mli, ok := jsonUint(item["ino"]); ok {
				file.Mli = mli
			}
			if hlnkc, ok := item["hlnkc"].(bool); ok && hlnkc {
				file.Flag = 'H'
			}

			file.Parent = dir

			dir.AddFile(file)
		case []any:
			subdir, err := decodeDir(item, dir, byGdu)
			if err != nil {
				return nil, err
			}
			dir.AddFile(subdir)
		}
	}
	if stats.ownUsageInTotal {
		dir.OwnUsage = exportedOwnUsage(dir)
	}
	preserveExportedStats(dir, stats)

	return dir, nil
}

// exportedOwnUsage recovers the disk usage of the directory itself, which an
// export by an older gdu folds into the directory's total. A hard-linked file counted elsewhere
// in the tree can make the entries add up to more than the total, so the
// result is clamped at zero rather than going negative.
func exportedOwnUsage(dir *Dir) int64 {
	own := dir.Usage
	for _, item := range dir.Files {
		own -= item.GetUsage()
	}
	return max(own, 0)
}

// exportedStats tells which totals the export of a directory holds.
type exportedStats struct {
	hasSize, hasUsage, hasItemCount bool
	// archive tells that the directory is, or lies in, a browsed archive
	archive bool
	// ownUsageInTotal tells that the own usage of the directory is folded
	// into its total usage, as older gdu versions wrote it
	ownUsageInTotal bool
}

// parseDirectoryMetadata decodes the directory item; the top directory is
// named by its path, any other by its name. byGdu tells that gdu wrote the
// export.
func parseDirectoryMetadata(item any, top, byGdu bool) (dir *Dir, stats exportedStats, err error) {
	dirMap, ok := item.(map[string]any)
	if !ok {
		return nil, stats, errors.New("directory item is not a map")
	}
	name, ok := dirMap["name"].(string)
	if !ok {
		return nil, stats, errors.New("directory name is not a string")
	}

	dir = &Dir{File: &File{Flag: ' '}}
	if mtime, ok := jsonInt(dirMap["mtime"]); ok {
		dir.SetMtime(time.Unix(mtime, 0))
	}
	if readError, ok := dirMap["read_error"].(bool); ok && readError {
		dir.Flag = '!'
	}
	switch dirMap[archiveKey] {
	case "zip":
		dir.Flag, stats.archive = 'Z', true
	case "tar":
		dir.Flag, stats.archive = 'T', true
	}
	asize, hasAsize := jsonInt(dirMap["asize"])
	dsize, hasDsize := jsonInt(dirMap["dsize"])
	totalSize, hasTotalSize := jsonInt(dirMap[totalSizeKey])
	totalUsage, hasTotalUsage := jsonInt(dirMap[totalUsageKey])
	if byGdu && !hasTotalSize && !hasTotalUsage {
		// an older gdu wrote the totals as asize and dsize
		totalSize, hasTotalSize = asize, hasAsize
		totalUsage, hasTotalUsage = dsize, hasDsize
		stats.ownUsageInTotal = hasDsize
	} else {
		dir.OwnUsage = dsize
	}
	if hasTotalSize {
		dir.Size = totalSize
		stats.hasSize = true
	}
	if hasTotalUsage {
		dir.Usage = totalUsage
		stats.hasUsage = true
	}
	if itemCount, ok := jsonInt(dirMap["items"]); ok {
		dir.ItemCount = itemCount
		stats.hasItemCount = true
	}

	if !top {
		if !isPathElement(name) {
			return nil, stats, fmt.Errorf("invalid directory name %q", name)
		}
		dir.Name = name
		return dir, stats, nil
	}

	slashPos := strings.LastIndex(name, "/")
	if slashPos > -1 {
		dir.Name = name[slashPos+1:]
		dir.BasePath = name[:slashPos+1]
	} else {
		dir.Name = name
	}

	return dir, stats, nil
}

// jsonInt returns v as an int64 when it is a JSON number. Integers are read
// exactly; other numbers (1e3, 1.0) go through float64, clamped to int64.
func jsonInt(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	if i, err := strconv.ParseInt(n.String(), 10, 64); err == nil {
		return i, true
	}
	f, err := n.Float64()
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	if f >= float64(math.MaxInt64) {
		return math.MaxInt64, true
	}
	if f <= float64(math.MinInt64) {
		return math.MinInt64, true
	}
	return int64(f), true
}

// jsonUint returns v as a uint64 when it is a JSON number. Integers are read
// exactly; other numbers (1e3, 1.0) go through float64.
func jsonUint(v any) (uint64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	if u, err := strconv.ParseUint(n.String(), 10, 64); err == nil {
		return u, true
	}
	f, err := n.Float64()
	if err != nil || f < 0 {
		return 0, false
	}
	return uint64(f), true
}

// preserveExportedStats keeps the exported totals of a directory whose entries
// do not add up to them: a browsed archive, or one exported without them.
func preserveExportedStats(dir *Dir, stats exportedStats) {
	if !stats.archive && len(dir.Files) != 0 {
		return
	}
	if !stats.hasSize && !stats.hasUsage && !stats.hasItemCount {
		return
	}
	// --output-attrs selects totals independently. Fill in only the ones
	// left out, e.g. count the entries of a zip without losing its size.
	if !stats.hasSize || !stats.hasUsage || !stats.hasItemCount {
		var totals dirTotals
		if len(dir.Files) != 0 {
			totals, _, _ = aggregateDirEntries(dir.Files, dir.GetMtime(), dir.Flag, dir.Dev, fs.NewHardLinks(), false)
		}
		totals.ownUsage = dir.OwnUsage
		count, size, usage := resolveDirStats(totals, false)
		if !stats.hasSize {
			dir.Size = size
		}
		if !stats.hasUsage {
			dir.Usage = usage
		}
		if !stats.hasItemCount {
			dir.ItemCount = count
		}
	}
	if !stats.archive && dir.HasEmptyDirPlaceholderStats() {
		return
	}
	dir.SetStatsFromJSON()
}
