package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mostlygeek/llama-swap/internal/swaputil"
)

// TestServer_InterimStatusIsNotFinal checks that the "100 Continue" a reverse
// proxy forwards ahead of the answer does not stand in for the answer's status.
func TestServer_InterimStatusIsNotFinal(t *testing.T) {
	statusOf := map[string]func(http.ResponseWriter, *http.Request) (http.ResponseWriter, func() int){
		"access log": func(w http.ResponseWriter, _ *http.Request) (http.ResponseWriter, func() int) {
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			return rec, func() int { return rec.status }
		},
		"metrics": func(w http.ResponseWriter, _ *http.Request) (http.ResponseWriter, func() int) {
			rec := newBodyCopier(w)
			return rec, func() int { return rec.status }
		},
		"upstream log": func(w http.ResponseWriter, _ *http.Request) (http.ResponseWriter, func() int) {
			rec := &upstreamLogWriter{ResponseWriter: w, status: http.StatusOK}
			return rec, func() int { return rec.status }
		},
		"in-flight tracker": func(w http.ResponseWriter, r *http.Request) (http.ResponseWriter, func() int) {
			tracker := newInflightTracker()
			return &inflightResponseWriter{ResponseWriter: w, tracker: tracker, id: tracker.Add(r, func() {})}, nil
		},
		"upstream timeout": func(w http.ResponseWriter, r *http.Request) (http.ResponseWriter, func() int) {
			return &upstreamTimeoutWriter{ResponseWriter: w, r: r}, nil
		},
	}
	for name, wrap := range statusOf {
		t.Run(name, func(t *testing.T) {
			recorded := http.StatusInternalServerError
			startedEarly := false
			front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				wrapped, status := wrap(w, r)
				wrapped.WriteHeader(http.StatusContinue)
				if marker, ok := wrapped.(swaputil.StatusMarker); ok {
					startedEarly = marker.WroteHeader()
				}
				wrapped.WriteHeader(http.StatusInternalServerError)
				_, _ = wrapped.Write([]byte("no"))
				if status != nil {
					recorded = status()
				}
			}))
			resp, err := http.Post(front.URL, "text/plain", strings.NewReader("x"))
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			front.Close() // waits for the handler, so the reads below do not race it
			if resp.StatusCode != http.StatusInternalServerError {
				t.Errorf("client got %d, want 500", resp.StatusCode)
			}
			if recorded != http.StatusInternalServerError {
				t.Errorf("recorded %d, want 500", recorded)
			}
			if startedEarly {
				t.Error("the interim status counts as a started response")
			}
		})
	}
}
