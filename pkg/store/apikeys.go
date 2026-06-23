package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"time"
)

// APIKey is the public (safe) representation of an API key. It never contains the
// hash or the raw key.
type APIKey struct {
	ID         int        `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// hashKey returns the hex SHA-256 of a raw key. SHA-256 (not bcrypt) is correct
// here because keys are high-entropy random tokens; we only need verify-by-equality.
func hashKey(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// CreateAPIKey stores SHA-256(raw) under a human-readable name.
func (s *Store) CreateAPIKey(ctx context.Context, name, rawKey string) (*APIKey, error) {
	now := time.Now().UTC()
	res, err := s.writeDB.ExecContext(ctx,
		`INSERT INTO api_keys (name, key_hash, created_at) VALUES (?, ?, ?)`,
		name, hashKey(rawKey), now,
	)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &APIKey{ID: int(id), Name: name, CreatedAt: now}, nil
}

// ValidateAPIKey returns true if the raw key matches a stored hash. On match it
// updates last_used_at (best-effort).
func (s *Store) ValidateAPIKey(ctx context.Context, rawKey string) (bool, error) {
	if rawKey == "" {
		return false, nil
	}
	var id int
	err := s.readDB.QueryRowContext(ctx,
		`SELECT id FROM api_keys WHERE key_hash = ?`, hashKey(rawKey)).Scan(&id)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// best-effort last_used update; ignore error
	_, _ = s.writeDB.ExecContext(ctx,
		`UPDATE api_keys SET last_used_at = ? WHERE id = ?`, time.Now().UTC(), id)
	return true, nil
}

// CountAPIKeys returns the number of keys. Zero means the evaluate auth gate is OFF.
func (s *Store) CountAPIKeys(ctx context.Context) (int, error) {
	var n int
	err := s.readDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM api_keys`).Scan(&n)
	return n, err
}

// ListAPIKeys returns safe metadata (no hashes).
func (s *Store) ListAPIKeys(ctx context.Context) ([]APIKey, error) {
	rows, err := s.readDB.QueryContext(ctx,
		`SELECT id, name, created_at, last_used_at FROM api_keys ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var keys []APIKey
	for rows.Next() {
		var k APIKey
		var lastUsed sql.NullTime
		if err := rows.Scan(&k.ID, &k.Name, &k.CreatedAt, &lastUsed); err != nil {
			return nil, err
		}
		if lastUsed.Valid {
			k.LastUsedAt = &lastUsed.Time
		}
		keys = append(keys, k)
	}
	if keys == nil {
		keys = []APIKey{}
	}
	return keys, rows.Err()
}

// DeleteAPIKey removes a key by id.
func (s *Store) DeleteAPIKey(ctx context.Context, id int) error {
	res, err := s.writeDB.ExecContext(ctx, `DELETE FROM api_keys WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}
