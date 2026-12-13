// Package view is the window: it draws app state with MyGo's ui package and
// turns clicks into calls on the other packages. It holds no download logic.
//
// Threading: View and every action run on the main thread. Work that can be
// slow (finding tools, updating yt-dlp) runs on a goroutine and writes its
// result back through Host.Update.
package view

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/aatng-gh/ytgrab/internal/cookies"
	"github.com/aatng-gh/ytgrab/internal/job"
	"github.com/aatng-gh/ytgrab/internal/request"
	"github.com/aatng-gh/ytgrab/internal/tools"
	"github.com/aatng-gh/ytgrab/internal/ytdlp"
)

// View builds the window: banner, the four sections, footer, log drawer.
func (a *App) View(c *ui.Context) {
	if a.cookieNotice != "" && a.form.Auth.Cookies != a.cookieNoticeFor {
		a.cookieNotice = ""
	}
	problems := a.request().Validate()
	ui.Column(c).Fill().Children(func() {
		a.missingToolsBanner(c)
		ui.Scroll(c).Grow(1).Padding(16, 20).Children(func() {
			ui.Form(c, func() {
				a.sourceSection(c, problems)
				a.formatSection(c)
				a.signInSection(c, problems)
				a.destinationSection(c)
			})
		})
		ui.Divider(c)
		a.footer(c, problems.First() == "" && a.tools.Ready())
		if a.logOpen {
			ui.Divider(c)
			a.logDrawer(c)
		}
	})
	a.persist()
}

// --- Sections ---

func (a *App) missingToolsBanner(c *ui.Context) {
	if !a.toolsChecked || a.tools.Ready() {
		return
	}
	t := c.Theme()
	title := "FFmpeg not found"
	switch {
	case a.tools.YtDLP.Source == tools.Missing && a.tools.FFmpeg.Source == tools.Missing:
		title = "yt-dlp and FFmpeg not found"
	case a.tools.YtDLP.Source == tools.Missing:
		title = "yt-dlp not found"
	}
	ui.Row(c).Gap(10).Padding(10, 16).AlignItems(ui.Center).Background(t.Warning.Alpha(0.15)).Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, title).Bold()
			ui.Text(c, "This copy of YTGrab is missing its bundled tools. Locate yt-dlp, or install both with Homebrew.").
				FontSize(12).TextColor(t.TextMuted)
		})
		if a.tools.YtDLP.Source == tools.Missing && ui.Button(c, "Locate…").Clicked() {
			a.locateYtDLP()
		}
	})
}

func (a *App) sourceSection(c *ui.Context, problems request.Problems) {
	ui.Fieldset(c, "Source", func() {
		urlError := ""
		if strings.TrimSpace(a.form.URL) != "" {
			urlError = problems.URL
		}
		ui.Field(c, "Link", func() {
			ui.Row(c).Gap(6).Children(func() {
				ui.TextInput(c, &a.form.URL).Placeholder("https://www.youtube.com/watch?v=…").Grow(1)
				if ui.Button(c, "Paste").Clicked() {
					a.form.URL = strings.TrimSpace(a.host.ReadClipboard())
				}
			})
		}).Error(urlError)
		ui.Field(c, "Options", func() {
			ui.Column(c).Gap(6).Children(func() {
				ui.Checkbox(c, &a.form.Options.Playlist, "Download the whole playlist if the link is one")
				ui.Checkbox(c, &a.rangeOn, "Download only a time range")
			})
		})
		if a.rangeOn {
			ui.Field(c, "Start", func() { ui.TextInput(c, &a.rangeStart).Placeholder("0:00").Width(120) })
			ui.Field(c, "End", func() { ui.TextInput(c, &a.rangeEnd).Placeholder("to the end").Width(120) }).
				Description("h:mm:ss or m:ss. Leave one blank for the start or the end.").
				Error(problems.Range)
		}
	}).Disabled(a.running())
}

