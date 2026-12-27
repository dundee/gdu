package tui

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"github.com/dundee/gdu/v6/internal/common"
	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/internal/remove"
	"github.com/dundee/gdu/v6/internal/session"
	"github.com/dundee/gdu/v6/internal/timefilter"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/device"
	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// UI struct
type UI struct {
	app        TermApplication
	screen     tcell.Screen
	output     io.Writer
	currentDir fs.Item
	session    *session.Session
	getter     device.DevicesInfoGetter
	*common.UI
	grid                    *tview.Grid
	header                  *tview.TextView
	footer                  *tview.Flex
	footerLabel             *tview.TextView
	currentDirLabel         *tview.TextView
	pages                   *tview.Pages
	progress                *tview.TextView
	progressBar             *ProgressBar
	status                  *tview.TextView
	help                    *tview.Flex
	table                   *tview.Table
	lastLeftClick           *tcell.EventMouse
	lastLeftClickCell       *tview.TableCell
	filteringInput          *tview.InputField
	typeFilteringInput      *tview.InputField
	done                    chan struct{}
	stopAnalysisInput       func()
	trasher                 remove.Trash
	newDeleter              func(roots []string) itemDeleter
	exec                    func(argv0 string, argv []string, envv []string) error
	changeCwdFn             func(string) error
	ignoredPaths            map[string]struct{}
	markedItems             map[fs.Item]struct{}
	markedPaths             []string
	parentRowShown          bool
	deleteInParallel        bool
	deleteQueue             chan deleteQueueItem
	resultRow               ResultRow
	topDirPath              string
	currentDirPath          string
	filterValue             string
	typeFilterValue         string
	sortBy                  string
	sortOrder               string
	footerTextColor         string
	footerBackgroundColor   string
	footerNumberColor       string
	headerTextColor         string
	headerBackgroundColor   string
	defaultSortBy           string
	defaultSortOrder        string
	exportName              string
	devices                 []*device.Device
	selectedTextColor       tcell.Color
	selectedBackgroundColor tcell.Color
	markedTextColor         tcell.Color
	markedBackgroundColor   tcell.Color
	currentItemNameMaxLen   int
	activeWorkers           int
	// pendingDeletions counts the items queued or being deleted, and
	// quitAfterDeletions quits once there are none; both guarded by
	// workersMut
	pendingDeletions    int
	quitAfterDeletions  func()
	deleteWorkersCount  int
	statusMut           sync.RWMutex
	workersMut          sync.Mutex
	askBeforeDelete     bool
	showItemCount       bool
	showSymlinkTarget   bool
	noBidi              bool
	showMtime           bool
	filtering           bool
	typeFiltering       bool
	headerHidden        bool
	useOldSizeBar       bool
	noUnicode           bool
	showBarPercentage   bool
	showItemCountBar    bool
	noDelete            bool
	noViewFile          bool
	noSpawnShell        bool
	shellBin            string
	deleteInBackground  bool
	timeFilter          *timefilter.TimeFilter
	timeFilterLoc       *time.Location
	noDeleteWithFilter  bool
	collapsePath        bool
	browseParentDirs    bool
	showDiskProgressBar bool
	currentDeviceSize   int64
	confirmQuit         bool
	ctrlCQuits          bool
	scanning            bool
	scanCancelled       bool
	// stopScan cancels the running scan
	stopScan        context.CancelFunc
	scanStart       time.Time
	scanDuration    time.Duration
	previewing      bool
	previewSavedDir fs.Item
	progressFlex    *tview.Flex
}

type deleteQueueItem struct {
	target  deleteTarget
	action  DeleteAction
	deleter itemDeleter
}

// ResultRow is a struct for a row in the result table
type ResultRow struct {
	NumberColor    string
	DirectoryColor string
}

