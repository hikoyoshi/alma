package googleworkspace

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestOAuthFlowHeadlessAndRefresh(t *testing.T) {
	var refreshCalls atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_ = r.ParseForm()
			gt := r.FormValue("grant_type")
			if gt == "authorization_code" {
				if r.FormValue("code") != "auth-code-123" {
					w.WriteHeader(400)
					_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  "access-1",
					"refresh_token": "refresh-1",
					"token_type":    "Bearer",
					"expires_in":    10, // expires inside 60s refresh window
				})
				return
			}
			if gt == "refresh_token" {
				refreshCalls.Add(1)
				if r.FormValue("refresh_token") != "refresh-1" {
					w.WriteHeader(400)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token": "access-2",
					"token_type":   "Bearer",
					"expires_in":   3600,
				})
				return
			}
		case "/userinfo":
			if r.Header.Get("Authorization") != "Bearer access-1" {
				w.WriteHeader(401)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"email": "me@example.com"})
			return
		}
		w.WriteHeader(404)
	}))
	defer mock.Close()

	svc := &Service{
		DataDir:     t.TempDir(),
		PublicPort:  23001,
		AuthURL:     mock.URL + "/auth",
		TokenURL:    mock.URL + "/token",
		UserInfoURL: mock.URL + "/userinfo",
	}

	st, err := svc.SaveConfig(Config{
		ClientID:     "cid-abc",
		ClientSecret: "csec-xyz",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !st.Configured || st.Connected || !st.HasClientSecret {
		t.Fatalf("unexpected initial status: %+v", st)
	}
	// Ensure raw secret never leaks in Status JSON.
	rawJSON, _ := json.Marshal(st)
	if strings.Contains(string(rawJSON), "csec-xyz") {
		t.Fatalf("client secret leaked in status json: %s", rawJSON)
	}

	start, err := svc.StartAuth("")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(start.AuthURL, "client_id=cid-abc") || start.State == "" {
		t.Fatalf("unexpected start auth result: %+v", start)
	}

	// Headless VPS flow: paste the full redirect callback URL instead of bare code.
	pastedURL := start.RedirectURI + "?code=auth-code-123&state=" + start.State
	st, err = svc.ExchangeCode(context.Background(), pastedURL, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !st.Connected || st.Email != "me@example.com" {
		t.Fatalf("unexpected connected status: %+v", st)
	}

	// Token had expires_in=10 (within 60s window), so AccessToken must auto-refresh to access-2.
	tok, err := svc.AccessToken(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if tok != "access-2" || refreshCalls.Load() != 1 {
		t.Fatalf("expected auto-refresh to access-2, got tok=%q calls=%d", tok, refreshCalls.Load())
	}

	// Subsequent call uses cached valid access-2 without refreshing again.
	tok2, err := svc.AccessToken(context.Background())
	if err != nil || tok2 != "access-2" || refreshCalls.Load() != 1 {
		t.Fatalf("expected cached token, got tok=%q calls=%d err=%v", tok2, refreshCalls.Load(), err)
	}

	// Persistence check across reload.
	svc2 := &Service{DataDir: svc.DataDir, TokenURL: mock.URL + "/token"}
	st2 := svc2.Status()
	if !st2.Connected || st2.Email != "me@example.com" {
		t.Fatalf("expected persisted connection after reload, got %+v", st2)
	}

	st3, err := svc2.Disconnect()
	if err != nil || st3.Connected {
		t.Fatalf("expected disconnect to clear connection, got %+v err=%v", st3, err)
	}
}

func TestWorkspaceAPIs(t *testing.T) {
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer valid-token" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/users/me/messages":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"messages": []map[string]any{{"id": "m1", "threadId": "th1"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/gmail/users/me/messages/m1":
			bodyData := base64.RawURLEncoding.EncodeToString([]byte("Hello from Taiwan!"))
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       "m1",
				"threadId": "th1",
				"snippet":  "Hello from Taiwan!",
				"payload": map[string]any{
					"mimeType": "text/plain",
					"headers": []map[string]string{
						{"name": "Subject", "value": "週報摘要"},
						{"name": "From", "value": "alice@example.com"},
					},
					"body": map[string]any{"data": bodyData},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/gmail/users/me/messages/send":
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["raw"] == "" {
				w.WriteHeader(400)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "sent-1"})
		case r.Method == http.MethodGet && r.URL.Path == "/drive/files":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"files": []map[string]any{{"id": "f1", "name": "Q4 Plan", "mimeType": "application/vnd.google-apps.document"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/drive/files/f1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "f1", "name": "Q4 Plan", "mimeType": "application/vnd.google-apps.document",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/drive/files/f1/export":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("Exported Q4 Plan"))
		case r.Method == http.MethodPost && r.URL.Path == "/upload/files":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "up-1", "name": "notes.md"})
		case r.Method == http.MethodGet && r.URL.Path == "/docs/documents/d1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"documentId": "d1",
				"title":      "Meeting Notes",
				"body": map[string]any{
					"content": []map[string]any{
						{
							"endIndex": 15,
							"paragraph": map[string]any{
								"elements": []map[string]any{
									{"textRun": map[string]any{"content": "Action items:\n"}},
								},
							},
						},
					},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/docs/documents/d1:batchUpdate":
			_ = json.NewEncoder(w).Encode(map[string]any{"documentId": "d1"})
		case r.Method == http.MethodGet && r.URL.Path == "/sheets/spreadsheets/s1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"spreadsheetId": "s1",
				"properties":    map[string]any{"title": "Budget"},
				"sheets":        []map[string]any{{"properties": map[string]any{"title": "Sheet1"}}},
			})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/sheets/spreadsheets/s1/values/"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"range":  "Sheet1!A1:B2",
				"values": [][]any{{"Item", "Cost"}, {"VPS", 12}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/cal/calendars/primary/events":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{"id": "ev1", "summary": "Standup"}},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/cal/calendars/primary/events":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "ev2", "summary": "Lunch"})
		default:
			w.WriteHeader(404)
		}
	}))
	defer mock.Close()

	svc := &Service{
		DataDir:      t.TempDir(),
		GmailBase:    mock.URL + "/gmail",
		DriveBase:    mock.URL + "/drive",
		DriveUpBase:  mock.URL + "/upload",
		DocsBase:     mock.URL + "/docs",
		SheetsBase:   mock.URL + "/sheets",
		CalendarBase: mock.URL + "/cal",
	}
	svc.state.Token = Token{
		AccessToken: "valid-token",
		ExpiryUnix:  time.Now().Add(time.Hour).Unix(),
	}
	svc.loaded = true

	ctx := context.Background()

	// Gmail list + get + send
	msgs, err := svc.GmailListMessages(ctx, "in:inbox", nil, 5)
	if err != nil || len(msgs) != 1 || msgs[0].Subject != "週報摘要" {
		t.Fatalf("GmailListMessages failed: %+v err=%v", msgs, err)
	}
	detail, err := svc.GmailGetMessage(ctx, "m1")
	if err != nil || detail.BodyText != "Hello from Taiwan!" {
		t.Fatalf("GmailGetMessage failed: %+v err=%v", detail, err)
	}
	if _, err := svc.GmailSendMessage(ctx, GmailComposeInput{To: "bob@example.com", Subject: "測試中文主旨", Body: "內文"}); err != nil {
		t.Fatalf("GmailSendMessage failed: %v", err)
	}

	// Drive list + export + upload
	if _, err := svc.DriveListFiles(ctx, "", "", 10, ""); err != nil {
		t.Fatalf("DriveListFiles failed: %v", err)
	}
	data, _, name, err := svc.DriveDownloadOrExport(ctx, "f1", "")
	if err != nil || string(data) != "Exported Q4 Plan" || name != "Q4 Plan" {
		t.Fatalf("DriveDownloadOrExport failed: data=%q name=%q err=%v", string(data), name, err)
	}
	if _, err := svc.DriveUploadFile(ctx, "notes.md", "text/markdown", "", []byte("# Hi")); err != nil {
		t.Fatalf("DriveUploadFile failed: %v", err)
	}

	// Docs get + append
	doc, err := svc.DocsGet(ctx, "d1")
	if err != nil || doc.Text != "Action items:\n" {
		t.Fatalf("DocsGet failed: %+v err=%v", doc, err)
	}
	if err := svc.DocsAppend(ctx, "d1", "- Ship Phase 5\n"); err != nil {
		t.Fatalf("DocsAppend failed: %v", err)
	}

	// Sheets get
	sh, err := svc.SheetsGet(ctx, "s1", "")
	if err != nil || sh["values"] == nil {
		t.Fatalf("SheetsGet failed: %+v err=%v", sh, err)
	}

	// Calendar list + create
	evs, err := svc.CalendarListEvents(ctx, "primary", "", "", "", 10)
	if err != nil || evs["items"] == nil {
		t.Fatalf("CalendarListEvents failed: %+v err=%v", evs, err)
	}
	if _, err := svc.CalendarCreateEvent(ctx, "primary", map[string]any{"summary": "Lunch"}); err != nil {
		t.Fatalf("CalendarCreateEvent failed: %v", err)
	}
}

