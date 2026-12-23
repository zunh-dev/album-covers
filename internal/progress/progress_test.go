package progress

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zunh-dev/album-covers/internal/catalog"
	"github.com/zunh-dev/album-covers/internal/httpclient"
	"github.com/zunh-dev/album-covers/internal/style"
)

func TestFormatsWaits(t *testing.T) {
	t.Parallel()

	if got := formatSeconds(4 * time.Second); got != "4s" {
		t.Fatalf("4s = %q", got)
	}
	if got := formatSeconds(500 * time.Millisecond); got != "0.5s" {
		t.Fatalf("500ms = %q", got)
	}
	if got := formatReason(429); got != "is rate limiting requests" {
		t.Fatalf("429 reason = %q", got)
	}
	if got := formatReason(503); got != "answered HTTP 503" {
		t.Fatalf("503 reason = %q", got)
	}
}

func TestSpinnerNonTTYPrintsWaitLinesOnly(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	s := newSpinner(&buf, style.Plain(), false)
	s.Start(catalog.ServiceTidal)
	s.Waiting(httpclient.Wait{Status: 429, Duration: 4 * time.Second})
	s.Resumed()
	s.Waiting(httpclient.Wait{Status: 503, Duration: 500 * time.Millisecond})
	s.Finish()

	want := "TIDAL is rate limiting requests; retrying in 4s\nTIDAL answered HTTP 503; retrying in 0.5s\n"
	if buf.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", buf.String(), want)
	}
}

type safeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestSpinnerTTYTicksAndClears(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		buf := &safeBuffer{}
		s := newSpinner(buf, style.Plain(), true)
		s.Start(catalog.ServiceTidal)
		time.Sleep(250 * time.Millisecond)
		synctest.Wait()

		s.Waiting(httpclient.Wait{Status: 429, Duration: 4 * time.Second})
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()

		s.Resumed()
		s.Finish()
		// Calling Finish twice must be a safe no-op.
		s.Finish()

		out := buf.String()
		if !strings.Contains(out, "⠋ Fetching releases from TIDAL…") {
			t.Errorf("missing initial spinner frame in %q", out)
		}
		if !strings.Contains(out, "⠙ Fetching releases from TIDAL…") {
			t.Errorf("missing ticked spinner frame in %q", out)
		}
		if !strings.Contains(out, "Fetching releases from TIDAL… rate limited, retrying in 4s") {
			t.Errorf("missing rate-limit message in %q", out)
		}
		if !strings.HasSuffix(out, "\r\x1b[2K") {
			t.Errorf("spinner did not clear terminal line on finish: %q", out)
		}
	})
}
