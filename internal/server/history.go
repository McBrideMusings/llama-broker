package server

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the daily counts take a time zone name

	"github.com/mostlygeek/llama-swap/internal/config"
	"github.com/mostlygeek/llama-swap/internal/event"
	"github.com/mostlygeek/llama-swap/internal/process"
	"github.com/mostlygeek/llama-swap/internal/store"
	"github.com/mostlygeek/llama-swap/internal/swaputil"
	"github.com/mostlygeek/llama-swap/internal/tenants"
)

const (
	defaultKeepDays = 30
	// eventFold is how long repeats of one refusal, hold, stop or problem are
	// counted on one line: a caller that retries at once would otherwise write
	// hundreds of lines a minute.
	eventFold    = 5 * time.Minute
	eventLimit   = 500
	maxEvents    = 20000
	storeTimeout = 5 * time.Second
)

func (s *Server) keepDays() int {
	if s.cfg.Store != nil && s.cfg.Store.KeepDays > 0 {
		return s.cfg.Store.KeepDays
	}
	return defaultKeepDays
}

// startHistory records GPU events and deletes history older than keepDays,
// until the server shuts down.
func (s *Server) startHistory() {
	// A server built by a test may have no store.
	if s.store == nil {
		return
	}
	cancelDecisions := event.On(func(e tenants.TenantDecisionEvent) {
		if ev, ok := decisionEvent(e.Decision); ok {
			s.addEvent(ev, eventFold)
		}
	})
	cancelStates := event.On(func(e swaputil.ProcessStateChangeEvent) {
		if ev, ok := stateEvent(e); ok {
			s.addEvent(ev, 0)
		}
	})
	go func() {
		defer cancelDecisions()
		defer cancelStates()
		tick := time.NewTicker(time.Hour)
		defer tick.Stop()
		for {
			s.pruneHistory()
			select {
			case <-tick.C:
			case <-s.shutdownCtx.Done():
				return
			}
		}
	}()
}

func decisionEvent(d tenants.Decision) (store.Event, bool) {
	kinds := map[tenants.Action]string{
		tenants.ActionRefuse:  store.EventRefused,
		tenants.ActionHold:    store.EventHeld,
		tenants.ActionDrain:   store.EventStopping,
		tenants.ActionStop:    store.EventStopping,
		tenants.ActionProblem: store.EventProblem,
	}
	kind, ok := kinds[d.Action]
	return store.Event{Time: d.Time, Kind: kind, Tenant: d.Tenant, Model: d.Model, Message: d.Reason}, ok
}

func stateEvent(e swaputil.ProcessStateChangeEvent) (store.Event, bool) {
	ev := store.Event{Model: e.ProcessName}
	ready := string(process.StateReady)
	switch {
	case e.NewState == ready:
		ev.Kind = store.EventLoaded
	// A stop or a shutdown that ends a start is not a failure.
	case e.OldState == string(process.StateStarting) && e.NewState == string(process.StateStopped) && !e.Aborted:
		ev.Kind = store.EventFailed
	case e.OldState == ready:
		ev.Kind = store.EventStopped
	default:
		return ev, false
	}
	return ev, true
}

func (s *Server) addEvent(e store.Event, fold time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	if err := s.store.Events().Add(ctx, e, fold); err != nil {
		s.logs.ProxyLogs.Warnf("failed to store event: %v", err)
	}
}

func (s *Server) pruneHistory() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	before := time.Now().AddDate(0, 0, -s.keepDays())
	if err := s.store.Activity().PruneBefore(ctx, before); err != nil {
		s.logs.ProxyLogs.Warnf("failed to prune history: %v", err)
	}
	if err := s.store.Events().PruneBefore(ctx, before); err != nil {
		s.logs.ProxyLogs.Warnf("failed to prune history: %v", err)
	}
}

// searchTerms is what to look for in activity rows: the typed text, and the
// address of every caller whose name contains it.
func (s *Server) searchTerms(typed string) (terms, addresses []string) {
	typed = strings.TrimSpace(typed)
	if typed == "" {
		return nil, nil
	}
	for ip, name := range s.cfg.UI.Callers {
		if strings.Contains(strings.ToLower(name), strings.ToLower(typed)) {
			addresses = append(addresses, ip)
		}
	}
	return []string{typed}, addresses
}