func TestSelectiveServicesAndJSONImport(t *testing.T) {
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "tok-selective",
				"refresh_token": "ref-selective",
				"token_type":    "Bearer",
				"expires_in":    3600,
				"scope":         "https://www.googleapis.com/auth/gmail.modify https://www.googleapis.com/auth/calendar https://www.googleapis.com/auth/userinfo.email",
			})
		case "/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{"email": "user@example.com"})
		default:
			w.WriteHeader(404)
		}
	}))
	defer mock.Close()

	svc := &Service{
		DataDir:     t.TempDir(),
		PublicPort:  23001,
		AuthURL:     mock.URL + "/auth",
		TokenURL:    mock.URL + "/token",
		UserInfoURL: mock.URL + "/userinfo",
	}

	// Fresh install must NOT pre-select all Google services.
	initial := svc.Status()
	if len(initial.EnabledServices) != 0 {
		t.Fatalf("expected empty enabledServices on fresh install, got %v", initial.EnabledServices)
	}

	// One-click import of downloaded Google Cloud client_secret_*.json (installed format).
	rawJSON := `{"installed":{"client_id":"cid-json","client_secret":"csec-json","redirect_uris":["http://localhost"]}}`
	st, err := svc.ImportClientSecretJSON(rawJSON, "", []string{"calendar", "gmail"})
	if err != nil {
		t.Fatalf("ImportClientSecretJSON failed: %v", err)
	}
	if !st.Configured || st.ClientID != "cid-json" || !sameStringSlice(st.EnabledServices, []string{"gmail", "calendar"}) {
		t.Fatalf("unexpected status after import: %+v", st)
	}

	// Empty service selection must be rejected before starting OAuth.
	if _, err := svc.StartAuthWithServices("", []string{}); err == nil {
		t.Fatalf("expected error when starting OAuth with 0 services selected")
	}

	// Start OAuth for ONLY gmail + calendar; must NOT include drive/docs/sheets scopes or include_granted_scopes.
	start, err := svc.StartAuthWithServices("", []string{"gmail", "calendar"})
	if err != nil {
		t.Fatalf("StartAuthWithServices failed: %v", err)
	}
	if !strings.Contains(start.AuthURL, "gmail.modify") || !strings.Contains(start.AuthURL, "calendar") {
		t.Fatalf("expected gmail + calendar scopes in AuthURL, got %s", start.AuthURL)
	}
	if strings.Contains(start.AuthURL, "drive") || strings.Contains(start.AuthURL, "spreadsheets") || strings.Contains(start.AuthURL, "documents") {
		t.Fatalf("unselected service scopes leaked into AuthURL: %s", start.AuthURL)
	}
	if strings.Contains(start.AuthURL, "include_granted_scopes") {
		t.Fatalf("include_granted_scopes should not be sent when services are explicitly chosen: %s", start.AuthURL)
	}

	// Complete token exchange and verify GrantedServices & RequireService enforcement.
	st, err = svc.ExchangeCode(context.Background(), "code-ok", start.State, "")
	if err != nil {
		t.Fatalf("ExchangeCode failed: %v", err)
	}
	if !st.Connected || st.NeedsReauth || !sameStringSlice(st.GrantedServices, []string{"gmail", "calendar"}) {
		t.Fatalf("unexpected connected status: %+v", st)
	}
	if err := svc.RequireService("gmail"); err != nil {
		t.Fatalf("expected gmail allowed, got %v", err)
	}
	if err := svc.RequireService("calendar"); err != nil {
		t.Fatalf("expected calendar allowed, got %v", err)
	}
	if err := svc.RequireService("drive"); err == nil {
		t.Fatalf("expected drive to be blocked when not enabled")
	}

	// Toggling Drive on after connecting should set NeedsReauth=true and keep Drive blocked until re-authorized.
	st2, err := svc.SaveServices([]string{"gmail", "drive", "calendar"})
	if err != nil {
		t.Fatalf("SaveServices failed: %v", err)
	}
	if !st2.NeedsReauth {
		t.Fatalf("expected NeedsReauth=true after enabling new service")
	}
	if err := svc.RequireService("drive"); err == nil {
		t.Fatalf("expected drive to remain blocked until re-authorized")
	}
}

