package a2ui

import (
	"encoding/json"
	"net/http"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group name in server-go's router.
const Group = "a2ui"

// ActionDispatchFunc is an optional hook allowing POST /api/a2ui/action to forward
// a formatted userAction directly into a thread.
type ActionDispatchFunc func(threadID, prompt string) error

// Register mounts A2UI validation, rendering, and action endpoints on r.
func Register(r *router.Registry, dispatch ActionDispatchFunc) {
	r.Handle(http.MethodPost, "/api/a2ui/validate", Group, true, func(w http.ResponseWriter, req *http.Request, body []byte, _ bool) error {
		st, err := ParseAndApply(body)
		if err != nil {
			httpx.Error(w, req, http.StatusBadRequest, err.Error())
			return nil
		}
		httpx.JSON(w, req, http.StatusOK, st)
		return nil
	})

	r.Handle(http.MethodPost, "/api/a2ui/render", Group, true, func(w http.ResponseWriter, req *http.Request, body []byte, _ bool) error {
		var env struct {
			IsDark  bool            `json:"isDark"`
			Payload json.RawMessage `json:"payload"`
		}
		raw := body
		isDark := false
		if json.Unmarshal(body, &env) == nil && len(env.Payload) > 0 {
			raw = env.Payload
			isDark = env.IsDark
		}
		st, doc, err := BuildDocument(raw, isDark)
		if err != nil {
			httpx.Error(w, req, http.StatusBadRequest, err.Error())
			return nil
		}
		httpx.JSON(w, req, http.StatusOK, map[string]any{
			"surface":  st,
			"document": doc,
		})
		return nil
	})

	r.Handle(http.MethodPost, "/api/a2ui/action", Group, true, func(w http.ResponseWriter, req *http.Request, body []byte, _ bool) error {
		var in struct {
			ThreadID   string     `json:"threadId"`
			UserAction UserAction `json:"userAction"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			httpx.Error(w, req, http.StatusBadRequest, "invalid json")
			return nil
		}
		if in.UserAction.Name == "" {
			httpx.Error(w, req, http.StatusBadRequest, "userAction.name is required")
			return nil
		}
		prompt := FormatActionPrompt(in.UserAction)
		dispatched := false
		if dispatch != nil && in.ThreadID != "" {
			if err := dispatch(in.ThreadID, prompt); err != nil {
				httpx.Error(w, req, http.StatusInternalServerError, err.Error())
				return nil
			}
			dispatched = true
		}
		httpx.JSON(w, req, http.StatusOK, map[string]any{
			"ok":         true,
			"dispatched": dispatched,
			"prompt":     prompt,
		})
		return nil
	})
}
