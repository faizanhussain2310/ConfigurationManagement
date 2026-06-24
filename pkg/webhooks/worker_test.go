package webhooks

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/faizanhussain/arbiter/pkg/store"
)

func newStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.New(t.TempDir() + "/wh.db")
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestWorkerDeliversSuccessfully(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.WriteHeader(200)
	}))
	defer srv.Close()

	s := newStore(t)
	ctx := context.Background()
	hook, _ := s.CreateWebhook(ctx, srv.URL, "*", "")
	_, _ = s.EnqueueDelivery(ctx, hook.ID, "rule.created", []byte(`{}`))

	d := NewDispatcher(s)
	d.drainOnce(ctx)

	if atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("expected 1 delivery hit, got %d", hits)
	}
	list, _ := s.ListDeliveries(ctx, hook.ID, 10, 0)
	if len(list) != 1 || list[0].Status != "delivered" {
		t.Fatalf("expected delivered status, got %+v", list)
	}
}

func TestWorkerReschedulesOnFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
	}))
	defer srv.Close()

	s := newStore(t)
	ctx := context.Background()
	hook, _ := s.CreateWebhook(ctx, srv.URL, "*", "")
	_, _ = s.EnqueueDelivery(ctx, hook.ID, "rule.created", []byte(`{}`))

	d := NewDispatcher(s)
	d.drainOnce(ctx)

	list, _ := s.ListDeliveries(ctx, hook.ID, 10, 0)
	if len(list) != 1 || list[0].Status != "pending" || list[0].Attempts != 1 {
		t.Fatalf("expected pending w/ 1 attempt after failure, got %+v", list)
	}
}