func TestSaveAuthModeAndDefaultBrowserMode(t *testing.T) {
	dir := t.TempDir()
	svc := &Service{DataDir: dir}
	if st := svc.Status(); st.AuthMode != "browser" || st.BrowserSignedIn {
		t.Fatalf("expected fresh install default authMode=browser browserSignedIn=false, got %+v", st)
	}
	yes := true
	st, err := svc.SaveAuthMode("browser", &yes)
	if err != nil {
		t.Fatalf("SaveAuthMode(browser, true) failed: %v", err)
	}
	if st.AuthMode != "browser" || !st.BrowserSignedIn {
		t.Fatalf("unexpected status after browser sign-in: %+v", st)
	}

	// Reload from disk and switch to oauth mode.
	svc2 := &Service{DataDir: dir}
	if st2 := svc2.Status(); st2.AuthMode != "browser" || !st2.BrowserSignedIn {
		t.Fatalf("state did not persist across reload: %+v", st2)
	}
	st3, err := svc2.SaveAuthMode("oauth", nil)
	if err != nil {
		t.Fatalf("SaveAuthMode(oauth) failed: %v", err)
	}
	if st3.AuthMode != "oauth" || !st3.BrowserSignedIn {
		t.Fatalf("expected authMode=oauth preserving browserSignedIn=true, got %+v", st3)
	}
	if _, err := svc2.SaveAuthMode("enterprise", nil); err == nil {
		t.Fatalf("expected error on invalid authMode")
	}
}

