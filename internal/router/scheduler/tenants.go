package scheduler

import (
	"context"
	"errors"
	"slices"
)

// TenantGate is the tenant admission check (internal/tenants). Effects
// implementations that also implement it have every request checked; ones that
// do not admit everything.
type TenantGate interface {
	// TenantBlock reports why model may not load now, or nil when it may.
	// refuse says to fail the request with the reason instead of holding it
	// in the queue. ctx is the request's context. alongside is the models
	// that stay loaded if model loads. waiting is the models with waiting
	// requests whose load would push model out.
	TenantBlock(ctx context.Context, model string, alongside, waiting []string) (reason error, refuse bool)
	// TenantRecord logs that a request for model was held (refuse false)
	// or refused because of reason.
	TenantRecord(model string, reason error, refuse bool)
}

// tenantBlock asks the gate about req's model; without a gate nothing is
// blocked. The gate is told what stays loaded alongside the model: running
// processes and in-flight swap targets, less what its own swap would evict.
func (s *FIFO) tenantBlock(req HandlerReq) (error, bool) {
	if s.gate == nil {
		return nil, false
	}
	alongside := s.alongside(req.Model)
	var waiting []string
	for _, w := range s.waitingModels() {
		if w != req.Model && slices.Contains(s.evictionWith(w, req.Model), req.Model) && s.fits(w) {
			waiting = append(waiting, w)
		}
	}
	return s.gate.TenantBlock(req.Ctx, req.Model, alongside, waiting)
}

// fits reports whether the GPU memory checks would let model load once its own
// swap has evicted. A model they hold can't start however long lower tenants
// stay away, so it holds none of their requests back.
func (s *FIFO) fits(model string) bool {
	reason, _ := s.gate.TenantBlock(context.Background(), model, s.alongside(model), nil)
	var unfit interface{ Unfit() }
	return !errors.As(reason, &unfit)
}

// alongside is the models that stay loaded if model loads.
func (s *FIFO) alongside(model string) []string {
	running := s.runningSet(model)
	evict := s.planner.EvictionFor(model, running)
	return slices.DeleteFunc(running, func(id string) bool { return slices.Contains(evict, id) })
}

// waitingModels is the models that queued requests, or callers of an
// in-flight swap, are waiting for.
func (s *FIFO) waitingModels() []string {
	var out []string
	for _, req := range s.queued {
		if !slices.Contains(out, req.Model) {
			out = append(out, req.Model)
		}
	}
	for id, sw := range s.active {
		if len(sw.waiters) > 0 && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// evictionWith is what loading target would push out if other were loaded.
func (s *FIFO) evictionWith(target, other string) []string {
	running := s.runningSet(target)
	if !slices.Contains(running, other) {
		running = append(running, other)
		slices.Sort(running)
	}
	return s.planner.EvictionFor(target, running)
}

// BusyInTheWay maps each model with queued requests to the models still
// serving requests that its load would push out; none for a model the GPU
// memory checks hold, since cutting them off would not let it load. Only the
// run-loop goroutine may call it.
func (s *FIFO) BusyInTheWay() map[string][]string {
	out := make(map[string][]string)
	for _, req := range s.queued {
		if _, done := out[req.Model]; done {
			continue
		}
		var busy []string
		for _, id := range s.planner.EvictionFor(req.Model, s.runningSet(req.Model)) {
			if s.inFlight[id] > 0 && (s.gate == nil || s.fits(req.Model)) {
				busy = append(busy, id)
			}
		}
		out[req.Model] = busy
	}
	return out
}

// OnTenantsChanged re-runs the queue after a tenant's condition changed or a
// lower tenant finished stopping, so held requests can proceed.
func (s *FIFO) OnTenantsChanged() {
	s.drainQueue()
}

// tenantRecord reports a hold or refuse to the gate.
func (s *FIFO) tenantRecord(model string, reason error, refuse bool) {
	if s.gate != nil {
		s.gate.TenantRecord(model, reason, refuse)
	}
}

// QueueLen counts every queued request, held or not. It reads the queue, so
// only the run-loop goroutine may call it.
func (s *FIFO) QueueLen() int { return len(s.queued) }

// HeldRequests counts queued requests the tenant gate blocks, by model. It
// reads the queue, so only the run-loop goroutine may call it.
func (s *FIFO) HeldRequests() map[string]int {
	held := make(map[string]int)
	for _, req := range s.queued {
		if blocked, _ := s.tenantBlock(req); blocked != nil {
			held[req.Model]++
		}
	}
	return held
}
