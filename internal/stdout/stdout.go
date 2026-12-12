package stdout

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/dundee/gdu/v6/internal/common"
	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/internal/rtl"
	"github.com/dundee/gdu/v6/internal/session"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/device"
	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/fatih/color"
)

// UI struct
type UI struct {
	output io.Writer
	// errOutput is told what a scan could not read
	errOutput io.Writer
	*common.UI
	session           *session.Session
	red               *color.Color
	orange            *color.Color
	blue              *color.Color
	cyan              *color.Color
	progressRunes     []rune
	showItemCnt       bool
	showSymlinkTarget bool
	top               int
	depth             int
	summarize         bool
	noPrefix          bool
	fixedBase         float64
	fixedSuffix       string
	reverseSort       bool
	configuredSortBy  string
	configuredOrder   string
	// noBidi leaves right-to-left text in stored order
	noBidi bool
}

// CreateStdoutUI returns the UI printing the analysis to output, and what it
// could not read to errOutput, as du does.
func CreateStdoutUI(output, errOutput io.Writer, analyzer analyze.Analyzer, s *config.Settings) *UI {
	ui := &UI{
		UI:                common.NewUI(analyzer, s),
		output:            output,
		errOutput:         errOutput,
		summarize:         s.Display.Summarize,
		noPrefix:          s.Display.NoPrefix,
		top:               s.Display.Top,
		reverseSort:       s.Display.ReverseSort,
		depth:             s.Display.Depth,
		showItemCnt:       s.Display.ItemCount,
		showSymlinkTarget: s.Display.SymlinkTarget,
		configuredSortBy:  s.Display.SortBy,
		configuredOrder:   s.Display.SortOrder,
		noBidi:            s.Display.NoBidi || rtl.TerminalReorders(os.Getenv),
	}
	if s.Display.FixedUnit != "" {
		ui.setFixedUnit(s.Display.FixedUnit)
	} else if !s.Display.NoPrefix && !s.Display.SIPrefix {
		ui.SetBlockSizeFromEnvironment()
	}
	ui.progressRunes = common.SpinnerRunes(s.Display.NoUnicode)
	ui.red = common.BoldColor(color.FgRed, s.Display.Colors)
	ui.orange = common.BoldColor(color.FgYellow, s.Display.Colors)
	ui.blue = common.BoldColor(color.FgBlue, s.Display.Colors)
	ui.cyan = common.BoldColor(color.FgCyan, s.Display.Colors)
	ui.session = session.New(ui.UI)

	return ui
}

// setFixedUnit shows every size in the unit unitChar: "k", "m" or "g".
func (ui *UI) setFixedUnit(unitChar string) {
	k, m, g := common.Ki, common.Mi, common.Gi
	suffixMap := map[string]string{"k": " KiB", "m": " MiB", "g": " GiB"}

	if ui.UseSIPrefix {
		k, m, g = common.K, common.M, common.G
		suffixMap = map[string]string{"k": " kB", "m": " MB", "g": " GB"}
	}

	switch unitChar {
	case "k":
		ui.fixedBase = k
		ui.fixedSuffix = suffixMap["k"]
	case "m":
		ui.fixedBase = m
		ui.fixedSuffix = suffixMap["m"]
	case "g":
		ui.fixedBase = g
		ui.fixedSuffix = suffixMap["g"]
	}
}

// displayText puts a name or path in display order for the terminal, unless
// it reorders right-to-left text itself or the output is no terminal.
func (ui *UI) displayText(s string) string {
	if ui.noBidi {
		return s
	}
	// a name cannot hold a path separator, so names are ordered as paths too
	return rtl.VisualOrderPath(s)
}

// StartUILoop stub
func (ui *UI) StartUILoop() error {
	return nil
}

// ListDevices lists mounted devices and shows their disk usage
func (ui *UI) ListDevices(getter device.DevicesInfoGetter) error {
	devices, err := getter.GetDevicesInfo()
	if err != nil {
		return err
	}

	maxDeviceNameLength := max(maxLength(
		devices,
		func(device *device.Device) string { return device.Name },
	), len("Devices"))

	var sizeLength, percentLength int
	if ui.UseColors {
		sizeLength = 20
		percentLength = 16
	} else {
		sizeLength = 9
		percentLength = 5
	}

	lineFormat := fmt.Sprintf(
		"%%%ds %%%ds %%%ds %%%ds %%%ds %%s\n",
		maxDeviceNameLength,
		sizeLength,
		sizeLength,
		sizeLength,
		percentLength,
	)

	fmt.Fprintf(
		ui.output,
		fmt.Sprintf("%%%ds %%9s %%9s %%9s %%5s %%s\n", maxDeviceNameLength),
		"Device",
		"Size",
		"Used",
		"Free",
		"Used%",
		"Mount point",
	)

	for _, device := range devices {
		var usedPercent float64
		if device.Size > 0 {
			usedPercent = math.Round(float64(device.Size-device.Free) / float64(device.Size) * 100)
		}

		fmt.Fprintf(
			ui.output,
			lineFormat,
			ui.displayText(device.Name),
			ui.formatSize(device.Size),
			ui.formatSize(device.Size-device.Free),
			ui.formatSize(device.Free),
			ui.red.Sprintf("%.f%%", usedPercent),
			ui.displayText(device.MountPoint))
	}

	return nil
}

// measureSharedUsage measures a file given as the path to analyze.
var measureSharedUsage = analyze.MeasureSharedUsage

