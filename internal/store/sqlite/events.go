package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/mostlygeek/llama-swap/internal/store"
)

// eventWords is what the pages write for each kind, so a search finds it.
const eventWords = `CASE kind
	WHEN 'refused' THEN 'turned away'
	WHEN 'held' THEN 'held in the queue'
	WHEN 'problem' THEN 'problem: the check failed'
	WHEN 'failed' THEN 'problem: failed to load'
	ELSE '' END`

type eventRepository struct {
	db *sql.DB
}

var _ store.EventRepository = (*eventRepository)(nil)

func (r *eventRepository) Add(ctx context.Context, e store.Event, fold time.Duration) error {
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	if fold > 0 {
		res, err := r.db.ExecContext(ctx, `
			UPDATE events SET count = count + 1, ts_last = ?, message = ?
			WHERE id = (
				SELECT id FROM events
				WHERE kind = ? AND tenant = ? AND model_id = ? AND ts_first > ?
				ORDER BY ts_first DESC, id DESC LIMIT 1
			)`,
			e.Time.Unix(), e.Message, e.Kind, e.Tenant, e.Model, e.Time.Add(-fold).Unix())
		if err != nil {
			return fmt.Errorf("fold event: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil || n > 0 {
			return err
		}
	}
	if _, err := r.db.ExecContext(ctx, `
		INSERT INTO events (ts_first, ts_last, kind, tenant, model_id, message)
		VALUES (?, ?, ?, ?, ?, ?)`,
		e.Time.Unix(), e.Time.Unix(), e.Kind, e.Tenant, e.Model, e.Message); err != nil {
		return fmt.Errorf("insert event: %w", err)
	}
	return nil
}

func (r *eventRepository) List(ctx context.Context, q store.EventQuery) ([]store.Event, error) {
	query := `SELECT id, ts_first, ts_last, kind, tenant, model_id, message, count FROM events WHERE ts_first >= ?`
	start := int64(0)
	if !q.Start.IsZero() {
		start = q.Start.Unix()
	}
	args := []any{start}
	if len(q.Kinds) > 0 {
		query += ` AND kind IN (` + strings.TrimSuffix(strings.Repeat("?, ", len(q.Kinds)), ", ") + `)`
		for _, kind := range q.Kinds {
			args = append(args, kind)
		}
	}
	if len(q.Search) > 0 {
		var terms []string
		for _, term := range q.Search {
			terms = append(terms, `instr(lower(kind || ' ' || tenant || ' ' || model_id || ' ' || message || ' ' || `+eventWords+`), lower(?)) > 0`)
			args = append(args, term)
		}
		for _, tenant := range q.SearchTenants {
			terms = append(terms, `(model_id = '' AND tenant = ?)`)
			args = append(args, tenant)
		}
		query += ` AND (` + strings.Join(terms, " OR ") + `)`
	}
	query += ` ORDER BY ts_first DESC, id DESC`
	if q.Limit > 0 {
		query += ` LIMIT ?`
		args = append(args, q.Limit)
	}
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}
	defer rows.Close()

	events := []store.Event{}
	for rows.Next() {
		var e store.Event
		var first, last int64
		if err := rows.Scan(&e.ID, &first, &last, &e.Kind, &e.Tenant, &e.Model, &e.Message, &e.Count); err != nil {
			return nil, fmt.Errorf("scan event: %w", err)
		}
		e.Time, e.LastTime = time.Unix(first, 0), time.Unix(last, 0)
		events = append(events, e)
	}
	return events, rows.Err()
}

func (r *eventRepository) PruneBefore(ctx context.Context, t time.Time) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM events WHERE ts_last < ?`, t.Unix()); err != nil {
		return fmt.Errorf("prune events: %w", err)
	}
	return nil
}
