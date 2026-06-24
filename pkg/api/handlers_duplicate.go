package api

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"

	"github.com/go-chi/chi/v5"
)

// DuplicateRule handles POST /api/rules/:id/duplicate. Generates a collision-resistant
// copy ID in O(1) with no probing loop (GAP-027).
func (h *Handler) DuplicateRule(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate copy id")
		return
	}
	newID := id + "-copy-" + hex.EncodeToString(b) // e.g. pricing_tier-copy-a3f9b2c1

	rule, err := h.Store.DuplicateRule(r.Context(), id, newID, getUsername(r))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, rule)
}
