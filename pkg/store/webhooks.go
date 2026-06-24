package store

import (
	"context"
	"database/sql"
	"log"
	"strings"
	"time"

	"github.com/faizanhussain/arbiter/pkg/crypto"
)

// Webhook represents a webhook subscription.
type Webhook struct {
	ID        int       `json:"id"`
	URL       string    `json:"url"`
	Events    string    `json:"events"` // comma-separated: "rule.created,rule.updated" or "*"
	Secret    string    `json:"secret,omitempty"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"created_at"`
}

// CreateWebhook inserts a new webhook subscription.
func (s *Store) CreateWebhook(ctx context.Context, url, events, secret string) (*Webhook, error) {
	now := time.Now().UTC()
	stored := s.encryptSecret(secret)
	result, err := s.writeDB.ExecContext(ctx,
		`INSERT INTO webhook_subscriptions (url, events, secret, active, created_at) VALUES (?, ?, ?, 1, ?)`,
		url, events, stored, now,
	)
	if err != nil {
		return nil, err
	}
	id, _ := result.LastInsertId()

	// Populate normalized events (skip "*", handled by wildcard column).
	if events != "*" {
		for _, ev := range strings.Split(events, ",") {
			ev = strings.TrimSpace(ev)
			if ev == "" {
				continue
			}
			_, _ = s.writeDB.ExecContext(ctx,
				`INSERT OR IGNORE INTO webhook_events (webhook_id, event) VALUES (?, ?)`,
				int(id), ev)
		}
	}

	return &Webhook{
		ID:        int(id),
		URL:       url,
		Events:    events,
		Secret:    secret, // return plaintext usable value
		Active:    true,
		CreatedAt: now,
	}, nil
}

// ListWebhooks returns all webhook subscriptions.
func (s *Store) ListWebhooks(ctx context.Context) ([]Webhook, error) {
	rows, err := s.readDB.QueryContext(ctx,
		`SELECT id, url, events, secret, active, created_at FROM webhook_subscriptions ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var hooks []Webhook
	for rows.Next() {
		var h Webhook
		var active int
		if err := rows.Scan(&h.ID, &h.URL, &h.Events, &h.Secret, &active, &h.CreatedAt); err != nil {
			return nil, err
		}
		h.Active = active == 1
		if h.Secret != "" {
			h.Secret = "********" // never expose secrets in the list view
		}
		hooks = append(hooks, h)
	}
	if hooks == nil {
		hooks = []Webhook{}
	}
	return hooks, rows.Err()
}

// GetActiveWebhooks returns active webhooks subscribed to the given event, matching
// either the wildcard (events='*') or an exact row in webhook_events (GAP-012).
func (s *Store) GetActiveWebhooks(ctx context.Context, event string) ([]Webhook, error) {
	rows, err := s.readDB.QueryContext(ctx,
		`SELECT DISTINCT w.id, w.url, w.events, w.secret, w.active, w.created_at
		 FROM webhook_subscriptions w
		 LEFT JOIN webhook_events e ON e.webhook_id = w.id
		 WHERE w.active = 1 AND (w.events = '*' OR e.event = ?)`, event)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var hooks []Webhook
	for rows.Next() {
		var h Webhook
		var active int
		if err := rows.Scan(&h.ID, &h.URL, &h.Events, &h.Secret, &active, &h.CreatedAt); err != nil {
			return nil, err
		}
		h.Active = active == 1
		h.Secret = s.decryptSecret(h.Secret) // decrypt for HMAC signing
		hooks = append(hooks, h)
	}
	return hooks, rows.Err()
}

// GetWebhookByID returns a single webhook with its decrypted secret (for delivery).
func (s *Store) GetWebhookByID(ctx context.Context, id int) (*Webhook, error) {
	var h Webhook
	var active int
	err := s.readDB.QueryRowContext(ctx,
		`SELECT id, url, events, secret, active, created_at FROM webhook_subscriptions WHERE id = ?`, id).
		Scan(&h.ID, &h.URL, &h.Events, &h.Secret, &active, &h.CreatedAt)
	if err != nil {
		return nil, err
	}
	h.Active = active == 1
	h.Secret = s.decryptSecret(h.Secret)
	return &h, nil
}

// DeleteWebhook removes a webhook subscription.
func (s *Store) DeleteWebhook(ctx context.Context, id int) error {
	result, err := s.writeDB.ExecContext(ctx,
		`DELETE FROM webhook_subscriptions WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// encryptSecret encrypts a webhook secret if a master key is configured.
// Falls back to plaintext (with a WARN) when no key is set.
func (s *Store) encryptSecret(plaintext string) string {
	if plaintext == "" {
		return ""
	}
	if s.masterKey == nil {
		log.Println("WARN: ARBITER_MASTER_KEY not set — webhook secret stored in PLAINTEXT (GAP-002)")
		return plaintext
	}
	ct, err := crypto.Encrypt(s.masterKey, plaintext)
	if err != nil {
		log.Printf("WARN: webhook secret encryption failed, storing plaintext: %v", err)
		return plaintext
	}
	// Prefix marks a value as ciphertext so decryptSecret knows to decrypt.
	return "enc:" + ct
}

// decryptSecret reverses encryptSecret. Values without the "enc:" prefix are
// returned as-is (legacy plaintext rows).
func (s *Store) decryptSecret(stored string) string {
	const prefix = "enc:"
	if len(stored) < len(prefix) || stored[:len(prefix)] != prefix {
		return stored // legacy plaintext
	}
	if s.masterKey == nil {
		log.Println("WARN: encrypted webhook secret found but ARBITER_MASTER_KEY not set")
		return ""
	}
	pt, err := crypto.Decrypt(s.masterKey, stored[len(prefix):])
	if err != nil {
		log.Printf("WARN: webhook secret decryption failed: %v", err)
		return ""
	}
	return pt
}

// RawWebhookSecretForTest reads the raw secret column (test/diagnostic use only).
func (s *Store) RawWebhookSecretForTest(ctx context.Context, id int) string {
	var raw string
	_ = s.readDB.QueryRowContext(ctx, `SELECT secret FROM webhook_subscriptions WHERE id = ?`, id).Scan(&raw)
	return raw
}