// AnalyzePath analyzes recursively disk usage in given path
func (ui *UI) AnalyzePath(path string, _ fs.Item) error {
	// When path is a regular file, create a File item directly so that
	// apparent-size (GetSize) and disk-usage (GetUsage) are both correct.
	// Running a file through AnalyzeDir + UpdateStats would report the
	// default 4096-byte directory overhead instead of the real values.
	info, err := os.Stat(path)
	if err == nil && info.Mode().IsRegular() {
		options := ui.ScanOptions()
		if options.TimeFilter != nil && !options.TimeFilter(info.ModTime()) {
			return nil
		}

		file := analyze.CreateFileItem(path, info)
		if options.ExclusiveSize {
			usage, shared := measureSharedUsage(path, info, file.Usage)
			file.Usage = usage
			file.SetSharedUsage(shared)
		}
		ui.printTotalItem(file)
		return nil
	}

	dir := ui.session.Scan(context.Background(), []string{path}, ui.scanObserver())
	ui.clearProgress()
	ui.reportReadErrors()
	ui.printAnalyzedDir(dir)

	return nil
}

// AnalyzePaths analyzes several paths and reports them together, grouped under
// a virtual top level directory.
func (ui *UI) AnalyzePaths(paths []string) error {
	if len(paths) == 1 {
		return ui.AnalyzePath(paths[0], nil)
	}

	// The top dir analyzer returns SimpleDir, a reduced item that cannot be
	// re-parented, so it cannot live under a virtual root. Trade its lower
	// memory use for the full tree, as --top and --depth already do.
	if _, ok := ui.Analyzer.(*analyze.TopDirAnalyzer); ok {
		ui.Analyzer = analyze.CreateAnalyzer()
	}

	dir := ui.session.Scan(context.Background(), paths, ui.scanObserver())
	ui.clearProgress()
	ui.reportReadErrors()
	ui.printAnalyzedDir(dir)

	return nil
}

// reportReadErrors tells errOutput what the scan could not read, one line
// each, as du does; the listing on output stays as it is.
func (ui *UI) reportReadErrors() {
	for _, e := range ui.session.ReadErrors() {
		fmt.Fprintln(ui.errOutput, readErrorMessage(e))
	}
}

// readErrorMessage tells e in the words of GNU du.
func readErrorMessage(e analyze.ReadError) string {
	action := "cannot access"
	if e.Dir {
		action = "cannot read directory"
	}
	return fmt.Sprintf("gdu: %s '%s': %s", action, e.Path, errorReason(e.Err))
}

// errorReason returns what went wrong, as the system says it, without the
// operation and path err repeats: "Permission denied".
func errorReason(err error) string {
	if pathErr, ok := errors.AsType[*os.PathError](err); ok {
		err = pathErr.Err
	}
	reason := err.Error()
	first, size := utf8.DecodeRuneInString(reason)
	return string(unicode.ToUpper(first)) + reason[size:]
}

// ReadFromStorage prints the analysis of path stored by an earlier scan with
// --db.
func (ui *UI) ReadFromStorage(path string) error {
	dir, err := ui.session.Open(path)
	if err != nil {
		return err
	}
	ui.printAnalyzedDir(dir)
	return nil
}

// ReadAnalysis reads analysis report from JSON file
func (ui *UI) ReadAnalysis(input io.Reader) error {
	stop := ui.showReadingProgress()
	dir, err := ui.session.Load(input)
	stop()
	if err != nil {
		return err
	}

	ui.printAnalyzedDir(dir)

	return nil
}

// showReadingProgress spins until the returned function is called.
func (ui *UI) showReadingProgress() (stop func()) {
	if !ui.ShowProgress {
		return func() {}
	}
	quit := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for i := 0; ; i = (i + 1) % len(ui.progressRunes) {
			fmt.Fprint(ui.output, emptyRow(40))
			fmt.Fprintf(ui.output, "\r %s Reading analysis from file...", string(ui.progressRunes[i]))
			select {
			case <-quit:
				fmt.Fprint(ui.output, emptyRow(40), "\r")
				return
			case <-ticker.C:
			}
		}
	})
	return func() {
		close(quit)
		wg.Wait()
	}
}

// scanObserver returns the observer printing the progress of a scan, or nil
// when no progress is shown.
func (ui *UI) scanObserver() session.Observer {
	if !ui.ShowProgress {
		return nil
	}
	i := 0
	return func(p session.Progress) {
		fmt.Fprint(ui.output, emptyRow(100))
		fmt.Fprintf(ui.output, "\r %s ", string(ui.progressRunes[i]))
		if p.Phase == session.Finalizing {
			fmt.Fprint(ui.output, "Calculating disk usage...")
		} else {
			fmt.Fprint(ui.output, "Scanning... Total items: "+
				ui.red.Sprint(common.FormatNumber(p.ItemCount))+
				" size: "+
				ui.formatSize(p.TotalUsage))
		}
		i = (i + 1) % len(ui.progressRunes)
	}
}

// clearProgress removes the progress line printed by scanObserver.
func (ui *UI) clearProgress() {
	if ui.ShowProgress {
		fmt.Fprint(ui.output, emptyRow(100), "\r")
	}
}

func maxLength(list []*device.Device, keyGetter func(*device.Device) string) int {
	maxLen := 0
	for _, item := range list {
		maxLen = max(maxLen, len(keyGetter(item)))
	}
	return maxLen
}
