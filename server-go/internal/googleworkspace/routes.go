package googleworkspace

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group name in the server-go router.
const Group = "google-workspace"

// Register mounts all Google Workspace OAuth and API proxy routes on r.
func Register(r *router.Registry, svc *Service) {
	if svc == nil {
		return
	}

	writeErr := func(w http.ResponseWriter, req *http.Request, err error) error {
		var ae *APIError
		if errors.As(err, &ae) {
			httpx.Error(w, req, ae.Status, ae.Body)
			return nil
		}
		httpx.Error(w, req, http.StatusBadRequest, err.Error())
		return nil
	}

	withService := func(serviceID string, h router.Handler) router.Handler {
		return func(w http.ResponseWriter, req *http.Request, body []byte, isJSON bool) error {
			if err := svc.RequireService(serviceID); err != nil {
				return writeErr(w, req, err)
			}
			return h(w, req, body, isJSON)
		}
	}

	// ── OAuth & Configuration ────────────────────────────────────────────
	r.Handle(http.MethodGet, "/api/google-workspace/status", Group, false, func(w http.ResponseWriter, req *http.Request, _ []byte, _ bool) error {
		httpx.JSON(w, req, http.StatusOK, svc.Status())
		return nil
	})

	r.Handle(http.MethodPost, "/api/google-workspace/config", Group, true, func(w http.ResponseWriter, req *http.Request, body []byte, _ bool) error {
		var in Config
		if err := json.Unmarshal(body, &in); err != nil {
			httpx.Error(w, req, http.StatusBadRequest, "invalid json")
			return nil
		}
		st, err := svc.SaveConfig(in)
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, st)
		return nil
	})

	r.Handle(http.MethodPost, "/api/google-workspace/services", Group, true, func(w http.ResponseWriter, req *http.Request, body []byte, _ bool) error {
		var in struct {
			Services []string `json:"services"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			httpx.Error(w, req, http.StatusBadRequest, "invalid json")
			return nil
		}
		st, err := svc.SaveServices(in.Services)
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, st)
		return nil
	})

	r.Handle(http.MethodPost, "/api/google-workspace/mode", Group, true, func(w http.ResponseWriter, req *http.Request, body []byte, _ bool) error {
		var in struct {
			AuthMode        string `json:"authMode"`
			BrowserSignedIn *bool  `json:"browserSignedIn"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			httpx.Error(w, req, http.StatusBadRequest, "invalid json")
			return nil
		}
		st, err := svc.SaveAuthMode(in.AuthMode, in.BrowserSignedIn)
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, st)
		return nil
	})

	r.Handle(http.MethodPost, "/api/google-workspace/import-json", Group, true, func(w http.ResponseWriter, req *http.Request, body []byte, _ bool) error {
		var in struct {
			RawJSON     string   `json:"rawJson"`
			RedirectURI string   `json:"redirectUri"`
			Services    []string `json:"services"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			httpx.Error(w, req, http.StatusBadRequest, "invalid json")
			return nil
		}
		st, err := svc.ImportClientSecretJSON(in.RawJSON, in.RedirectURI, in.Services)
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, st)
		return nil
	})

	r.Handle(http.MethodPost, "/api/google-workspace/auth/start", Group, true, func(w http.ResponseWriter, req *http.Request, body []byte, _ bool) error {
		var in struct {
			RedirectURI string   `json:"redirectUri"`
			Services    []string `json:"services"`
		}
		_ = json.Unmarshal(body, &in)
		res, err := svc.StartAuthWithServices(in.RedirectURI, in.Services)
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, res)
		return nil
	})

	// OAuth2 browser redirect callback (works on Desktop localhost and remote HTTPS VPS).
	r.Handle(http.MethodGet, "/api/google-workspace/auth/callback", Group, false, func(w http.ResponseWriter, req *http.Request, _ []byte, _ bool) error {
		q := req.URL.Query()
		if errParam := strings.TrimSpace(q.Get("error")); errParam != "" {
			msg := errParam
			if d := strings.TrimSpace(q.Get("error_description")); d != "" {
				msg += ": " + d
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprintf(w, "<!doctype html><html><body style='font-family:system-ui;padding:32px'><h2>Google Authorization Failed</h2><p>%s</p></body></html>", html.EscapeString(msg))
			return nil
		}
		st, err := svc.ExchangeCode(req.Context(), q.Get("code"), q.Get("state"), "")
		if err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprintf(w, "<!doctype html><html><body style='font-family:system-ui;padding:32px'><h2>Google Authorization Failed</h2><p>%s</p></body></html>", html.EscapeString(err.Error()))
			return nil
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		fmt.Fprintf(w, "<!doctype html><html><body style='font-family:system-ui;padding:32px'><h2>Personal Google Account Connected</h2><p>Signed in as <strong>%s</strong>. You may close this tab and return to Alma.</p></body></html>", html.EscapeString(st.Email))
		return nil
	})

	// Headless manual exchange: accepts either a raw authorization code or full callback URL.
	r.Handle(http.MethodPost, "/api/google-workspace/auth/exchange", Group, true, func(w http.ResponseWriter, req *http.Request, body []byte, _ bool) error {
		var in struct {
			Code        string `json:"code"`
			State       string `json:"state"`
			RedirectURI string `json:"redirectUri"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			httpx.Error(w, req, http.StatusBadRequest, "invalid json")
			return nil
		}
		st, err := svc.ExchangeCode(req.Context(), in.Code, in.State, in.RedirectURI)
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, st)
		return nil
	})

	r.Handle(http.MethodPost, "/api/google-workspace/disconnect", Group, true, func(w http.ResponseWriter, req *http.Request, _ []byte, _ bool) error {
		st, err := svc.Disconnect()
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, st)
		return nil
	})

	// ── Gmail ────────────────────────────────────────────────────────────
	r.Handle(http.MethodGet, "/api/google-workspace/gmail/messages", Group, false, withService("gmail", func(w http.ResponseWriter, req *http.Request, _ []byte, _ bool) error {
		q := req.URL.Query()
		maxRes, _ := strconv.Atoi(q.Get("maxResults"))
		var labels []string
		if raw := strings.TrimSpace(q.Get("labelIds")); raw != "" {
			labels = strings.Split(raw, ",")
		}
		msgs, err := svc.GmailListMessages(req.Context(), q.Get("q"), labels, maxRes)
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, map[string]any{"messages": msgs})
		return nil
	}))

	r.Handle(http.MethodGet, "/api/google-workspace/gmail/messages/:id", Group, false, withService("gmail", func(w http.ResponseWriter, req *http.Request, _ []byte, _ bool) error {
		msg, err := svc.GmailGetMessage(req.Context(), router.Param(req, "id"))
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, msg)
		return nil
	}))

	r.Handle(http.MethodPost, "/api/google-workspace/gmail/drafts", Group, true, withService("gmail", func(w http.ResponseWriter, req *http.Request, body []byte, _ bool) error {
		var in GmailComposeInput
		if err := json.Unmarshal(body, &in); err != nil {
			httpx.Error(w, req, http.StatusBadRequest, "invalid json")
			return nil
		}
		out, err := svc.GmailCreateDraft(req.Context(), in)
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, out)
		return nil
	}))

	r.Handle(http.MethodPost, "/api/google-workspace/gmail/send", Group, true, withService("gmail", func(w http.ResponseWriter, req *http.Request, body []byte, _ bool) error {
		var in GmailComposeInput
		if err := json.Unmarshal(body, &in); err != nil {
			httpx.Error(w, req, http.StatusBadRequest, "invalid json")
			return nil
		}
		out, err := svc.GmailSendMessage(req.Context(), in)
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, out)
		return nil
	}))

	r.Handle(http.MethodPost, "/api/google-workspace/gmail/messages/:id/labels", Group, true, withService("gmail", func(w http.ResponseWriter, req *http.Request, body []byte, _ bool) error {
		var in struct {
			AddLabelIDs    []string `json:"addLabelIds"`
			RemoveLabelIDs []string `json:"removeLabelIds"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			httpx.Error(w, req, http.StatusBadRequest, "invalid json")
			return nil
		}
		out, err := svc.GmailModifyLabels(req.Context(), router.Param(req, "id"), in.AddLabelIDs, in.RemoveLabelIDs)
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, out)
		return nil
	}))

	// ── Google Drive ─────────────────────────────────────────────────────
	r.Handle(http.MethodGet, "/api/google-workspace/drive/files", Group, false, withService("drive", func(w http.ResponseWriter, req *http.Request, _ []byte, _ bool) error {
		q := req.URL.Query()
		ps, _ := strconv.Atoi(q.Get("pageSize"))
		out, err := svc.DriveListFiles(req.Context(), q.Get("q"), q.Get("folderId"), ps, q.Get("pageToken"))
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, out)
		return nil
	}))

	r.Handle(http.MethodGet, "/api/google-workspace/drive/files/:id", Group, false, withService("drive", func(w http.ResponseWriter, req *http.Request, _ []byte, _ bool) error {
		out, err := svc.DriveGetFile(req.Context(), router.Param(req, "id"))
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, out)
		return nil
	}))

	r.Handle(http.MethodGet, "/api/google-workspace/drive/files/:id/content", Group, false, withService("drive", func(w http.ResponseWriter, req *http.Request, _ []byte, _ bool) error {
		data, ct, name, err := svc.DriveDownloadOrExport(req.Context(), router.Param(req, "id"), req.URL.Query().Get("exportMime"))
		if err != nil {
			return writeErr(w, req, err)
		}
		if ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		if name != "" {
			w.Header().Set("X-Drive-Filename", name)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return nil
	}))

	r.Handle(http.MethodPost, "/api/google-workspace/drive/folders", Group, true, withService("drive", func(w http.ResponseWriter, req *http.Request, body []byte, _ bool) error {
		var in struct {
			Name     string `json:"name"`
			ParentID string `json:"parentId"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			httpx.Error(w, req, http.StatusBadRequest, "invalid json")
			return nil
		}
		out, err := svc.DriveCreateFolder(req.Context(), in.Name, in.ParentID)
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, out)
		return nil
	}))

	r.Handle(http.MethodPost, "/api/google-workspace/drive/upload", Group, true, withService("drive", func(w http.ResponseWriter, req *http.Request, body []byte, _ bool) error {
		var in struct {
			Name          string `json:"name"`
			MimeType      string `json:"mimeType"`
			ParentID      string `json:"parentId"`
			Content       string `json:"content"`
			ContentBase64 string `json:"contentBase64"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			httpx.Error(w, req, http.StatusBadRequest, "invalid json")
			return nil
		}
		var raw []byte
		if in.ContentBase64 != "" {
			var err error
			raw, err = base64.StdEncoding.DecodeString(in.ContentBase64)
			if err != nil {
				httpx.Error(w, req, http.StatusBadRequest, "invalid contentBase64")
				return nil
			}
		} else {
			raw = []byte(in.Content)
		}
		out, err := svc.DriveUploadFile(req.Context(), in.Name, in.MimeType, in.ParentID, raw)
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, out)
		return nil
	}))

	// ── Google Docs ──────────────────────────────────────────────────────
	r.Handle(http.MethodGet, "/api/google-workspace/docs/:id", Group, false, withService("docs", func(w http.ResponseWriter, req *http.Request, _ []byte, _ bool) error {
		doc, err := svc.DocsGet(req.Context(), router.Param(req, "id"))
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, doc)
		return nil
	}))

	r.Handle(http.MethodPost, "/api/google-workspace/docs", Group, true, withService("docs", func(w http.ResponseWriter, req *http.Request, body []byte, _ bool) error {
		var in struct {
			Title   string `json:"title"`
			Content string `json:"content"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			httpx.Error(w, req, http.StatusBadRequest, "invalid json")
			return nil
		}
		doc, err := svc.DocsCreate(req.Context(), in.Title, in.Content)
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, doc)
		return nil
	}))

	r.Handle(http.MethodPost, "/api/google-workspace/docs/:id/append", Group, true, withService("docs", func(w http.ResponseWriter, req *http.Request, body []byte, _ bool) error {
		var in struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			httpx.Error(w, req, http.StatusBadRequest, "invalid json")
			return nil
		}
		if err := svc.DocsAppend(req.Context(), router.Param(req, "id"), in.Text); err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, map[string]any{"ok": true})
		return nil
	}))

	// ── Google Sheets ────────────────────────────────────────────────────
	r.Handle(http.MethodGet, "/api/google-workspace/sheets/:id", Group, false, withService("sheets", func(w http.ResponseWriter, req *http.Request, _ []byte, _ bool) error {
		out, err := svc.SheetsGet(req.Context(), router.Param(req, "id"), req.URL.Query().Get("range"))
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, out)
		return nil
	}))

	r.Handle(http.MethodPost, "/api/google-workspace/sheets", Group, true, withService("sheets", func(w http.ResponseWriter, req *http.Request, body []byte, _ bool) error {
		var in struct {
			Title  string   `json:"title"`
			Sheets []string `json:"sheets"`
			Values [][]any  `json:"values"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			httpx.Error(w, req, http.StatusBadRequest, "invalid json")
			return nil
		}
		out, err := svc.SheetsCreate(req.Context(), in.Title, in.Sheets, in.Values)
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, out)
		return nil
	}))

	r.Handle(http.MethodPut, "/api/google-workspace/sheets/:id/values", Group, true, withService("sheets", func(w http.ResponseWriter, req *http.Request, body []byte, _ bool) error {
		var in struct {
			Range            string  `json:"range"`
			Values           [][]any `json:"values"`
			ValueInputOption string  `json:"valueInputOption"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			httpx.Error(w, req, http.StatusBadRequest, "invalid json")
			return nil
		}
		out, err := svc.SheetsUpdateValues(req.Context(), router.Param(req, "id"), in.Range, in.Values, in.ValueInputOption)
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, out)
		return nil
	}))

	r.Handle(http.MethodPost, "/api/google-workspace/sheets/:id/append", Group, true, withService("sheets", func(w http.ResponseWriter, req *http.Request, body []byte, _ bool) error {
		var in struct {
			Range            string  `json:"range"`
			Values           [][]any `json:"values"`
			ValueInputOption string  `json:"valueInputOption"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			httpx.Error(w, req, http.StatusBadRequest, "invalid json")
			return nil
		}
		out, err := svc.SheetsAppendValues(req.Context(), router.Param(req, "id"), in.Range, in.Values, in.ValueInputOption)
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, out)
		return nil
	}))

	// ── Google Calendar ──────────────────────────────────────────────────
	r.Handle(http.MethodGet, "/api/google-workspace/calendar/events", Group, false, withService("calendar", func(w http.ResponseWriter, req *http.Request, _ []byte, _ bool) error {
		q := req.URL.Query()
		maxRes, _ := strconv.Atoi(q.Get("maxResults"))
		out, err := svc.CalendarListEvents(req.Context(), q.Get("calendarId"), q.Get("timeMin"), q.Get("timeMax"), q.Get("q"), maxRes)
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, out)
		return nil
	}))

	r.Handle(http.MethodPost, "/api/google-workspace/calendar/events", Group, true, withService("calendar", func(w http.ResponseWriter, req *http.Request, body []byte, _ bool) error {
		var ev map[string]any
		if err := json.Unmarshal(body, &ev); err != nil {
			httpx.Error(w, req, http.StatusBadRequest, "invalid json")
			return nil
		}
		calID, _ := ev["calendarId"].(string)
		delete(ev, "calendarId")
		out, err := svc.CalendarCreateEvent(req.Context(), calID, ev)
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, out)
		return nil
	}))

	r.Handle(http.MethodPatch, "/api/google-workspace/calendar/events/:id", Group, true, withService("calendar", func(w http.ResponseWriter, req *http.Request, body []byte, _ bool) error {
		var ev map[string]any
		if err := json.Unmarshal(body, &ev); err != nil {
			httpx.Error(w, req, http.StatusBadRequest, "invalid json")
			return nil
		}
		calID, _ := ev["calendarId"].(string)
		delete(ev, "calendarId")
		out, err := svc.CalendarUpdateEvent(req.Context(), calID, router.Param(req, "id"), ev)
		if err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, out)
		return nil
	}))

	r.Handle(http.MethodDelete, "/api/google-workspace/calendar/events/:id", Group, false, withService("calendar", func(w http.ResponseWriter, req *http.Request, _ []byte, _ bool) error {
		if err := svc.CalendarDeleteEvent(req.Context(), req.URL.Query().Get("calendarId"), router.Param(req, "id")); err != nil {
			return writeErr(w, req, err)
		}
		httpx.JSON(w, req, http.StatusOK, map[string]any{"ok": true})
		return nil
	}))
}
