package webhooks

import (
	"context"
	"log"
	"time"

	"github.com/faizanhussain/arbiter/pkg/store"
)

// backoffSchedule maps the attempt number (0-based, the attempt that just failed) to
// the delay before the next attempt. After the last entry the delivery is failed.
var backoffSchedule = []time.Duration{
	1 * time.Second,
	5 * time.Second,
	30 * time.Second,
	5 * time.Minute,
}

const maxAttempts = 5 // initial try + 4 retries

// StartWorker launches a background loop that drains due deliveries until ctx is done.
func (d *Dispatcher) StartWorker(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			d.drainOnce(ctx)
		}
	}
}

// drainOnce processes one batch of due deliveries.
func (d *Dispatcher) drainOnce(ctx context.Context) {
	due, err := d.Store.ClaimDueDeliveries(ctx, 50)
	if err != nil {
		log.Printf("webhook worker: claim failed: %v", err)
		return
	}
	for _, del := range due {
		d.process(ctx, del)
	}
}

func (d *Dispatcher) process(ctx context.Context, del store.Delivery) {
	// Look up the hook for URL + secret (decrypted by the store).
	hook, err := d.Store.GetWebhookByID(ctx, del.WebhookID)
	if err != nil {
		_ = d.Store.MarkFailed(ctx, del.ID, "webhook no longer exists")
		return
	}

	err = d.deliver(hook.URL, hook.Secret, []byte(del.Payload))
	if err == nil {
		_ = d.Store.MarkDelivered(ctx, del.ID)
		return
	}

	nextAttemptIdx := del.Attempts // 0 on first failure
	if nextAttemptIdx >= len(backoffSchedule) || del.Attempts+1 >= maxAttempts {
		_ = d.Store.MarkFailed(ctx, del.ID, err.Error())
		log.Printf("webhook: delivery %d to %s permanently failed: %v", del.ID, hook.URL, err)
		return
	}
	delay := backoffSchedule[nextAttemptIdx]
	_ = d.Store.RescheduleDelivery(ctx, del.ID, err.Error(), time.Now().Add(delay))
}