// CreateUI returns the terminal UI for the settings s, running in app on
// screen and scanning with analyzer. output receives what is printed on quit.
func CreateUI(app TermApplication, screen tcell.Screen, output io.Writer, analyzer analyze.Analyzer, s *config.Settings) *UI {
	ui := &UI{
		UI:                      common.NewUI(analyzer, s),
		app:                     app,
		screen:                  screen,
		output:                  output,
		askBeforeDelete:         true,
		confirmQuit:             true,
		showItemCount:           false,
		trasher:                 remove.MoveItemToTrash,
		exec:                    Execute,
		selectedTextColor:       tview.Styles.TitleColor,
		selectedBackgroundColor: tview.Styles.MoreContrastBackgroundColor,
		markedTextColor:         tview.Styles.PrimaryTextColor,
		markedBackgroundColor:   tview.Styles.ContrastBackgroundColor,
		currentItemNameMaxLen:   70,
		defaultSortBy:           "size",
		defaultSortOrder:        "desc",
		ignoredPaths:            make(map[string]struct{}),
		markedItems:             make(map[fs.Item]struct{}),
		exportName:              "export.json",
		noDelete:                false,
		noViewFile:              false,
		noSpawnShell:            false,
		deleteQueue:             make(chan deleteQueueItem, 1000),
		deleteWorkersCount:      3 * runtime.GOMAXPROCS(0),
	}
	ui.newDeleter = ui.defaultDeleter
	ui.session = session.New(ui.UI)
	if !s.Display.SIPrefix {
		ui.SetBlockSizeFromEnvironment()
	}
	ui.apply(s)

	ui.resetSorting()

	app.SetBeforeDrawFunc(func(screen tcell.Screen) bool {
		screen.Clear()
		return false
	})

	ui.app.SetInputCapture(ui.keyPressed)
	ui.app.SetMouseCapture(ui.onMouse)

	ui.header = tview.NewTextView()
	ui.header.SetText(" gdu ~ Use arrow keys to navigate, press ? for help ")
	ui.header.SetTextColor(tcell.GetColor(ui.headerTextColor))
	ui.header.SetBackgroundColor(tcell.GetColor(ui.headerBackgroundColor))

	ui.currentDirLabel = tview.NewTextView()
	ui.currentDirLabel.SetTextColor(tcell.ColorDefault)
	ui.currentDirLabel.SetBackgroundColor(tcell.ColorDefault)

	ui.table = tview.NewTable().SetSelectable(true, false)
	ui.table.SetBackgroundColor(tcell.ColorDefault)
	ui.table.SetSelectedFunc(ui.fileItemSelected)

	if ui.UseColors {
		ui.table.SetSelectedStyle(tcell.Style{}.
			Foreground(ui.selectedTextColor).
			Background(ui.selectedBackgroundColor).Bold(true))
	} else {
		ui.table.SetSelectedStyle(tcell.Style{}.
			Foreground(tcell.ColorWhite).
			Background(tcell.ColorGray).Bold(true))
	}

	ui.footerLabel = tview.NewTextView().SetDynamicColors(true)
	ui.footerLabel.SetTextColor(tcell.GetColor(ui.footerTextColor))
	ui.footerLabel.SetBackgroundColor(tcell.GetColor(ui.footerBackgroundColor))
	ui.footerLabel.SetText(" No items to display. ")

	ui.footer = tview.NewFlex()
	ui.footer.AddItem(ui.footerLabel, 0, 1, false)

	ui.createGrid()

	ui.pages = tview.NewPages().
		AddPage("background", ui.grid, true, true)
	ui.pages.SetBackgroundColor(tcell.ColorDefault)

	ui.app.SetRoot(ui.pages, true)
	setStyles(s.Display.Colors)

	return ui
}

// setStyles sets the colours tview draws its widgets with, which are global
// to tview.
func setStyles(colors bool) {
	if colors {
		tview.Styles.TitleColor = tcell.NewRGBColor(27, 161, 227)
	} else {
		tview.Styles.ContrastBackgroundColor = tcell.NewRGBColor(150, 150, 150)
	}
	tview.Styles.BorderColor = tcell.ColorDefault
}

