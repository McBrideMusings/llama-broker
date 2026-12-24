package store

import (
	"context"
	"time"
)

// Event kinds: what happened to a tenant or a model.
const (
	EventRefused  = "refused"  // requests turned away
	EventHeld     = "held"     // requests held in the queue
	EventStopping = "stopping" // a tenant's models are being stopped
	EventProblem  = "problem"  // a tenant's condition probe started failing
	EventLoaded   = "loaded"   // a model became ready
	EventStopped  = "stopped"  // a ready model stopped
	EventFailed   = "failed"   // a model stopped before it was ready
)

// Event is one line of the GPU history. Count repeats of the same kind for the
// same tenant and model are folded into one, spanning Time to LastTime.
type Event struct {
	ID       int       `json:"id"`
	Time     time.Time `json:"time"`
	LastTime time.Time `json:"last_time"`
	Kind     string    `json:"kind"`
	Tenant   string    `json:"tenant,omitempty"`
	Model    string    `json:"model,omitempty"`
	Message  string    `json:"message,omitempty"`
	Count    int       `json:"count"`
}

// EventQuery selects events, newest first. Zero fields do not filter.
type EventQuery struct {
	Start time.Time
	Kinds []string
	// Search keeps events whose kind, tenant, model, message or words for the
	// kind contain any of the terms, ignoring case; empty matches every event.
	Search []string
	// SearchTenants widens Search to these tenants' events that name no model.
	SearchTenants []string
	Limit         int // 0 returns every match
}

// EventRepository persists GPU events.
type EventRepository interface {
	// Add stores e. With a fold above zero, an event of the same kind, tenant
	// and model that began less than fold ago is counted up instead, and takes
	// e's message.
	Add(ctx context.Context, e Event, fold time.Duration) error

	// List returns the events matching q.
	List(ctx context.Context, q EventQuery) ([]Event, error)

	// PruneBefore deletes events that last happened before t.
	PruneBefore(ctx context.Context, t time.Time) error
}

// CountBucket is the span ActivityCount groups by. A quarter hour lines up
// with every time zone's midnight.
const CountBucket = 15 * time.Minute

// ActivityCount is the requests served in one CountBucket starting at Start.
type ActivityCount struct {
	Start    time.Time
	Requests int
	Errors   int
}
