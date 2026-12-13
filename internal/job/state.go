package job

import (
	"errors"
	"fmt"
	"os/exec"
	"syscall"

	"github.com/aatng-gh/ytgrab/internal/ytdlp"
)

// Status is where a job is in its life.
type Status string

const (
	Idle        Status = "idle"
	Starting    Status = "starting"
	Downloading Status = "downloading"
	Processing  Status = "processing" // see State.Phase
	Cancelling  Status = "cancelling"
	Done        Status = "done"
	Failed      Status = "failed"
	Cancelled   Status = "cancelled"
)

// Running reports whether a process is (or is about to be) alive.
func (s Status) Running() bool {
	return s == Starting || s == Downloading || s == Processing || s == Cancelling
}

// maxLogLines caps State.Log.
const maxLogLines = 2000

// State is everything the view shows about the current or last job. Runner
// hands out copies, so the view never shares memory with the runner.
type State struct {
	Status Status
	// Phase is set while Status is Processing.
	Phase ytdlp.Phase
	// Progress is 0…1, or -1 when indeterminate.
	Progress   float64
	Speed, ETA string
	Title      string
	// Error is the last error yt-dlp reported, or why the job failed.
	Error string
	// File is the last file yt-dlp wrote, for Reveal in Finder.
	File string
	// Log is the command line and every output line except progress, newest
	// last, ending with the outcome.
	Log []string
}

func (s *State) log(line string) {
	s.Log = append(s.Log, line)
	if over := len(s.Log) - maxLogLines; over > 0 {
		s.Log = append(s.Log[:0], s.Log[over:]...)
	}
}

func (s *State) apply(line string, parsed ytdlp.Line) {
	active := s.Status != Cancelling && s.Status.Running()
	if p := parsed.Progress; p != nil {
		if !active {
			return
		}
		s.Status, s.Phase = Downloading, ""
		s.Progress = -1
		if p.Percent >= 0 {
			s.Progress = min(max(p.Percent/100, 0), 1)
		}
		s.Speed, s.ETA = p.Speed, p.ETA
		if p.Title != "" {
			s.Title = p.Title
		}
		return
	}
	s.log(line)
	if parsed.File != "" {
		s.File = parsed.File
	}
	if parsed.Error != "" {
		s.Error = parsed.Error
	}
	if parsed.Phase != "" && active {
		s.Status, s.Phase = Processing, parsed.Phase
		s.Progress, s.Speed, s.ETA = -1, "", ""
	}
}

func (s *State) finish(err error) {
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		s.Status, s.Progress = Done, 1
	case s.Status == Cancelling:
		s.Status = Cancelled
	case errors.As(err, &exitErr) && !exitErr.Exited():
		// A crash, or something else killing it: not the user's cancel.
		s.Status = Failed
		sig := exitErr.Sys().(syscall.WaitStatus).Signal()
		s.Error = fmt.Sprintf("yt-dlp stopped unexpectedly (%v).", sig)
	default:
		s.Status = Failed
		if s.Error == "" {
			code := -1
			if exitErr != nil {
				code = exitErr.ExitCode()
			}
			s.Error = fmt.Sprintf("yt-dlp exited with code %d.", code)
		}
	}
	if s.Status != Done {
		s.Progress = 0
	}
	s.Phase, s.Speed, s.ETA = "", "", ""
	outcome := map[Status]string{Done: "Done", Cancelled: "Cancelled", Failed: s.Error}[s.Status]
	s.log("— " + outcome + " —")
}