// populateGrid lays out the vertical page grid with optional header and status rows.
func (ui *UI) populateGrid(grid *tview.Grid, main, status, footer tview.Primitive) {
	grid.Clear()
	rows := make([]int, 0, 5)
	add := func(p tview.Primitive, height int, focus bool) {
		grid.AddItem(p, len(rows), 0, 1, 1, 0, 0, focus)
		rows = append(rows, height)
	}
	if !ui.headerHidden {
		add(ui.header, 1, false)
	}
	add(ui.currentDirLabel, 1, false)
	add(main, 0, true)
	if status != nil {
		add(status, 1, false)
	}
	add(footer, 1, false)
	grid.SetRows(rows...).SetColumns(0)
}

func (ui *UI) createGrid() {
	ui.grid = tview.NewGrid()
	ui.populateGrid(ui.grid, ui.table, nil, ui.footer)
}

// apply configures the UI with the settings s.
//
//nolint:gocyclo // a suite of if statements
func (ui *UI) apply(s *config.Settings) {
	style := s.TUI.Style
	if style.SelectedRowText != "" {
		ui.selectedTextColor = tcell.GetColor(style.SelectedRowText)
	}
	if style.SelectedRowBackground != "" {
		ui.selectedBackgroundColor = tcell.GetColor(style.SelectedRowBackground)
	}
	if style.MarkedText != "" {
		ui.markedTextColor = tcell.GetColor(style.MarkedText)
	}
	if style.MarkedBackground != "" {
		ui.markedBackgroundColor = tcell.GetColor(style.MarkedBackground)
	}
	ui.footerTextColor = cmp.Or(style.FooterText, ui.footerTextColor)
	ui.footerBackgroundColor = cmp.Or(style.FooterBackground, ui.footerBackgroundColor)
	ui.footerNumberColor = cmp.Or(style.FooterNumber, ui.footerNumberColor)
	ui.headerTextColor = cmp.Or(style.HeaderText, ui.headerTextColor)
	ui.headerBackgroundColor = cmp.Or(style.HeaderBackground, ui.headerBackgroundColor)
	ui.resultRow.NumberColor = cmp.Or(style.ResultRowNumber, ui.resultRow.NumberColor)
	ui.resultRow.DirectoryColor = cmp.Or(style.ResultRowDirectory, ui.resultRow.DirectoryColor)

	ui.headerHidden = style.HeaderHidden
	if style.CurrentItemNameMaxLen > 0 {
		ui.currentItemNameMaxLen = style.CurrentItemNameMaxLen
	}
	ui.useOldSizeBar = style.OldSizeBar
	ui.noUnicode = s.Display.NoUnicode
	ui.showBarPercentage = style.ShowBarPercentage
	ui.showItemCountBar = style.ShowItemCountBar
	ui.showDiskProgressBar = style.ShowDiskProgressBar

	ui.setDefaultSorting(s.Display.SortBy, s.Display.SortOrder)
	ui.showItemCount = s.Display.ItemCount
	ui.showMtime = s.Display.MTime
	ui.showSymlinkTarget = s.Display.SymlinkTarget
	ui.collapsePath = s.Display.CollapsePath

	if s.TUI.ChangeCwd {
		ui.changeCwdFn = os.Chdir
	}
	ui.noDelete = s.Delete.Disabled
	ui.noViewFile = s.TUI.NoViewFile
	ui.noSpawnShell = s.TUI.NoSpawnShell
	ui.noBidi = s.TUI.NoBidi || terminalReordersBidi(os.Getenv)
	ui.confirmQuit = !s.TUI.NoConfirmQuit
	ui.ctrlCQuits = s.TUI.CtrlCQuits
	ui.deleteInParallel = s.Delete.InParallel
	if s.Delete.TrashCommand != "" {
		ui.trasher = remove.TrashCommand(s.Delete.TrashCommand)
	}
	ui.shellBin = s.TUI.Shell
	ui.browseParentDirs = s.TUI.BrowseParentDirs
	ui.setTimeFilterWithInfo(s.Scan.TimeFilter, s.Scan.TimeLocation)
	if s.Delete.InBackground {
		ui.setDeleteInBackground()
	}
}

// StartUILoop starts tview application
func (ui *UI) StartUILoop() error {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, handledSignals...)
	defer signal.Stop(signals)

	return ui.runUILoop(signals)
}

