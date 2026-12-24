package sqlite

import (
	"context"
	"fmt"
	"time"

	"github.com/mostlygeek/llama-swap/internal/store"
)

func (r *activityRepository) PruneBefore(ctx context.Context, t time.Time) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM activity WHERE ts_created < ?`, t.Unix()); err != nil {
		return fmt.Errorf("prune old activity: %w", err)
	}
	return nil
}

func (r *activityRepository) Counts(ctx context.Context, start time.Time) ([]store.ActivityCount, error) {
	width := int64(store.CountBucket / time.Second)
	rows, err := r.db.QueryContext(ctx, `
		SELECT ts_created / ?, COUNT(*), SUM(resp_status_code >= 400)
		FROM activity WHERE ts_created >= ? AND `+refusedRow+` = 0
		GROUP BY 1 ORDER BY 1`, width, start.Unix())
	if err != nil {
		return nil, fmt.Errorf("count activity by time: %w", err)
	}
	defer rows.Close()

	counts := []store.ActivityCount{}
	for rows.Next() {
		var bucket int64
		var c store.ActivityCount
		if err := rows.Scan(&bucket, &c.Requests, &c.Errors); err != nil {
			return nil, fmt.Errorf("scan activity count: %w", err)
		}
		c.Start = time.Unix(bucket*width, 0)
		counts = append(counts, c)
	}
	return counts, rows.Err()
}
