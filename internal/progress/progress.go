// Package progress renders transient fetch status and retry notices on stderr.
package progress

import (
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/zunh-dev/album-covers/internal/catalog"
	"github.com/zunh-dev/album-covers/internal/httpclient"
	"github.com/zunh-dev/album-covers/internal/style"
)

const tickInterval = 100 * time.Millisecond

var spinnerFrames = [...]string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// Progress receives fetch lifecycle and retry notifications.
type Progress interface {
	httpclient.RetryObserver
	Start(service catalog.Service)
	Finish()
}

// Nop ignores all progress notifications.
type Nop struct{}

// Start implements Progress.
func (Nop) Start(catalog.Service) {}

// Finish implements Progress.
func (Nop) Finish() {}

// Waiting implements httpclient.RetryObserver.
func (Nop) Waiting(httpclient.Wait) {}

// Resumed implements httpclient.RetryObserver.
func (Nop) Resumed() {}

// Spinner draws a Braille spinner on stderr when stderr is a terminal:
//
//	⠋ Fetching releases from TIDAL…
//	⠙ Fetching releases from TIDAL… rate limited, retrying in 4s
//
// When stderr is not a terminal, nothing is drawn for the spinner itself, and
// retry pauses are printed as plain lines so logs still explain the waits.
type Spinner struct {
	w       io.Writer
	palette style.Palette
	isTTY   bool

	mu      sync.Mutex
	service catalog.Service
	message string
	frame   int
	running bool
	stopCh  chan struct{}
	wg      sync.WaitGroup
}

// NewSpinner creates a Spinner writing to w.
func NewSpinner(w io.Writer, palette style.Palette) *Spinner {
	return newSpinner(w, palette, style.IsTerminal(w))
}

func newSpinner(w io.Writer, palette style.Palette, isTTY bool) *Spinner {
	return &Spinner{
		w:       w,
		palette: palette,
		isTTY:   isTTY,
	}
}

// Start begins displaying the spinner for service.
func (s *Spinner) Start(service catalog.Service) {
	s.mu.Lock()
	s.service = service
	s.message = s.baseMessageLocked()
	if !s.isTTY || s.running {
		s.mu.Unlock()
		return
	}
	s.running = true
	s.frame = 0
	s.stopCh = make(chan struct{})
	stopCh := s.stopCh
	s.drawLocked()
	s.mu.Unlock()

	s.wg.Go(func() {
		ticker := time.NewTicker(tickInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				s.mu.Lock()
				if s.running {
					s.frame = (s.frame + 1) % len(spinnerFrames)
					s.drawLocked()
				}
				s.mu.Unlock()
			}
		}
	})
}

// Finish stops the spinner and clears its line from the terminal.
func (s *Spinner) Finish() {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	s.running = false
	close(s.stopCh)
	s.mu.Unlock()

	s.wg.Wait()

	s.mu.Lock()
	_, _ = fmt.Fprint(s.w, "\r\x1b[2K")
	s.mu.Unlock()
}

// Waiting updates the spinner message or writes a plain notice when not a TTY.
func (s *Spinner) Waiting(wait httpclient.Wait) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.isTTY {
		serviceName := "The service"
		if s.service != "" {
			serviceName = s.service.Name()
		}
		_, _ = fmt.Fprintf(s.w, "%s %s; retrying in %s\n", serviceName, formatReason(wait.Status), formatSeconds(wait.Duration))
		return
	}

	reason := fmt.Sprintf("HTTP %d", wait.Status)
	if wait.Status == http.StatusTooManyRequests {
		reason = "rate limited"
	}
	s.message = fmt.Sprintf("%s %s, retrying in %s", s.baseMessageLocked(), reason, formatSeconds(wait.Duration))
	if s.running {
		s.drawLocked()
	}
}

// Resumed restores the base spinner message after a retry pause.
func (s *Spinner) Resumed() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.message = s.baseMessageLocked()
	if s.running {
		s.drawLocked()
	}
}

func (s *Spinner) baseMessageLocked() string {
	name := "the service"
	if s.service != "" {
		name = s.service.Name()
	}
	return fmt.Sprintf("Fetching releases from %s…", name)
}

func (s *Spinner) drawLocked() {
	frame := s.palette.Dim(spinnerFrames[s.frame])
	msg := s.palette.Dim(s.message)
	_, _ = fmt.Fprintf(s.w, "\r\x1b[2K%s %s", frame, msg)
}

func formatReason(status int) string {
	if status == http.StatusTooManyRequests {
		return "is rate limiting requests"
	}
	return fmt.Sprintf("answered HTTP %d", status)
}

func formatSeconds(d time.Duration) string {
	if d%time.Second == 0 {
		return fmt.Sprintf("%ds", int64(d/time.Second))
	}
	return fmt.Sprintf("%.1fs", d.Seconds())
}