func (a *App) formatSection(c *ui.Context) {
	opts := &a.form.Options
	ui.Fieldset(c, "Format", func() {
		ui.Field(c, "Type", func() {
			ui.RadioGroup(c, func() {
				ui.Radio(c, &opts.Kind, request.Video, "Video")
				ui.Radio(c, &opts.Kind, request.Audio, "Audio only")
			}).Row().Gap(16)
		})
		if opts.Kind == request.Video {
			// Labels that come and go are no wider than the ones always shown,
			// so the form's label column, and every control, holds still.
			ui.Field(c, "Format", func() { choice(c, &opts.Video.Container, request.Containers, containerLabel) })
			ui.Field(c, "Quality", func() { choice(c, &opts.Video.MaxHeight, request.Heights, heightLabel) })
		} else {
			ui.Field(c, "Format", func() { choice(c, &opts.Audio.Format, request.AudioFormats, formatLabel) })
			bitrate := ui.Field(c, "Quality", func() {
				choice(c, &opts.Audio.Bitrate, request.Bitrates, bitrateLabel).Disabled(opts.Audio.Format.Lossless())
			})
			if opts.Audio.Format.Lossless() {
				bitrate.Description("Lossless formats keep whatever the source provides.")
			}
		}
		ui.Field(c, "Extras", func() {
			ui.Column(c).Gap(6).Children(func() {
				ui.Checkbox(c, &opts.EmbedMetadata, "Embed metadata and cover art")
				if opts.Kind == request.Video {
					ui.Checkbox(c, &opts.Subtitles, "Include English subtitles")
				}
			})
		})
	}).Disabled(a.running())
}

func (a *App) signInSection(c *ui.Context, problems request.Problems) {
	auth := &a.form.Auth
	ui.Fieldset(c, "Sign-in", func() {
		ui.Field(c, "Cookies", func() {
			ui.RadioGroup(c, func() {
				ui.Radio(c, &auth.Mode, request.NoAuth, "None")
				ui.Radio(c, &auth.Mode, request.PastedCookies, "Paste cookies")
				ui.Radio(c, &auth.Mode, request.FromBrowser, "From browser")
			}).Row().Gap(16)
		}).Description(map[request.AuthMode]string{
			request.NoAuth:        "Public videos only.",
			request.PastedCookies: "Netscape cookies.txt only. Kept in a private temporary file for the download, then deleted.",
			request.FromBrowser:   "Chromium browsers must be quit first, and macOS will ask for Keychain access.",
		}[auth.Mode])

		switch auth.Mode {
		case request.PastedCookies:
			ui.Field(c, "Jar", func() {
				ui.Column(c).Gap(6).Children(func() {
					ui.TextArea(c, &auth.Cookies).Placeholder("Paste Netscape cookies.txt contents").Font("monospace").FontSize(11).Height(90)
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						if ui.Button(c, "Paste from clipboard").Clicked() {
							auth.Cookies = a.host.ReadClipboard()
						}
						if ui.Button(c, "Load file…").Clicked() {
							a.loadCookieFile()
						}
						if ui.Button(c, "Clear").Disabled(auth.Cookies == "").Clicked() {
							auth.Cookies = ""
						}
						ui.Spacer(c)
						ui.Text(c, cookieSummary(auth.Cookies)).FontSize(12).TextColor(c.Theme().TextMuted)
					})
				})
			}).Error(a.cookieError(problems))
		case request.FromBrowser:
			ui.Field(c, "From", func() { choice(c, &auth.Browser, request.Browsers, browserLabel) })
			ui.Field(c, "Profile", func() { ui.TextInput(c, &auth.Profile).Placeholder("Optional").Width(200) })
		}
	}).Disabled(a.running())
}

func (a *App) cookieError(problems request.Problems) string {
	if a.cookieNotice != "" {
		return a.cookieNotice
	}
	if a.form.Auth.Cookies != "" {
		return problems.Cookies
	}
	return ""
}

func (a *App) destinationSection(c *ui.Context) {
	ui.Fieldset(c, "Destination", func() {
		ui.Field(c, "Folder", func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.form.OutputDir).SingleLine().Grow(1).Basis(0).Tooltip(a.form.OutputDir)
				if ui.Button(c, "Choose…").Clicked() {
					a.chooseFolder()
				}
			})
		})
	}).Disabled(a.running())
}

