package tui

import (
	"fmt"
	"time"

	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// confirmQuitMinScanDuration is the scan time above which quitting asks for
// confirmation, so a long scan is not lost by an accidental key press.
const confirmQuitMinScanDuration = 3 * time.Second

func (ui *UI) handleQuit(key *tcell.EventKey) *tcell.EventKey {
	// do not re-trigger quitting while a confirmation dialog is open
	if ui.pages.HasPage("confirm") {
		return key
	}

	switch typedRune(key) {
	case 'Q':
		ui.quit(true)
		return nil
	case 'q':
		ui.quit(false)
		return nil
	}
	return key
}

// quit asks for confirmation when there are scan results worth protecting,
// otherwise it quits immediately.
func (ui *UI) quit(printCurrentDirPath bool) {
	if n := ui.pendingDeletionCount(); n > 0 {
		ui.confirmQuitWithDeletions(n, printCurrentDirPath)
		return
	}
	if ui.shouldConfirmQuit() {
		ui.confirmQuitDialog(printCurrentDirPath)
		return
	}
	ui.doQuit(printCurrentDirPath)
}

// shouldConfirmQuit returns true when quitting would discard the work of a scan
// that took a noticeable amount of time, whether it is still running or already
// finished, and not kept in a database.
func (ui *UI) shouldConfirmQuit() bool {
	if !ui.confirmQuit {
		return false
	}
	if ui.scanning {
		return time.Since(ui.scanStart) >= confirmQuitMinScanDuration
	}
	// a database keeps the results of a scan once it has ended, so
	// quitting loses nothing
	if _, stored := ui.Analyzer.(analyze.Database); stored {
		return false
	}
	return ui.currentDir != nil && ui.scanDuration >= confirmQuitMinScanDuration
}

func (ui *UI) doQuit(printCurrentDirPath bool) {
	ui.cancelAnalysisImport()
	clearTerminalProgress()
	ui.app.Stop()
	ui.printMarkedPaths()
	if printCurrentDirPath {
		fmt.Fprintf(ui.output, "%s\n", sanitizePathForDisplay(ui.currentDirPath))
	}
}

// confirmQuitWithDeletions asks what to do with the n deletions left:
// quitting now leaves them undone, and an item being deleted half removed.
func (ui *UI) confirmQuitWithDeletions(n int, printCurrentDirPath bool) {
	text := fmt.Sprintf("%d deletions are still running.\n\n"+
		"Quitting now leaves them undone, and an item being deleted half removed.", n)
	if n == 1 {
		text = "A deletion is still running.\n\nQuitting now leaves it undone, half removed."
	}
	modal := tview.NewModal().
		SetText(text).
		AddButtons([]string{quitWhenDone, quitNowLabel, cancelLabel}).
		SetDoneFunc(func(buttonIndex int, _ string) {
			ui.pages.RemovePage("confirm")
			ui.app.SetFocus(ui.table)
			switch buttonIndex {
			case 0:
				ui.showMessage(" Quitting once the deletions are done")
				ui.quitAfterDeleting(func() { ui.doQuit(printCurrentDirPath) })
			case 1:
				ui.doQuit(printCurrentDirPath)
			}
		})
	ui.pages.AddPage("confirm", modal, true, true)
}

func (ui *UI) confirmQuitDialog(printCurrentDirPath bool) {
	var text string
	if ui.scanning {
		text = "A scan has been running for " +
			time.Since(ui.scanStart).Round(time.Second).String() + ".\n\n" +
			"Do you really want to quit gdu and abandon it?"
	} else {
		text = "Do you really want to quit gdu?\n\n" +
			"This scan took " + ui.scanDuration.Round(time.Second).String() +
			" and the results are not saved.\n" +
			"Choose \"no\" and press Shift+E to export them first."
	}
	modal := tview.NewModal().
		SetText(text).
		AddButtons([]string{No, Yes, DontAskAgain}).
		SetDoneFunc(func(buttonIndex int, buttonLabel string) {
			ui.pages.RemovePage("confirm")
			ui.app.SetFocus(ui.table)
			switch buttonIndex {
			case 2:
				ui.confirmQuit = false
				fallthrough
			case 1:
				ui.doQuit(printCurrentDirPath)
			}
		})

	if !ui.UseColors {
		modal.SetBackgroundColor(tcell.ColorGray)
	} else {
		modal.SetBackgroundColor(tcell.ColorBlack)
	}
	modal.SetBorderColor(tcell.ColorDefault)

	ui.pages.AddPage("confirm", modal, true, true)
}
