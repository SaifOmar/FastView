package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"fastview/internal/export"
)

// exportCSV streams the selected table to $HOME/<table>.csv (D10: no native
// dialogs in MVP; a picker lands later). Progress streams to the statusbar.
func (a *App) exportCSV() {
	snap := a.state.Snapshot()
	if !snap.Connected || !snap.HasSel {
		a.postMsg("export: select a table first", true)
		return
	}
	conn := a.state.Conn()
	table := nodeKey(snap.SelNode)
	cols := snap.SelNode.Columns

	// Its own scope, not a.Go: queryScope cancels whatever read is in flight, and
	// an export would leave the grid's page load cancelled and `loading` stuck on
	// forever, with no way to clear it but reconnecting.
	ctx, done := a.state.exportScope()
	go func() {
		defer done()
		home, err := os.UserHomeDir()
		if err != nil {
			a.postMsg("export: "+err.Error(), true)
			return
		}
		path := filepath.Join(home, table+".csv")
		if _, err := os.Stat(path); err == nil {
			path = strings.TrimSuffix(path, ".csv") + fmt.Sprintf(".%d.csv", time.Now().Unix())
		}
		f, err := os.Create(path)
		if err != nil {
			a.postMsg("export: "+err.Error(), true)
			return
		}
		defer f.Close()

		progress := make(chan export.Progress, 8)
		go func() {
			for range progress {
				// per-page ticks; the final count is reported on completion
			}
		}()

		n, err := export.ExportCSV(ctx, conn, table, cols, snap.SortCol, snap.SortDir, snap.Filter, f, progress)
		close(progress)
		if err != nil {
			a.postMsg("export: "+err.Error(), true)
			return
		}
		a.postMsg(fmt.Sprintf("exported %s rows → %s", humanCount(n), path), false)
	}()
}

func (a *App) postMsg(msg string, isErr bool) {
	a.post(func() {
		a.statusbar.ShowMessage(a.now, msg, isErr)
		a.win.Invalidate()
	})
	a.scheduleMessageFadeInvalidate()
}
