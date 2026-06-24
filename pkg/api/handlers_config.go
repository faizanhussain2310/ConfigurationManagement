package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/faizanhussain/arbiter/pkg/engine"
	"github.com/go-chi/chi/v5"
)

// GetConfig handles GET /api/config/{key}. Returns the raw default value of a config
// rule WITHOUT evaluating any override tree.
func (h *Handler) GetConfig(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "key")
	rule, err := h.Store.GetRule(r.Context(), key)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "config key not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rule.Type != "config" {
		writeError(w, http.StatusNotFound, "key is not a config (type="+rule.Type+")")
		return
	}
	var value any
	if rule.DefaultValue != nil {
		_ = json.Unmarshal(rule.DefaultValue, &value)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"key":   key,
		"value": value,
	})
}

// EvaluateConfig handles GET/POST /api/config/{key}/evaluate. Evaluates the override
// tree against the provided context (JSON body for POST, none for GET) and returns the
// resolved value, falling back to the default.
func (h *Handler) EvaluateConfig(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "key")
	rule, err := h.Store.GetRule(r.Context(), key)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "config key not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rule.Type != "config" {
		writeError(w, http.StatusNotFound, "key is not a config")
		return
	}

	ctx := map[string]any{}
	if r.Body != nil && r.ContentLength != 0 {
		var body struct {
			Context map[string]any `json:"context"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err == nil && body.Context != nil {
			ctx = body.Context
		}
	}

	if !rule.IsScheduleActive() {
		var def any
		if rule.DefaultValue != nil {
			_ = json.Unmarshal(rule.DefaultValue, &def)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"key": key, "value": def, "default": true,
			"reason": engine.ReasonOutsideSchedule,
		})
		return
	}

	result := engine.Evaluate(rule.Tree, ctx, rule.ID, rule.DefaultValue)
	writeJSON(w, http.StatusOK, map[string]any{
		"key":     key,
		"value":   result.Value,
		"default": result.Default,
		"reason":  result.Reason,
	})
}
