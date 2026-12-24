package scheduler

import (
	"context"
	"io"
	"slices"
	"testing"

	"github.com/mostlygeek/llama-swap/internal/config"
	"github.com/mostlygeek/llama-swap/internal/logmon"
	"github.com/mostlygeek/llama-swap/internal/process"
	"github.com/mostlygeek/llama-swap/internal/swaputil"
)

func TestFIFO_ReportsPhases(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"], eff.states["b"] = process.StateStopped, process.StateStopped
	planner := &stubPlanner{evict: map[string][]string{"a": {"b"}, "b": {"a"}}}
	s := NewFIFO("test", logmon.NewWriter(io.Discard), planner, config.FifoConfig{}, nil, eff)

	var phases []string
	ctx := swaputil.WithPhaseReporter(context.Background(), func(phase, _ string) {
		if len(phases) == 0 || phases[len(phases)-1] != phase {
			phases = append(phases, phase)
		}
	})

	s.OnRequest(HandlerReq{Model: "a", Ctx: context.Background()})
	req := HandlerReq{Model: "b"}
	req.Ctx = ctx
	s.OnRequest(req)
	if want := []string{"queued"}; !slices.Equal(phases, want) {
		t.Fatalf("while a loads: phases = %v, want %v", phases, want)
	}

	eff.states["a"] = process.StateReady
	s.OnSwapDone(SwapDone{ModelID: "a"})
	s.OnServeDone(ServeDoneEvent{ModelID: "a"})
	eff.states["b"] = process.StateReady
	s.OnSwapDone(SwapDone{ModelID: "b"})
	if want := []string{"queued", "loading", "running"}; !slices.Equal(phases, want) {
		t.Fatalf("phases = %v, want %v", phases, want)
	}
}
