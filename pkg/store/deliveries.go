package store

import (
	"context"
	"time"
)

// Delivery is a queued/attempted webhook delivery.
type Delivery struct {
	ID        int       `json:"id"`
	WebhookID int       `json:"webhook_id"`
	Event     string    `json:"event"`
	Payload   string    `json:"payload"`
	Status    string    `json:"status"`
	Attempts  int       `json:"attempts"`
	LastError string    `json:"last_error,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// EnqueueDelivery inserts a pending delivery due immediately.
func (s *Store) EnqueueDelivery(ctx context.Context, webhookID int, event string, payload []byte) (int, error) {
	now := time.Now().UTC()
	var id int64
	err := withWriteRetry(func() error {
		res, e := s.writeDB.ExecContext(ctx,
			`INSERT INTO webhook_deliveries (webhook_id, event, payload, status, attempts, next_attempt_at, created_at, updated_at)
			 VALUES (?, ?, ?, 'pending', 0, ?, ?, ?)`,
			webhookID, event, string(payload), now, now, now)
		if e != nil {
			return e
		}
		id, e = res.LastInsertId()
		return e
	})
	return int(id), err
}

// ClaimDueDeliveries returns up to `limit` pending deliveries whose next_attempt_at
// has passed, ordered oldest first.
func (s *Store) ClaimDueDeliveries(ctx context.Context, limit int) ([]Delivery, error) {
	rows, err := s.readDB.QueryContext(ctx,
		`SELECT id, webhook_id, event, payload, status, attempts, last_error, created_at, updated_at
		 FROM webhook_deliveries
		 WHERE status = 'pending' AND next_attempt_at <= ?
		 ORDER BY next_attempt_at ASC LIMIT ?`,
		time.Now().UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Delivery
	for rows.Next() {
		var d Delivery
		if err := rows.Scan(&d.ID, &d.WebhookID, &d.Event, &d.Payload, &d.Status,
			&d.Attempts, &d.LastError, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// MarkDelivered flags a delivery as successfully delivered.
func (s *Store) MarkDelivered(ctx context.Context, id int) error {
	return withWriteRetry(func() error {
		_, e := s.writeDB.ExecContext(ctx,
			`UPDATE webhook_deliveries SET status='delivered', attempts=attempts+1, updated_at=? WHERE id=?`,
			time.Now().UTC(), id)
		return e
	})
}

// RescheduleDelivery bumps attempt count, records the error, and sets the next try.
func (s *Store) RescheduleDelivery(ctx context.Context, id int, errMsg string, nextAttempt time.Time) error {
	return withWriteRetry(func() error {
		_, e := s.writeDB.ExecContext(ctx,
			`UPDATE webhook_deliveries SET attempts=attempts+1, last_error=?, next_attempt_at=?, updated_at=? WHERE id=?`,
			errMsg, nextAttempt.UTC(), time.Now().UTC(), id)
		return e
	})
}

// MarkFailed flags a delivery as permanently failed.
func (s *Store) MarkFailed(ctx context.Context, id int, errMsg string) error {
	return withWriteRetry(func() error {
		_, e := s.writeDB.ExecContext(ctx,
			`UPDATE webhook_deliveries SET status='failed', attempts=attempts+1, last_error=?, updated_at=? WHERE id=?`,
			errMsg, time.Now().UTC(), id)
		return e
	})
}

// ListDeliveries returns recent deliveries for a webhook (newest first).
func (s *Store) ListDeliveries(ctx context.Context, webhookID, limit, offset int) ([]Delivery, error) {
	rows, err := s.readDB.QueryContext(ctx,
		`SELECT id, webhook_id, event, payload, status, attempts, last_error, created_at, updated_at
		 FROM webhook_deliveries WHERE webhook_id = ?
		 ORDER BY created_at DESC LIMIT ? OFFSET ?`,
		webhookID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Delivery
	for rows.Next() {
		var d Delivery
		if err := rows.Scan(&d.ID, &d.WebhookID, &d.Event, &d.Payload, &d.Status,
			&d.Attempts, &d.LastError, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	if out == nil {
		out = []Delivery{}
	}
	return out, rows.Err()
}
