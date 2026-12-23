package router

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mostlygeek/llama-swap/internal/config"
	"github.com/mostlygeek/llama-swap/internal/logmon"
	"github.com/mostlygeek/llama-swap/internal/swaputil"
)

type waitingResult struct {
	code    int
	body    string
	at      time.Time
	refused string
}

// waitingRig runs lo and side as tenants that may be loaded together, and hi as
// a tenant whose load pushes both out. None has a condition: only queued
// requests rank them.
func waitingRig(t *testing.T, loExtra string) (chat func(model, query string) <-chan waitingResult, logs *logmon.Group) {
	t.Helper()
	cfg, err := config.LoadConfigFromReader(strings.NewReader(fmt.Sprintf(`
logLevel: info
unloadTimeout: 10
models:
  lo:
    cmd: %[1]s --port ${PORT} --silent --respond lo
  hi:
    cmd: %[1]s --port ${PORT} --silent --respond hi
  side:
    cmd: %[1]s --port ${PORT} --silent --respond side
matrix:
  sets:
    together: "lo & side"
    alone: "hi"
tenants:
  hi:
    models: [hi]
    priority: 10
    interval: 1
  side:
    models: [side]
    priority: 2
    interval: 1
  lo:
    models: [lo]
    priority: 1
    interval: 1
    onBlocked: refuse
    %[2]s
`, responderPath(t), loExtra)))
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	logs = logmon.NewGroup(io.Discard, false, false, false)
	rt, err := NewMatrix(cfg, logs)
	if err != nil {
		t.Fatalf("NewMatrix: %v", err)
	}
	t.Cleanup(func() { rt.Shutdown(5 * time.Second) })

	return func(model, query string) <-chan waitingResult {
		out := make(chan waitingResult, 1)
		go func() {
			body := fmt.Sprintf(`{"model": %q, "messages": [{"role": "user", "content": "x"}]}`, model)
			req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions"+query, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			rt.ServeHTTP(rec, req)
			data, _ := swaputil.ReadContext(req.Context())
			out <- waitingResult{rec.Code, rec.Body.String(), time.Now(), data.Metadata[swaputil.RefusedKey]}
		}()
		return out
	}, logs
}

// A queued hi request refuses new lo requests, lets the running one finish and
// then loads.
func TestTenants_WaitingRequestStopsNewLowerOnes(t *testing.T) {
	chat, _ := waitingRig(t, "")
	if r := <-chat("lo", ""); r.code != http.StatusOK {
		t.Fatalf("lo warm-up: %d %s", r.code, r.body)
	}
	running := chat("lo", "?wait=2s")
	time.Sleep(300 * time.Millisecond)
	hi := chat("hi", "")
	time.Sleep(300 * time.Millisecond)

	late := <-chat("lo", "")
	if late.code != http.StatusTooManyRequests || !strings.Contains(late.body, "waiting for the GPU") {
		t.Fatalf("lo while hi waits: %d %s, want a 429 naming the waiting request", late.code, late.body)
	}
	if late.refused != "tenant_blocked" {
		t.Fatalf("refused request is marked %q, want tenant_blocked", late.refused)
	}
	r, h := <-running, <-hi
	if r.code != http.StatusOK {
		t.Fatalf("running lo request: %d %s, want it to finish", r.code, r.body)
	}
	if h.code != http.StatusOK || h.at.Before(r.at) {
		t.Fatalf("hi: %d %s, want 200 after the running lo request", h.code, h.body)
	}
}

// With evictAfter the running lo request is cut off once hi has waited that
// long, and gets the tenant 429.
func TestTenants_EvictAfterCutsOffRunningRequest(t *testing.T) {
	chat, logs := waitingRig(t, "evictAfter: 1")
	if r := <-chat("lo", ""); r.code != http.StatusOK {
		t.Fatalf("lo warm-up: %d %s", r.code, r.body)
	}
	running := chat("lo", "?wait=30s")
	time.Sleep(300 * time.Millisecond)
	start := time.Now()
	hi := chat("hi", "")

	select {
	case h := <-hi:
		if h.code != http.StatusOK {
			t.Fatalf("hi: %d %s", h.code, h.body)
		}
		if waited := h.at.Sub(start); waited < time.Second {
			t.Fatalf("hi served after %s, want at least evictAfter", waited)
		}
	case <-time.After(20 * time.Second):
		t.Fatalf("hi still waiting; log:\n%s", logs.ProxyLogs.GetHistory())
	}
	select {
	case r := <-running:
		if r.code != http.StatusTooManyRequests || !strings.Contains(r.body, "cut off") {
			t.Fatalf("cut off lo request: %d %q, want the tenant 429", r.code, r.body)
		}
		if r.refused != "tenant_blocked" {
			t.Fatalf("cut off request is marked %q, want tenant_blocked", r.refused)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("cut off lo request never returned")
	}
}

// evictAfter belongs to the tenant being cut off: with hi waiting for both, lo
// is cut off at once while side, which sets none, finishes its answer.
func TestTenants_EvictAfterLeavesOtherTenantsAlone(t *testing.T) {
	chat, _ := waitingRig(t, "evictAfter: 0")
	for _, model := range []string{"lo", "side"} {
		if r := <-chat(model, ""); r.code != http.StatusOK {
			t.Fatalf("%s warm-up: %d %s", model, r.code, r.body)
		}
	}
	lo, side := chat("lo", "?wait=30s"), chat("side", "?wait=3s")
	time.Sleep(300 * time.Millisecond)
	hi := chat("hi", "")

	l, s, h := <-lo, <-side, <-hi
	if l.code != http.StatusTooManyRequests || !l.at.Before(s.at) {
		t.Fatalf("lo: %d %s, want a 429 before side's answer", l.code, l.body)
	}
	if s.code != http.StatusOK {
		t.Fatalf("side: %d %s, want it to finish", s.code, s.body)
	}
	if h.code != http.StatusOK || h.at.Before(s.at) {
		t.Fatalf("hi: %d %s, want 200 after side's answer", h.code, h.body)
	}
}
