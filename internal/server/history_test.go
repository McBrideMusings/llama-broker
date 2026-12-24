package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mostlygeek/llama-swap/internal/config"
	"github.com/mostlygeek/llama-swap/internal/process"
	"github.com/mostlygeek/llama-swap/internal/store"
	"github.com/mostlygeek/llama-swap/internal/store/sqlite"
	"github.com/mostlygeek/llama-swap/internal/swaputil"
)

func TestServer_StateEvent(t *testing.T) {
	for _, tc := range []struct {
		from, to process.ProcessState
		kind     string
	}{
		{process.StateStarting, process.StateReady, store.EventLoaded},
		{process.StateStarting, process.StateStopped, store.EventFailed},
		{process.StateReady, process.StateStopping, store.EventStopped},
		{process.StateStopping, process.StateStopped, ""},
		{process.StateStarting, process.StateShutdown, ""},
		{process.StateStopped, process.StateStarting, ""},
	} {
		ev, ok := stateEvent(swaputil.ProcessStateChangeEvent{ProcessName: "m", OldState: string(tc.from), NewState: string(tc.to)})
		assert.Equal(t, tc.kind != "", ok, "%s to %s", tc.from, tc.to)
		if ok {
			assert.Equal(t, tc.kind, ev.Kind, "%s to %s", tc.from, tc.to)
		}
	}
}

func TestServer_StoppedStartIsNotAFailure(t *testing.T) {
	_, ok := stateEvent(swaputil.ProcessStateChangeEvent{
		ProcessName: "m", OldState: string(process.StateStarting), NewState: string(process.StateStopped), Aborted: true,
	})
	assert.False(t, ok)
}

func TestServer_DailyHistory(t *testing.T) {
	st, err := sqlite.New("")
	require.NoError(t, err)
	defer st.Close()
	s := &Server{store: st, cfg: config.Config{UI: config.UIConfig{Callers: map[string]string{"10.0.0.1": "Agent box"}}}}
	now := time.Now()
	_, err = st.Activity().Insert(t.Context(), store.ActivityLogEntry{Model: "m", Timestamp: now, RespStatusCode: 200})
	require.NoError(t, err)
	for range 3 {
		require.NoError(t, st.Events().Add(t.Context(), store.Event{Time: now, Kind: store.EventRefused}, eventFold))
	}

	w := httptest.NewRecorder()
	s.handleAPIDailyHistory(w, httptest.NewRequest(http.MethodGet, "/api/history/daily?days=7&tz=America/New_York", nil))
	require.Equal(t, http.StatusOK, w.Code)
	var days []dayCount
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &days))
	require.Len(t, days, 7)
	assert.Equal(t, 1, days[6].Served)
	assert.Equal(t, 3, days[6].Refused)

}

func TestServer_HistorySearch(t *testing.T) {
	s := &Server{cfg: config.Config{
		UI:      config.UIConfig{Callers: map[string]string{"10.0.0.1": "Agent box"}},
		Models:  map[string]config.ModelConfig{"q": {Name: "Qwen"}},
		Tenants: map[string]config.TenantConfig{"chat": {Members: []string{"q"}}},
	}}

	terms, addresses := s.searchTerms(" agent ")
	assert.Equal(t, []string{"agent"}, terms)
	assert.Equal(t, []string{"10.0.0.1"}, addresses)

	terms, tenantNames := s.eventSearch("qwen")
	assert.Equal(t, []string{"qwen", "q"}, terms)
	assert.Equal(t, []string{"chat"}, tenantNames)
}
