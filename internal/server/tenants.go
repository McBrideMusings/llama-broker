package server

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/mostlygeek/llama-swap/internal/config"
	"github.com/mostlygeek/llama-swap/internal/event"
	"github.com/mostlygeek/llama-swap/internal/hw"
	"github.com/mostlygeek/llama-swap/internal/router"
	"github.com/mostlygeek/llama-swap/internal/swaputil"
	"github.com/mostlygeek/llama-swap/internal/tenants"
)

// msgTypeTenantDecision carries one tenants.Decision on GET /api/events.
const msgTypeTenantDecision messageType = "tenantDecision"

// tenantStatus is implemented by local routers built from a config with
// tenants support.
type tenantStatus interface {
	TenantStatus() tenants.Status
}

// setTenantVRAM hands the tenant gate the card total from hardware detection,
// the configured reserve, external users and per-model vram, and the nvidia-smi
// reader. Both local routers implement router.VRAMSetter.
func setTenantVRAM(local router.LocalRouter, hardware *hw.HardwareSnapshot, cfg *config.Config) {
	v, ok := local.(router.VRAMSetter)
	if !ok {
		return
	}
	models := make(map[string]int, len(cfg.Models))
	for id, m := range cfg.Models {
		if m.VRAM > 0 {
			models[id] = m.VRAM
		}
	}
	v.ConfigureVRAM(tenants.TotalVRAMMiB(hardware), tenants.VRAMConfig{
		ReserveMiB: cfg.VRAMReserve, External: cfg.VRAMExternal, Models: models, Reader: hw.NvidiaMemoryUsedMiB,
	})
}

// handleAPITenants returns the VRAM total, reserve and running tenants' needs,
// and each tenant's priority, condition, busy state, loaded models and held
// request count. Without tenants the list is empty.
func (s *Server) handleAPITenants(w http.ResponseWriter, r *http.Request) {
	st := tenants.Status{VRAM: tenants.VRAMStatus{Running: []tenants.TenantNeed{}}, Tenants: []tenants.TenantStatus{}}
	if ts, ok := s.local.(tenantStatus); ok {
		st = ts.TenantStatus()
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(st)
}

// preload sends one hooks.on_startup.preload request for modelID and waits
// until it is served or the tenant gate holds it, so a held preload does not
// delay the models listed after it. A held request completes in the
// background once the gate opens.
func (s *Server) preload(modelID string) {
	tenants.Preload(s.shutdownCtx, func(ctx context.Context) {
		success := s.loadModel(ctx, modelID)
		if !success {
			s.logs.ProxyLogs.Errorf("failed to preload model %s", modelID)
		}
		event.Emit(swaputil.ModelPreloadedEvent{ModelName: modelID, Success: success})
	})
}

// startIdleLoad hands the local router the loader for a tenant's idleLoad
// model.
func (s *Server) startIdleLoad() {
	if r, ok := s.local.(router.IdleLoadStarter); ok {
		r.StartIdleLoad(s.loadModel)
	}
}

// loadModel sends a GET / for modelID through the local router, which loads the
// model if it was not running, and reports whether that worked. Any answer from
// the upstream counts, since not every upstream has a page at /.
func (s *Server) loadModel(ctx context.Context, modelID string) bool {
	ctx, upstreamAnswered := swaputil.WithUpstreamMark(ctx)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "/", nil)
	if err != nil {
		return false
	}
	req = req.WithContext(swaputil.SetContext(req.Context(), swaputil.ReqContextData{Model: modelID, ModelID: modelID, Metadata: make(map[string]string)}))

	dw := &discardResponseWriter{status: http.StatusOK}
	s.local.ServeHTTP(dw, req)
	if dw.status >= http.StatusBadRequest && !upstreamAnswered() {
		s.logs.ProxyLogs.Errorf("loading model %s: status %d", modelID, dw.status)
		return false
	}
	return true
}

// onTenantDecision forwards tenant decisions to an /api/events client.
func onTenantDecision(send func(messageEnvelope)) context.CancelFunc {
	return event.On(func(e tenants.TenantDecisionEvent) {
		if data, err := json.Marshal(e.Decision); err == nil {
			send(messageEnvelope{Type: msgTypeTenantDecision, Data: string(data)})
		}
	})
}
