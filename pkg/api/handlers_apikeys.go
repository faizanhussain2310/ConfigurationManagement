package api

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/faizanhussain/arbiter/pkg/auth"
	"github.com/faizanhussain/arbiter/pkg/store"
	"github.com/go-chi/chi/v5"
)

// generateRawKey returns a random "arb_<32 hex>" API key.
func generateRawKey() string {
	b := make([]byte, 16)
	rand.Read(b)
	return "arb_" + hex.EncodeToString(b)
}

// CreateAPIKey handles POST /api/admin/api-keys (admin only).
// The raw key is returned EXACTLY ONCE in this response and never stored.
func (h *Handler) CreateAPIKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	rawKey := generateRawKey()
	rec, err := h.Store.CreateAPIKey(r.Context(), body.Name, rawKey)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":         rec.ID,
		"name":       rec.Name,
		"created_at": rec.CreatedAt,
		"key":        rawKey, // shown once; store it now
		"warning":    "This key will not be shown again. Store it securely.",
	})
}

// ListAPIKeys handles GET /api/admin/api-keys (admin only).
func (h *Handler) ListAPIKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := h.Store.ListAPIKeys(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"api_keys": keys})
}

// DeleteAPIKey handles DELETE /api/admin/api-keys/{id} (admin only).
func (h *Handler) DeleteAPIKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	if err := h.Store.DeleteAPIKey(r.Context(), id); err != nil {
		writeError(w, http.StatusNotFound, "key not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// APIKeyOrPublic enforces read API-key auth on the wrapped handler ONLY when at
// least one API key exists (opt-in). With zero keys the endpoint stays public,
// preserving backward compatibility. A JWT-authenticated dashboard user (any role)
// also passes, so the dashboard's Test panel keeps working.
func APIKeyOrPublic(s *store.Store, authCfg *auth.Config) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			count, err := s.CountAPIKeys(r.Context())
			if err != nil {
				writeError(w, http.StatusInternalServerError, "auth check failed")
				return
			}
			if count == 0 {
				next.ServeHTTP(w, r) // gate off: public
				return
			}
			// Gate on. Accept either a valid JWT (logged-in dashboard user) ...
			if token := extractToken(r); token != "" {
				if _, err := authCfg.ValidateToken(token); err == nil {
					next.ServeHTTP(w, r)
					return
				}
			}
			// ... or a valid X-API-Key header.
			apiKey := r.Header.Get("X-API-Key")
			ok, err := s.ValidateAPIKey(r.Context(), apiKey)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "auth check failed")
				return
			}
			if !ok {
				writeError(w, http.StatusUnauthorized, "valid API key required (send X-API-Key header)")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
