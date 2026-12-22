package scheduler

import (
	"errors"
	"slices"
	"testing"

	"github.com/mostlygeek/llama-swap/internal/process"
)

// A queued request is reported to the gate for every model its load would push
// out, loaded or not, and for none it could run beside.
func TestTenants_FIFOTellsGateWhoIsWaiting(t *testing.T) {
	eff := newGatedEffects()
	eff.states["lo"] = process.StateReady
	eff.states["hi"] = process.StateStopped
	eff.states["beside"] = process.StateStopped
	s := newFIFO(&stubPlanner{evict: map[string][]string{"hi": {"lo"}}}, eff)

	first := reqCh("lo")
	s.OnRequest(first) // in flight
	hi := reqCh("hi")
	s.OnRequest(hi) // queued behind it
	s.OnRequest(reqCh("lo"))
	if got := eff.waiting["lo"]; !slices.Equal(got, []string{"hi"}) {
		t.Fatalf("waiting for lo = %v, want [hi]", got)
	}
	s.OnRequest(reqCh("beside"))
	if got := eff.waiting["beside"]; len(got) != 0 {
		t.Fatalf("waiting for beside = %v, want none", got)
	}
	if got := s.BusyInTheWay()["hi"]; !slices.Equal(got, []string{"lo"}) {
		t.Fatalf("busy in the way of hi = %v, want [lo]", got)
	}

	// A model the memory checks hold has nothing cut off for it, and holds no
	// lower request back.
	eff.blocked["hi"] = unfit{}
	if got := s.BusyInTheWay()["hi"]; len(got) != 0 {
		t.Fatalf("busy in the way of a model that cannot fit = %v, want none", got)
	}
	s.OnRequest(reqCh("lo"))
	if got := eff.waiting["lo"]; len(got) != 0 {
		t.Fatalf("waiting for lo while hi cannot fit = %v, want none", got)
	}
	delete(eff.blocked, "hi")

	s.OnCancel(hi)
	s.OnRequest(reqCh("lo"))
	if got := eff.waiting["lo"]; len(got) != 0 {
		t.Fatalf("waiting for lo after hi left = %v, want none", got)
	}
}

// A queued request refused while the queue drains holds back nothing behind it.
func TestTenants_FIFODrainForgetsRequestsThatLeft(t *testing.T) {
	eff := newGatedEffects()
	eff.states["lo"] = process.StateStopped
	eff.states["hi"] = process.StateStopped
	s := newFIFO(&stubPlanner{evict: map[string][]string{"hi": {"lo"}}}, eff)

	eff.blocked["hi"] = errors.New("held")
	eff.blocked["lo"] = errors.New("held")
	s.OnRequest(reqCh("hi"))
	s.OnRequest(reqCh("lo"))

	eff.refuse["hi"] = true
	delete(eff.blocked, "lo")
	s.OnTenantsChanged()
	if got := eff.waiting["lo"]; len(got) != 0 {
		t.Fatalf("waiting for lo after hi was refused = %v, want none", got)
	}
}

type unfit struct{}

func (unfit) Error() string { return "no memory" }
func (unfit) Unfit()        {}
