package view

import (
	"context"
	"strings"
	"time"

	"github.com/aatng-gh/ytgrab/internal/job"
	"github.com/aatng-gh/ytgrab/internal/tools"
	"github.com/aatng-gh/ytgrab/internal/ytdlp"
)

type updateStatus int

const (
	updateIdle updateStatus = iota
	checking
	updateComplete
	downloadRetried
	outsideInstall
	toolMissing
)

type ytdlpUpdate struct {
	status updateStatus
	manual bool // show even a no-op check when requested by the user
	retry  bool // retry a failed download if a newer version arrives
	result ytdlp.UpdateResult
}

// updateTone colors the update line.
type updateTone int

const (
	toneMuted updateTone = iota
	toneSuccess
	toneWarning
)

// line is what the footer shows about the update, or "" for nothing.
func (u ytdlpUpdate) line() (string, updateTone) {
	switch {
	case u.status == toolMissing:
		return "yt-dlp wasn't found. Use Locate… to choose it.", toneWarning
	case u.status == outsideInstall:
		return "This yt-dlp was installed outside YTGrab. Update it where you installed it, such as with brew upgrade yt-dlp.", toneMuted
	case u.status == checking:
		if u.manual {
			return "Checking for yt-dlp updates…", toneMuted
		}
		return "", toneMuted
	case u.status == updateIdle:
		return "", toneMuted
	case !u.result.OK:
		// yt-dlp reports an unreachable GitHub as a Python URL error.
		if strings.Contains(u.result.Error, "Unable to obtain version info") || strings.Contains(u.result.Error, "urlopen error") {
			return "Couldn't check for yt-dlp updates. Check your internet connection.", toneWarning
		}
		return "Couldn't update yt-dlp: " + u.result.Error, toneWarning
	case u.result.Updated:
		msg := "yt-dlp updated to " + u.result.Version + "."
		if u.status == downloadRetried {
			msg += " Tried the download again."
		}
		return msg, toneSuccess
	case u.manual:
		if u.result.Version == "" {
			return "yt-dlp is already up to date.", toneMuted
		}
		return "yt-dlp is already up to date (" + u.result.Version + ").", toneMuted
	}
	return "", toneMuted
}

// UpdateYtDLP updates the managed yt-dlp at the user's request: from the
// menu, or after a failed download, which then starts again if a newer
// yt-dlp arrives.
func (a *App) UpdateYtDLP() {
	retry := a.job.Status == job.Failed
	switch {
	case a.ytdlpUpdate.status == checking:
		// The launch check is already at it: report its outcome as asked for.
		a.ytdlpUpdate.manual = true
		a.ytdlpUpdate.retry = a.ytdlpUpdate.retry || retry
	case !a.toolsChecked:
		// Still looking; the lookup updates a due copy itself.
	case a.tools.YtDLP.Source == tools.Missing:
		a.ytdlpUpdate = ytdlpUpdate{status: toolMissing}
	case !a.tools.YtDLP.Updatable():
		a.ytdlpUpdate = ytdlpUpdate{status: outsideInstall}
	default:
		a.runUpdate(ytdlpUpdate{manual: true, retry: retry})
	}
}

// runUpdate updates the managed yt-dlp on a goroutine; u says who asked.
func (a *App) runUpdate(u ytdlpUpdate) {
	tool := a.tools.YtDLP
	u.status = checking
	a.ytdlpUpdate = u
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 3*time.Minute)
		defer cancel()
		result := a.update(ctx, tool)
		a.host.Update(func() { a.updateFinished(result) })
	}()
}

func (a *App) updateFinished(result ytdlp.UpdateResult) {
	u := a.ytdlpUpdate
	u.status, u.result = updateComplete, result
	if result.OK {
		a.settings.LastYtDLPCheck = time.Now()
		a.save()
	}
	if u.retry && result.Updated && a.job.Status == job.Failed && a.startJob() {
		u.status = downloadRetried
	}
	a.ytdlpUpdate = u
}

// findTools seeds and looks up tools on a goroutine, then updates yt-dlp if
// a check is due.
func (a *App) findTools() {
	located := a.settings.YtDLPPath
	a.lookups++
	lookup := a.lookups
	go func() {
		found := a.find(located)
		a.host.Update(func() {
			if lookup != a.lookups {
				return // a later lookup has started; its answer wins
			}
			a.tools = found
			a.toolsChecked = true
			if found.YtDLP.Updatable() && a.ytdlpUpdate.status != checking &&
				tools.UpdateDue(a.settings.LastYtDLPCheck, time.Now()) {
				a.runUpdate(ytdlpUpdate{})
			}
		})
	}()
}
