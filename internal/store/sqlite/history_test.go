package sqlite

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mostlygeek/llama-swap/internal/store"
)

func TestHistory_EventsFoldAndPrune(t *testing.T) {
	st, err := New("")
	require.NoError(t, err)
	defer st.Close()
	ctx := context.Background()
	now := time.Now()

	for _, at := range []time.Time{now.Add(-time.Hour), now.Add(-time.Minute), now} {
		e := store.Event{Time: at, Kind: store.EventRefused, Tenant: "bg", Model: "m"}
		require.NoError(t, st.Events().Add(ctx, e, 5*time.Minute))
	}
	events, err := st.Events().List(ctx, store.EventQuery{})
	require.NoError(t, err)
	require.Len(t, events, 2)
	assert.Equal(t, 2, events[0].Count)
	assert.Equal(t, 1, events[1].Count)

	found, err := st.Events().List(ctx, store.EventQuery{Search: []string{"BG"}, Limit: 1})
	require.NoError(t, err)
	assert.Len(t, found, 1)
	found, err = st.Events().List(ctx, store.EventQuery{Search: []string{"Turned away"}})
	require.NoError(t, err)
	assert.Len(t, found, 2)
	found, err = st.Events().List(ctx, store.EventQuery{Search: []string{"nothing"}})
	require.NoError(t, err)
	assert.Empty(t, found)

	require.NoError(t, st.Events().PruneBefore(ctx, now.Add(-30*time.Minute)))
	events, err = st.Events().List(ctx, store.EventQuery{})
	require.NoError(t, err)
	assert.Len(t, events, 1)
}

func TestHistory_ActivityCountsSearchAndPrune(t *testing.T) {
	st, err := New("")
	require.NoError(t, err)
	defer st.Close()
	ctx := context.Background()
	now := time.Now()
	for _, e := range []store.ActivityLogEntry{
		{Model: "old", Timestamp: now.AddDate(0, 0, -40), RespStatusCode: 200},
		{Model: "gpt", Src: "ip:10.0.0.1", Timestamp: now, RespStatusCode: 200},
		{Model: "clip", Src: "ip:10.0.0.2", Timestamp: now, RespStatusCode: 502},
		{Model: "gpt", Timestamp: now, RespStatusCode: 429, Metadata: map[string]string{"refused": "1"}},
	} {
		_, err := st.Activity().Insert(ctx, e)
		require.NoError(t, err)
	}

	counts, err := st.Activity().Counts(ctx, now.Add(-time.Hour))
	require.NoError(t, err)
	require.Len(t, counts, 1)
	assert.Equal(t, 2, counts[0].Requests)
	assert.Equal(t, 1, counts[0].Errors)

	page, err := st.Activity().List(ctx, store.ActivityQuery{ActivityFilter: store.ActivityFilter{
		ErrorsOnly: true, Search: []string{"CLIP", "nothing"},
	}})
	require.NoError(t, err)
	require.Len(t, page.Data, 1)
	assert.Equal(t, "clip", page.Data[0].Model)

	require.NoError(t, st.Activity().PruneBefore(ctx, now.AddDate(0, 0, -30)))
	page, err = st.Activity().List(ctx, store.ActivityQuery{})
	require.NoError(t, err)
	assert.Equal(t, 3, page.Total)
}