func (ui *UI) runUILoop(signals <-chan os.Signal) error {
	stopSignals := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		ui.handleSignals(signals, stopSignals)
	})

	err := ui.app.Run()
	close(stopSignals)
	ui.cancelAnalysisImport()
	wg.Wait()
	return err
}

func (ui *UI) handleSignals(signals <-chan os.Signal, stop <-chan struct{}) {
	for {
		select {
		case <-stop:
			return
		case current, ok := <-signals:
			if !ok {
				return
			}
			slog.Info("got signal", "signal", current)
			ui.postKeyEvent(signalEvent(current), stop)
		}
	}
}

func (ui *UI) postKeyEvent(event *tcell.EventKey, stop <-chan struct{}) {
	if err := ui.screen.PostEvent(event); err == nil {
		return
	}

	retry := time.NewTicker(time.Millisecond)
	defer retry.Stop()
	for {
		select {
		case <-stop:
			return
		case <-retry.C:
			if err := ui.screen.PostEvent(event); err == nil {
				return
			}
		}
	}
}

func signalEvent(current os.Signal) *tcell.EventKey {
	modifiers := tcell.ModNone
	if current == syscall.SIGINT {
		modifiers = tcell.ModCtrl
	}
	return tcell.NewEventKey(tcell.KeyExit, 0, modifiers)
}

func (ui *UI) handleSignalEvent(event *tcell.EventKey) {
	// A second Ctrl+C while the scan is stopping falls through to quitting.
	if event.Modifiers() == tcell.ModCtrl && !ui.ctrlCQuits && ui.cancelScan() {
		return
	}
	ui.quitNow()
}

func (ui *UI) cancelAnalysisImport() {
	if ui.stopAnalysisInput != nil {
		ui.stopAnalysisInput()
	}
}

// quitNow shuts the app down straight away, without asking for confirmation.
func (ui *UI) quitNow() {
	ui.cancelAnalysisImport()
	clearTerminalProgress()
	ui.printMarkedPaths()
	ui.app.Stop()
}

func (ui *UI) cancelScan() bool {
	if !ui.scanning || ui.scanCancelled {
		return false
	}

	if ui.stopScan != nil {
		ui.stopScan()
	}
	ui.scanCancelled = true
	ui.progress.SetTitle(" Stopping scan... ")
	stopping := "Stopping scan and keeping results..."
	if !ui.ctrlCQuits {
		stopping += "\n\nPress Ctrl+C again to quit gdu"
	}
	ui.progress.SetText(stopping)
	return true
}

// setDeleteInBackground sets the flag to delete files in background
func (ui *UI) setDeleteInBackground() {
	ui.deleteInBackground = true

	for range ui.deleteWorkersCount {
		go ui.deleteWorker()
	}
	go ui.updateStatusWorker()
}

func (ui *UI) resetSorting() {
	ui.sortBy = ui.defaultSortBy
	ui.sortOrder = ui.defaultSortOrder
}

// atVirtualRoot reports whether the view is at the synthetic dir grouping
// several scanned roots. That dir has no path on disk, so operations that
// resolve currentDirPath back to the filesystem must not run there.
func (ui *UI) atVirtualRoot() bool {
	return analyze.IsVirtualRootDir(ui.currentDir)
}

func (ui *UI) rescanDir() {
	ui.rescan(ui.currentDir)
}

// readTree holds the lock of the session's tree for reading until the
// returned function is called. Whoever holds it must not take it again.
func (ui *UI) readTree() func() {
	lock := ui.session.TreeLock()
	lock.RLock()
	return lock.RUnlock
}

// sanitizePathForDisplay replaces control characters (which can include
// terminal escape sequences) with the Unicode replacement character. A
// scanned directory entry's name has no character restrictions, and these
// paths are printed to the real terminal after the tview screen has
// stopped, bypassing tview's own protective rendering entirely.
func sanitizePathForDisplay(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return '�'
		}
		return r
	}, s)
}

// printMarkedPaths prints the paths of the marked items to the output
func (ui *UI) printMarkedPaths() {
	for _, path := range ui.markedPaths {
		fmt.Fprintf(ui.output, "%s\n", sanitizePathForDisplay(path))
	}
}
