package tenants

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/mostlygeek/llama-swap/internal/swaputil"
)

// waiterLocked returns the highest-priority tenant above t that owns one of
// the waiting models.
func (m *Manager) waiterLocked(t *tenant, waiting []string) *tenant {
	for _, h := range m.tenants {
		if h.cfg.Priority <= t.cfg.Priority {
			return nil
		}
		if slices.ContainsFunc(waiting, func(id string) bool { return m.byModel[id] == h }) {
			return h
		}
	}
	return nil
}

// SetWaiting takes, for each model with queued requests, the models still
// serving requests that stand in its way. The wait of a tenant that sets
// interruptAfter starts when a lower tenant first stands in its way and ends
// when its last queued request leaves. The router's run loop calls it each
// turn.
func (m *Manager) SetWaiting(inTheWay map[string][]string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inTheWay = inTheWay
	for _, t := range m.tenants {
		t.waiting = false
		blocked := false
		for _, id := range t.cfg.Members {
			busy, ok := inTheWay[id]
			t.waiting = t.waiting || ok
			blocked = blocked || slices.ContainsFunc(busy, func(b string) bool { return m.ranksBelow(b, t) })
		}
		switch {
		case !t.waiting && t.cutoff != nil:
			t.cutoff.Stop()
			t.cutoff = nil
		case blocked && t.cutoff == nil && t.cfg.InterruptAfter != nil && !m.stopped:
			wait := time.Duration(*t.cfg.InterruptAfter) * time.Second
			t.cutoff = time.AfterFunc(wait, func() { m.interrupt(t) })
		}
	}
}

// ranksBelow reports whether model belongs to a tenant ranked below h.
func (m *Manager) ranksBelow(model string, h *tenant) bool {
	l := m.byModel[model]
	return l != nil && l.cfg.Priority < h.cfg.Priority
}

// interrupt stops the lower models still serving requests that h waits for,
// unless something above h blocks it anyway.
func (m *Manager) interrupt(h *tenant) {
	m.mu.Lock()
	defer m.mu.Unlock()
	h.cutoff = nil
	if !h.waiting || m.stopped || m.router == nil || m.blockerLocked(h) != nil || m.pendingLocked(h) != nil {
		return
	}
	busy := make(map[string]bool)
	for _, want := range h.cfg.Members {
		for _, id := range m.inTheWay[want] {
			busy[id] = true
		}
	}
	for _, l := range m.tenants {
		if l.cfg.Priority >= h.cfg.Priority || l.stopping {
			continue
		}
		var ids []string
		for _, id := range l.cfg.Members {
			if busy[id] {
				ids = append(ids, id)
				m.cuts[id]++
			}
		}
		if len(ids) == 0 {
			continue
		}
		reason := fmt.Sprintf("cutting off requests on %v: a request for tenant %s (priority %d) has waited %ds (interruptAfter)",
			ids, h.name, h.cfg.Priority, *h.cfg.InterruptAfter)
		m.stopLocked(m.router, l, ids, reason, "queued request of "+h.name)
	}
}

// stopTimers ends every interruptAfter wait; the router is shutting down.
func (m *Manager) stopTimers() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopped = true
	for _, t := range m.tenants {
		if t.cutoff != nil {
			t.cutoff.Stop()
			t.cutoff = nil
		}
	}
}

// Interruptible wraps next, which serves a request on model, so that a request
// cut off before its response started gets the tenant 429 with Retry-After
// instead of the proxy's error. A model no tenant can interrupt is unwrapped.
func (m *Manager) Interruptible(model string, next http.HandlerFunc) http.HandlerFunc {
	if m == nil {
		return next
	}
	t := m.byModel[model]
	if t == nil || !slices.ContainsFunc(m.tenants, func(h *tenant) bool {
		return h.cfg.InterruptAfter != nil && h.cfg.Priority > t.cfg.Priority
	}) {
		return next
	}
	return func(w http.ResponseWriter, r *http.Request) {
		next(&cutWriter{ResponseWriter: w, ctx: r.Context(), m: m, model: model, before: m.cutCount(model)}, r)
	}
}

func (m *Manager) cutCount(model string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cuts[model]
}

// cutWriter replaces an error status written after its model was cut off.
type cutWriter struct {
	http.ResponseWriter
	ctx      context.Context
	m        *Manager
	model    string
	before   int
	started  bool
	replaced bool
}

func (w *cutWriter) WriteHeader(code int) {
	if w.started {
		return
	}
	w.started = code >= http.StatusOK
	if code < http.StatusInternalServerError || w.m.cutCount(w.model) == w.before {
		w.ResponseWriter.WriteHeader(code)
		return
	}
	w.replaced = true
	_ = swaputil.SetReqData(w.ctx, swaputil.RefusedKey, codeBlocked)
	h := w.Header()
	h.Del("Content-Length")
	maps.Copy(h, refusalHeader())
	w.ResponseWriter.WriteHeader(http.StatusTooManyRequests)
	_, _ = w.ResponseWriter.Write(refusalBody(
		fmt.Sprintf("request on model %s was cut off for a higher-priority tenant", w.model), codeBlocked))
}

func (w *cutWriter) Write(b []byte) (int, error) {
	if !w.started {
		w.WriteHeader(http.StatusOK)
	}
	if w.replaced {
		return len(b), nil
	}
	return w.ResponseWriter.Write(b)
}

func (w *cutWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *cutWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
