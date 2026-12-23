package tenants

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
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
// serving requests that stand in its way. The evictAfter wait of a tenant
// starts when it first stands in a higher tenant's way and ends when it no
// longer does. The router's run loop calls it each turn.
func (m *Manager) SetWaiting(inTheWay map[string][]string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inTheWay = inTheWay
	for _, t := range m.tenants {
		t.waiting = slices.ContainsFunc(t.cfg.Members, func(id string) bool {
			_, ok := inTheWay[id]
			return ok
		})
		if t.cfg.EvictAfter == nil {
			continue
		}
		blocking := slices.ContainsFunc(m.tenants, func(h *tenant) bool {
			return len(m.standingInWayLocked(t, h)) > 0
		})
		switch {
		case !blocking && t.cutoff != nil:
			t.cutoff.Stop()
			t.cutoff = nil
		case blocking && t.cutoff == nil && !m.stopped:
			wait := time.Duration(*t.cfg.EvictAfter) * time.Second
			t.cutoff = time.AfterFunc(wait, func() { m.evict(t) })
		}
	}
}

// standingInWayLocked returns l's models whose running requests keep a queued
// request of h waiting; none unless h ranks above l.
func (m *Manager) standingInWayLocked(l, h *tenant) []string {
	if h.cfg.Priority <= l.cfg.Priority {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(l.cfg.Members), func(id string) bool {
		return !slices.ContainsFunc(h.cfg.Members, func(want string) bool {
			return slices.Contains(m.inTheWay[want], id)
		})
	})
}

// evict stops l's models still serving requests that higher tenants wait for,
// leaving out a tenant that something above it blocks anyway.
func (m *Manager) evict(l *tenant) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l.cutoff = nil
	if m.stopped || m.router == nil || l.stopping {
		return
	}
	var ids, waiters []string
	for _, h := range m.tenants {
		inWay := m.standingInWayLocked(l, h)
		if len(inWay) == 0 || m.blockerLocked(h) != nil || m.pendingLocked(h) != nil {
			continue
		}
		waiters = append(waiters, h.name)
		for _, id := range inWay {
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
				m.cuts[id]++
			}
		}
	}
	if len(ids) == 0 {
		return
	}
	reason := fmt.Sprintf("cutting off requests on %v: they kept a request for tenants %v waiting %ds (evictAfter)",
		ids, waiters, *l.cfg.EvictAfter)
	m.stopLocked(m.router, l, ids, reason, "queued request of "+strings.Join(waiters, ", "))
}

// stopTimers ends every evictAfter wait; the router is shutting down.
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

// Evictable wraps next, which serves a request on model, so that a request
// cut off before its response started gets the tenant 429 with Retry-After
// instead of the proxy's error. A model whose tenant sets no evictAfter is
// unwrapped.
func (m *Manager) Evictable(model string, next http.HandlerFunc) http.HandlerFunc {
	if m == nil {
		return next
	}
	t := m.byModel[model]
	if t == nil || t.cfg.EvictAfter == nil {
		return next
	}
	// Counted before the request is handed over, so a cut right after counts.
	before := m.cutCount(model)
	return func(w http.ResponseWriter, r *http.Request) {
		next(&cutWriter{ResponseWriter: w, ctx: r.Context(), m: m, model: model, before: before}, r)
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
