package view

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"

	"github.com/egoist/mygo/ui"

	"github.com/aatng-gh/ytgrab/internal/job"
	"github.com/aatng-gh/ytgrab/internal/request"
	"github.com/aatng-gh/ytgrab/internal/settings"
	"github.com/aatng-gh/ytgrab/internal/tools"
	"github.com/aatng-gh/ytgrab/internal/ytdlp"
)

// App is the window's state. Fields are only touched on the main thread.
type App struct {
	host   Host
	store  *settings.Store
	runner *job.Runner

	// Tool operations, replaced in tests.
	find   func(located string) tools.Found
	update func(context.Context, tools.Tool) ytdlp.UpdateResult

	// settings as last saved; persist writes the form's remembered parts
	// back when they differ.
	settings settings.Settings
	// form is what the controls edit.
	form request.Request
	// rangeOn shows the range fields; request() builds form.Range from them.
	rangeOn              bool
	rangeStart, rangeEnd string

	// job is the runner's state as of its last change.
	job job.State

	tools        tools.Found
	toolsChecked bool // false until the latest lookup answers
	// lookups counts tool lookups started; only the latest one's answer is
	// applied, so a slow earlier lookup can't undo a Locate….
	lookups     int
	ytdlpUpdate ytdlpUpdate

	// ctx ends when the app closes, stopping background work with it.
	ctx    context.Context
	cancel context.CancelFunc

	logOpen bool
	log     ui.ListState
	// cookieNotice explains a cookie file that couldn't be read. It shows
	// until the cookie text changes from cookieNoticeFor.
	cookieNotice, cookieNoticeFor string

	// jobPending is set while a copy of the runner's state is queued for the
	// main thread, so a burst of output lines queues one copy, not hundreds.
	jobPending atomic.Bool
}

// New loads settings and creates the runner. Nothing is shown or looked up
// until Attach.
func New(store *settings.Store, dirs tools.Dirs) *App {
	a := &App{
		store: store,
		find: func(located string) tools.Found {
			// If seeding fails, Find can still use the bundled or installed tools.
			tools.Seed(dirs)
			return tools.Find(dirs, located)
		},
		update: tools.Update,
	}
	a.ctx, a.cancel = context.WithCancel(context.Background())
	a.runner = job.NewRunner(a.jobChanged)
	a.job = a.runner.State()
	a.settings = store.Load()
	a.form = request.Request{
		Options:   a.settings.Options,
		Auth:      request.Auth{Mode: request.NoAuth, Browser: a.settings.Browser},
		OutputDir: a.settings.OutputDir,
	}
	a.log.FollowEnd = true
	return a
}

// Attach connects the app to its window and starts the background lookup.
func (a *App) Attach(h Host) {
	a.host = h
	a.findTools()
}

// Close stops any job, removing its cookie jar, and any yt-dlp update. Called
// when the app quits.
func (a *App) Close() {
	a.cancel()
	a.runner.Close()
}

func (a *App) running() bool { return a.job.Status.Running() }

// request is the form as a Request, with the range applied.
func (a *App) request() request.Request {
	r := a.form
	r.Range = nil
	if a.rangeOn {
		r.Range = &request.Range{Start: a.rangeStart, End: a.rangeEnd}
	}
	return r
}

// startDownload starts the form's download at the user's request. An update
// message from before belongs to the last download, so it goes; an update
// still running carries on, reporting only what the launch check would.
func (a *App) startDownload() {
	if !a.startJob() {
		return
	}
	if a.ytdlpUpdate.status == checking {
		a.ytdlpUpdate.manual, a.ytdlpUpdate.retry = false, false
	} else {
		a.ytdlpUpdate = ytdlpUpdate{}
	}
}

// startJob starts the form's download, reporting whether it did.
func (a *App) startJob() bool {
	if err := a.runner.Start(a.request(), a.tools); err != nil {
		return false // the form shows why; Download is disabled while it does
	}
	a.job = a.runner.State()
	return true
}

func (a *App) loadCookieFile() {
	path := a.host.ChooseFile("Choose a cookies.txt export")
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		a.cookieNotice = "Couldn't read " + filepath.Base(path) + "."
		a.cookieNoticeFor = a.form.Auth.Cookies
		return
	}
	a.form.Auth.Cookies = string(data)
}

func (a *App) chooseFolder() {
	if dir := a.host.ChooseFolder(a.form.OutputDir); dir != "" {
		a.form.OutputDir = dir
	}
}

func (a *App) locateYtDLP() {
	if path := a.host.ChooseFile("Choose the yt-dlp executable"); path != "" {
		a.settings.YtDLPPath = path
		a.save()
		a.toolsChecked = false
		a.findTools()
	}
}

// persist saves the form's remembered parts when they change.
func (a *App) persist() {
	next := a.settings
	next.Options = a.form.Options
	next.Browser = a.form.Auth.Browser
	next.OutputDir = a.form.OutputDir
	if next != a.settings {
		a.settings = next
		a.save()
	}
}

func (a *App) save() {
	a.store.Save(a.settings) // best effort: losing a preference isn't worth an alert
}

// jobChanged is the runner's change callback; it runs on the runner's
// goroutines and copies the new state in on the main thread.
func (a *App) jobChanged() {
	if a.host == nil || !a.jobPending.CompareAndSwap(false, true) {
		return
	}
	a.host.Update(func() {
		a.jobPending.Store(false)
		a.job = a.runner.State()
	})
}
