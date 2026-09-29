package httpserver

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/hearmeout/hearmeout/services/server/internal/platform/observability"
)

func TestServerTimeoutDefaults(t *testing.T) {
	s := newTestServer(nil)
	hs := s.httpServer
	if hs.ReadTimeout != defaultReadTimeout || hs.WriteTimeout != defaultWriteTimeout || hs.IdleTimeout != defaultIdleTimeout {
		t.Fatalf("timeouts = %v/%v/%v, want %v/%v/%v", hs.ReadTimeout, hs.WriteTimeout, hs.IdleTimeout,
			defaultReadTimeout, defaultWriteTimeout, defaultIdleTimeout)
	}
	if hs.ReadHeaderTimeout != 10*time.Second {
		t.Fatalf("ReadHeaderTimeout = %v, want 10s", hs.ReadHeaderTimeout)
	}
}

// slowPost streams 512-byte chunks to url spread evenly over dur, like a
// phone on a weak uplink, and returns the response status (0 on transport error).
func slowPost(t *testing.T, url string, chunks int, dur time.Duration) int {
	t.Helper()
	pr, pw := io.Pipe()
	go func() {
		for i := 0; i < chunks; i++ {
			if _, err := pw.Write(make([]byte, 512)); err != nil {
				return
			}
			time.Sleep(dur / time.Duration(chunks))
		}
		_ = pw.Close()
	}()
	req, err := http.NewRequest(http.MethodPost, url, pr)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	return resp.StatusCode
}

func TestUploadPathsGetExtendedDeadline(t *testing.T) {
	readAll := func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			w.WriteHeader(http.StatusRequestTimeout)
			return
		}
		w.WriteHeader(http.StatusOK)
	}
	s := New(Options{
		Addr:            ":0",
		Logger:          observability.NewLogger("dev"),
		Metrics:         observability.NewMetrics(),
		ShutdownTimeout: time.Second,
		ReadTimeout:     250 * time.Millisecond,
		WriteTimeout:    250 * time.Millisecond,
		UploadPaths:     []string{"/upload"},
		UploadTimeout:   5 * time.Second,
		Register: func(mux *http.ServeMux) {
			mux.HandleFunc("POST /upload", readAll)
			mux.HandleFunc("POST /other", readAll)
		},
	})
	ts := httptest.NewUnstartedServer(nil)
	ts.Config = s.httpServer
	ts.Start()
	defer ts.Close()

	// ~1s body: well past the 250ms server-wide ReadTimeout.
	if got := slowPost(t, ts.URL+"/upload", 10, time.Second); got != http.StatusOK {
		t.Fatalf("slow upload on an upload path: status %d, want 200", got)
	}
	if got := slowPost(t, ts.URL+"/other", 10, time.Second); got == http.StatusOK {
		t.Fatal("slow body on a normal path succeeded; want the server ReadTimeout to cut it off")
	}
}