type eventHistory struct {
	Events   []store.Event     `json:"events"`
	Callers  map[string]string `json:"callers"`
	KeepDays int               `json:"keep_days"`
}

// eventSearch is what to look for in events: the typed text, the ID of every
// model whose name contains it, and the tenants shown under such a name.
func (s *Server) eventSearch(typed string) (terms, tenantNames []string) {
	typed = strings.TrimSpace(typed)
	if typed == "" {
		return nil, nil
	}
	named := func(id string) bool {
		name := s.cfg.Models[id].Name
		if id == config.ComfyUIModelID {
			name = "ComfyUI"
		}
		return strings.Contains(strings.ToLower(name), strings.ToLower(typed))
	}
	terms = []string{typed}
	for id := range s.cfg.Models {
		if named(id) {
			terms = append(terms, id)
		}
	}
	// The pages call a tenant by its only model, and ComfyUI's by "ComfyUI".
	for name, t := range s.cfg.Tenants {
		comfy := slices.Contains(t.Members, config.ComfyUIModelID) && named(config.ComfyUIModelID)
		if comfy || len(t.Members) == 1 && named(t.Members[0]) {
			tenantNames = append(tenantNames, name)
		}
	}
	return terms, tenantNames
}

// handleAPIEventHistory serves GPU events, newest first. ?days limits them to
// the last so many days, ?kind, which repeats, to some kinds, ?search to those
// mentioning a text, and ?limit sets how many.
func (s *Server) handleAPIEventHistory(w http.ResponseWriter, r *http.Request) {
	q := store.EventQuery{
		Kinds: r.URL.Query()["kind"],
		Limit: eventLimit,
	}
	q.Search, q.SearchTenants = s.eventSearch(r.URL.Query().Get("search"))
	if limit, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && limit > 0 {
		q.Limit = min(limit, maxEvents)
	}
	if days, err := strconv.Atoi(r.URL.Query().Get("days")); err == nil && days > 0 {
		q.Start = time.Now().AddDate(0, 0, -days)
	}
	events, err := s.store.Events().List(r.Context(), q)
	if err != nil {
		swaputil.SendResponse(w, r, http.StatusInternalServerError, "failed to get events")
		return
	}
	writeJSON(w, eventHistory{Events: events, Callers: s.cfg.UI.Callers, KeepDays: s.keepDays()})
}

type dayCount struct {
	Day     string `json:"day"` // 2006-01-02 in the asked time zone
	Served  int    `json:"served"`
	Errors  int    `json:"errors"`
	Refused int    `json:"refused"`
}

// handleAPIDailyHistory counts requests per day for the last ?days days,
// today included, in the ?tz time zone (an IANA name, UTC by default).
func (s *Server) handleAPIDailyHistory(w http.ResponseWriter, r *http.Request) {
	loc, err := time.LoadLocation(r.URL.Query().Get("tz"))
	if err != nil {
		swaputil.SendResponse(w, r, http.StatusBadRequest, "unknown time zone")
		return
	}
	days, err := strconv.Atoi(r.URL.Query().Get("days"))
	if err != nil || days < 1 || days > s.keepDays() {
		days = s.keepDays()
	}
	now := time.Now().In(loc)
	first := time.Date(now.Year(), now.Month(), now.Day()-days+1, 0, 0, 0, 0, loc)

	counts, err := s.store.Activity().Counts(r.Context(), first)
	if err != nil {
		swaputil.SendResponse(w, r, http.StatusInternalServerError, "failed to count requests")
		return
	}
	refused, err := s.store.Events().List(r.Context(), store.EventQuery{Start: first, Kinds: []string{store.EventRefused}})
	if err != nil {
		swaputil.SendResponse(w, r, http.StatusInternalServerError, "failed to count requests")
		return
	}

	out := make([]dayCount, days)
	for i := range out {
		out[i].Day = first.AddDate(0, 0, i).Format(time.DateOnly)
	}
	on := func(t time.Time) *dayCount {
		day := t.In(loc).Format(time.DateOnly)
		if i := slices.IndexFunc(out, func(d dayCount) bool { return d.Day == day }); i >= 0 {
			return &out[i]
		}
		return &dayCount{}
	}
	for _, c := range counts {
		d := on(c.Start)
		d.Served += c.Requests - c.Errors
		d.Errors += c.Errors
	}
	for _, e := range refused {
		on(e.Time).Refused += e.Count
	}
	writeJSON(w, out)
}
