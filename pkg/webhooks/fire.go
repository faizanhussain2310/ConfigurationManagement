package webhooks

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/faizanhussain/arbiter/pkg/store"
)

// Event types for webhook notifications.
const (
	EventRuleCreated  = "rule.created"
	EventRuleUpdated  = "rule.updated"
	EventRuleDeleted  = "rule.deleted"
	EventRuleRollback = "rule.rollback"
)

// Payload is the JSON body sent to webhook endpoints.
type Payload struct {
	Event     string `json:"event"`
	RuleID    string `json:"rule_id"`
	Timestamp string `json:"timestamp"`
	Data      any    `json:"data,omitempty"`
}

// Dispatcher fires webhooks asynchronously.
type Dispatcher struct {
	Store  *store.Store
	Client *http.Client
}

// NewDispatcher creates a webhook dispatcher.
func NewDispatcher(s *store.Store) *Dispatcher {
	return &Dispatcher{
		Store: s,
		Client: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

// Fire sends a webhook event to all matching subscribers asynchronously.
func (d *Dispatcher) Fire(event, ruleID string, data any) {
	go d.fireAsync(event, ruleID, data)
}

func (d *Dispatcher) fireAsync(event, ruleID string, data any) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	hooks, err := d.Store.GetActiveWebhooks(ctx, event)
	if err != nil {
		log.Printf("webhook: failed to get subscribers: %v", err)
		return
	}
	if len(hooks) == 0 {
		return
	}

	payload := Payload{
		Event:     event,
		RuleID:    ruleID,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Data:      data,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		log.Printf("webhook: failed to marshal payload: %v", err)
		return
	}

	for _, hook := range hooks {
		if _, err := d.Store.EnqueueDelivery(ctx, hook.ID, event, body); err != nil {
			log.Printf("webhook: enqueue failed for hook %d: %v", hook.ID, err)
		}
	}
}

// deliver performs a single signed POST and returns an error on failure (used by the
// retry worker).
func (d *Dispatcher) deliver(url, secret string, body []byte) error {
	req, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Arbiter-Webhook/1.0")
	if secret != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		req.Header.Set("X-Arbiter-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	resp, err := d.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("endpoint returned %d", resp.StatusCode)
	}
	return nil
}