// footer shows the job's status and the actions on it; ready enables Download.
func (a *App) footer(c *ui.Context, ready bool) {
	t := c.Theme()
	s := a.job
	ui.Column(c).Gap(8).Padding(12, 16).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			status := ui.Text(c, statusText(s)).Bold()
			if s.Status == job.Failed {
				status.TextColor(t.Danger)
			}
			ui.Spacer(c)
			if speed := speedText(s); speed != "" {
				ui.Text(c, speed).FontSize(12).TextColor(t.TextMuted)
			}
		})
		if a.running() {
			ui.Progress(c, s.Progress)
		}
		switch {
		case s.Status == job.Failed && s.Error != "":
			ui.Text(c, s.Error).FontSize(12).TextColor(t.TextMuted).Selectable()
		case a.running() && s.Title != "":
			ui.Text(c, s.Title).FontSize(12).TextColor(t.TextMuted).SingleLine()
		}
		if msg, tone := a.ytdlpUpdate.line(); msg != "" {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				if a.ytdlpUpdate.status == checking {
					ui.Spinner(c).Size(12, 12)
				}
				color := map[updateTone]ui.Color{toneMuted: t.TextMuted, toneSuccess: t.Success, toneWarning: t.Warning}[tone]
				line := ui.Text(c, msg).FontSize(12).TextColor(color).Selectable()
				if a.ytdlpUpdate.status == updateComplete && !a.ytdlpUpdate.result.OK {
					line.Tooltip(a.ytdlpUpdate.result.Error)
				}
			})
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Toggle(c, &a.logOpen, "Log")
			if s.File != "" && !a.running() && ui.Button(c, "Reveal in Finder").Clicked() {
				a.host.Reveal(s.File)
			}
			if s.Status == job.Failed && a.tools.YtDLP.Updatable() {
				if ui.Button(c, "Update yt-dlp").Disabled(a.ytdlpUpdate.status == checking).
					Tooltip("Get the latest yt-dlp, and try the download again if there's a newer one").Clicked() {
					a.UpdateYtDLP()
				}
			}
			ui.Spacer(c)
			if a.running() {
				if ui.Button(c, "Cancel").Disabled(s.Status == job.Cancelling).Clicked() {
					a.runner.Cancel()
				}
			} else if ui.PrimaryButton(c, "Download").Disabled(!ready).Clicked() {
				a.startDownload()
			}
		})
	})
}

func (a *App) logDrawer(c *ui.Context) {
	t := c.Theme()
	lines := a.job.Log
	ui.Column(c).Height(220).Children(func() {
		ui.List(c, &a.log, len(lines), func(i int) {
			ui.Text(c, lines[i]).Font("monospace").FontSize(11).Selectable()
		}).Grow(1).Padding(6, 16)
		ui.Row(c).Gap(6).Padding(6, 16).AlignItems(ui.Center).Children(func() {
			ui.Text(c, plural(len(lines), "line")).FontSize(12).TextColor(t.TextMuted)
			ui.Spacer(c)
			if ui.Button(c, "Copy").Disabled(len(lines) == 0).Clicked() {
				a.host.WriteClipboard(strings.Join(lines, "\n"))
			}
		})
	})
}

// choice is a menu button picking one of options into *value.
func choice[T comparable](c *ui.Context, value *T, options []T, label func(T) string) ui.Element {
	return ui.MenuButton(c, label(*value), func(m *ui.Menu) {
		for _, o := range options {
			if m.Item(label(o)).Checked(*value == o).Chosen() {
				*value = o
			}
		}
	})
}

// --- Labels ---

func statusText(s job.State) string {
	switch s.Status {
	case job.Starting:
		return "Starting…"
	case job.Downloading:
		return "Downloading"
	case job.Processing:
		return map[ytdlp.Phase]string{
			ytdlp.Merging:    "Merging video and audio…",
			ytdlp.Extracting: "Extracting audio…",
			ytdlp.Metadata:   "Writing metadata…",
			ytdlp.Subtitles:  "Fetching subtitles…",
		}[s.Phase]
	case job.Cancelling:
		return "Cancelling…"
	case job.Done:
		return "Done"
	case job.Failed:
		return "Failed"
	case job.Cancelled:
		return "Cancelled"
	}
	return "Ready"
}

func heightLabel(h int) string {
	switch h {
	case 0:
		return "Best available"
	case 2160:
		return "2160p (4K)"
	case 1440:
		return "1440p (2K)"
	}
	return fmt.Sprintf("%dp", h)
}

func containerLabel(v request.Container) string {
	if v == request.MKV {
		return "MKV (never re-encodes)"
	}
	return "MP4 (most compatible)"
}

func formatLabel(f request.AudioFormat) string {
	return map[request.AudioFormat]string{
		request.MP3:  "MP3",
		request.M4A:  "M4A (AAC)",
		request.Opus: "Opus",
		request.FLAC: "FLAC (lossless)",
		request.WAV:  "WAV (lossless)",
	}[f]
}

func bitrateLabel(kbps int) string {
	if kbps == request.BestBitrate {
		return "Best available"
	}
	return fmt.Sprintf("%d kbps", kbps)
}

func browserLabel(b request.Browser) string {
	s := string(b)
	return strings.ToUpper(s[:1]) + s[1:]
}

func cookieSummary(text string) string {
	if text == "" {
		return "nothing pasted yet"
	}
	if n := cookies.Count(text); n > 0 {
		return plural(n, "cookie")
	}
	return "no cookies recognised"
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// speedText is "3.1MiB/s · ETA 00:21", with whichever parts are known.
func speedText(s job.State) string {
	parts := []string{}
	if s.Speed != "" {
		parts = append(parts, s.Speed)
	}
	if s.ETA != "" {
		parts = append(parts, "ETA "+s.ETA)
	}
	return strings.Join(parts, " · ")
}
