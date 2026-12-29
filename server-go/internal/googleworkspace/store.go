package googleworkspace

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DefaultScopes covers Gmail, Drive, Docs, Sheets, Calendar, and account email.
var DefaultScopes = []string{
	"https://www.googleapis.com/auth/gmail.modify",
	"https://www.googleapis.com/auth/gmail.compose",
	"https://www.googleapis.com/auth/drive",
	"https://www.googleapis.com/auth/documents",
	"https://www.googleapis.com/auth/spreadsheets",
	"https://www.googleapis.com/auth/calendar",
	"https://www.googleapis.com/auth/userinfo.email",
}

// Config holds the personal Google integration settings persisted in DataDir.
type Config struct {
	AuthMode           string   `json:"authMode,omitempty"` // "browser" (zero-setup personal browser login) | "oauth" (personal @gmail.com OAuth2 API)
	BrowserSignedIn    bool     `json:"browserSignedIn,omitempty"`
	ClientID           string   `json:"clientId"`
	ClientSecret       string   `json:"clientSecret"`
	RedirectURI        string   `json:"redirectUri,omitempty"`
	Services           []string `json:"services,omitempty"`
	ServicesConfigured bool     `json:"servicesConfigured,omitempty"`
	Scopes             []string `json:"scopes,omitempty"`
}

// Token holds the OAuth2 credentials for the signed-in Google account.
type Token struct {
	AccessToken   string   `json:"accessToken,omitempty"`
	RefreshToken  string   `json:"refreshToken,omitempty"`
	TokenType     string   `json:"tokenType,omitempty"`
	ExpiryUnix    int64    `json:"expiryUnix,omitempty"`
	Email         string   `json:"email,omitempty"`
	GrantedScopes []string `json:"grantedScopes,omitempty"`
}

type persistedState struct {
	Config    Config `json:"config"`
	Token     Token  `json:"token"`
	LastError string `json:"lastError,omitempty"`
}

// Status is the safe public status returned by GET /api/google-workspace/status.
// It never exposes clientSecret, accessToken, or refreshToken.
type Status struct {
	AuthMode          string        `json:"authMode"` // "browser" | "oauth"
	BrowserSignedIn   bool          `json:"browserSignedIn"`
	Configured        bool          `json:"configured"`
	Connected         bool          `json:"connected"`
	Email             string        `json:"email,omitempty"`
	ClientID          string        `json:"clientId,omitempty"`
	HasClientSecret   bool          `json:"hasClientSecret"`
	RedirectURI       string        `json:"redirectUri"`
	EnabledServices   []string      `json:"enabledServices"`
	GrantedServices   []string      `json:"grantedServices"`
	AvailableServices []ServiceInfo `json:"availableServices"`
	NeedsReauth       bool          `json:"needsReauth"`
	GcloudInstalled   bool          `json:"gcloudInstalled"`
	Scopes            []string      `json:"scopes"`
	ExpiresAt         string        `json:"expiresAt,omitempty"`
	LastError         string        `json:"lastError,omitempty"`
}

func (s *Service) statePath() string {
	return filepath.Join(s.DataDir, "google-workspace.json")
}

func (s *Service) loadLocked() {
	if s.loaded || s.DataDir == "" {
		s.loaded = true
		return
	}
	s.loaded = true
	b, err := os.ReadFile(s.statePath())
	if err != nil {
		return
	}
	var st persistedState
	if json.Unmarshal(b, &st) == nil {
		s.state = st
	}
}

func (s *Service) saveLocked() error {
	if s.DataDir == "" {
		return nil
	}
	if err := os.MkdirAll(s.DataDir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	target := s.statePath()
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

func (s *Service) isConnectedLocked() bool {
	tok := s.state.Token
	return strings.TrimSpace(tok.RefreshToken) != "" || (strings.TrimSpace(tok.AccessToken) != "" && tok.ExpiryUnix > time.Now().Unix())
}

func (s *Service) enabledServicesLocked() []string {
	cfg := s.state.Config
	if cfg.ServicesConfigured || len(cfg.Services) > 0 {
		return NormalizeServices(cfg.Services)
	}
	if len(cfg.Scopes) > 0 {
		return ServicesFromScopes(cfg.Scopes)
	}
	if s.isConnectedLocked() {
		if len(s.state.Token.GrantedScopes) > 0 {
			return ServicesFromScopes(s.state.Token.GrantedScopes)
		}
		return ServicesFromScopes(DefaultScopes)
	}
	// Fresh install: nothing pre-selected so the user explicitly chooses which services to link.
	return []string{}
}

func (s *Service) grantedServicesLocked() []string {
	if !s.isConnectedLocked() {
		return []string{}
	}
	if len(s.state.Token.GrantedScopes) > 0 {
		return ServicesFromScopes(s.state.Token.GrantedScopes)
	}
	if s.state.Config.ServicesConfigured || len(s.state.Config.Services) > 0 {
		return NormalizeServices(s.state.Config.Services)
	}
	if len(s.state.Config.Scopes) > 0 {
		return ServicesFromScopes(s.state.Config.Scopes)
	}
	return ServicesFromScopes(DefaultScopes)
}

func (s *Service) effectiveScopesLocked() []string {
	cfg := s.state.Config
	if cfg.ServicesConfigured || len(cfg.Services) > 0 {
		return ScopesForServices(cfg.Services)
	}
	if len(cfg.Scopes) > 0 {
		out := make([]string, 0, len(cfg.Scopes))
		for _, sc := range cfg.Scopes {
			if t := strings.TrimSpace(sc); t != "" {
				out = append(out, t)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	out := make([]string, len(DefaultScopes))
	copy(out, DefaultScopes)
	return out
}

func (s *Service) effectiveRedirectURILocked(fallback string) string {
	if u := strings.TrimSpace(s.state.Config.RedirectURI); u != "" {
		return u
	}
	if u := strings.TrimSpace(fallback); u != "" {
		return u
	}
	return s.defaultRedirectURI()
}

func (s *Service) defaultRedirectURI() string {
	if s.DefaultRedirectURI != "" {
		return s.DefaultRedirectURI
	}
	port := s.PublicPort
	if port <= 0 {
		port = 23001
	}
	return "http://127.0.0.1:" + itoa(port) + "/api/google-workspace/auth/callback"
}

// Status returns the current non-secret connection status.
func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	return s.statusUnlocked()
}

// SaveConfig updates OAuth2 client settings. Empty clientSecret keeps the saved secret.
func (s *Service) SaveConfig(in Config) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	if cid := strings.TrimSpace(in.ClientID); cid != "" {
		s.state.Config.ClientID = cid
	}
	if sec := strings.TrimSpace(in.ClientSecret); sec != "" {
		s.state.Config.ClientSecret = sec
	}
	s.state.Config.RedirectURI = strings.TrimSpace(in.RedirectURI)
	if in.ServicesConfigured || in.Services != nil {
		s.state.Config.Services = NormalizeServices(in.Services)
		s.state.Config.ServicesConfigured = true
		s.state.Config.Scopes = ScopesForServices(s.state.Config.Services)
	} else if len(in.Scopes) > 0 {
		var clean []string
		for _, sc := range in.Scopes {
			if t := strings.TrimSpace(sc); t != "" {
				clean = append(clean, t)
			}
		}
		s.state.Config.Scopes = clean
	}
	s.state.LastError = ""
	if err := s.saveLocked(); err != nil {
		return Status{}, err
	}
	return s.statusUnlocked(), nil
}

// SaveServices updates which Google Workspace services are selected for connection.
func (s *Service) SaveServices(services []string) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	norm := NormalizeServices(services)
	s.state.Config.Services = norm
	s.state.Config.ServicesConfigured = true
	s.state.Config.Scopes = ScopesForServices(norm)
	s.state.LastError = ""
	if err := s.saveLocked(); err != nil {
		return Status{}, err
	}
	return s.statusUnlocked(), nil
}

// ImportClientSecretJSON parses a Google Cloud OAuth client_secret_*.json payload and saves it.
func (s *Service) ImportClientSecretJSON(rawJSON, overrideRedirectURI string, services []string) (Status, error) {
	cid, sec, jsonRedir, err := ParseClientSecretJSON(rawJSON)
	if err != nil {
		return Status{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	s.state.Config.ClientID = cid
	s.state.Config.ClientSecret = sec
	if r := strings.TrimSpace(overrideRedirectURI); r != "" {
		s.state.Config.RedirectURI = r
	} else if jsonRedir != "" && strings.TrimSpace(s.state.Config.RedirectURI) == "" {
		s.state.Config.RedirectURI = jsonRedir
	}
	if services != nil {
		norm := NormalizeServices(services)
		s.state.Config.Services = norm
		s.state.Config.ServicesConfigured = true
		s.state.Config.Scopes = ScopesForServices(norm)
	}
	s.state.LastError = ""
	if err := s.saveLocked(); err != nil {
		return Status{}, err
	}
	return s.statusUnlocked(), nil
}

// SaveAuthMode switches between zero-setup personal browser login ("browser")
// and personal Google OAuth2 API ("oauth"), optionally updating browserSignedIn.
func (s *Service) SaveAuthMode(mode string, browserSignedIn *bool) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	m := strings.ToLower(strings.TrimSpace(mode))
	switch m {
	case "", "browser", "oauth":
		if m != "" {
			s.state.Config.AuthMode = m
		}
	default:
		return Status{}, fmt.Errorf("invalid authMode %q (expected browser or oauth)", mode)
	}
	if browserSignedIn != nil {
		s.state.Config.BrowserSignedIn = *browserSignedIn
	}
	s.state.LastError = ""
	if err := s.saveLocked(); err != nil {
		return Status{}, err
	}
	return s.statusUnlocked(), nil
}

// RequireService verifies that a specific Google service (gmail, drive, docs, sheets, calendar)
// is enabled and authorized before executing API calls for that service.
func (s *Service) RequireService(serviceID string) error {
	id := strings.ToLower(strings.TrimSpace(serviceID))
	info, ok := serviceInfoByID(id)
	if !ok {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()

	cfg := s.state.Config
	if cfg.ServicesConfigured || len(cfg.Services) > 0 {
		enabled := NormalizeServices(cfg.Services)
		found := false
		for _, e := range enabled {
			if e == id {
				found = true
				break
			}
		}
		if !found {
			return &APIError{
				Status: http.StatusForbidden,
				Body:   fmt.Sprintf("%s is not enabled in Settings → Channels → Google (select it first to allow access)", info.Label),
			}
		}
	}
	if len(s.state.Token.GrantedScopes) > 0 {
		granted := ServicesFromScopes(s.state.Token.GrantedScopes)
		found := false
		for _, g := range granted {
			if g == id {
				found = true
				break
			}
		}
		if !found {
			return &APIError{
				Status: http.StatusForbidden,
				Body:   fmt.Sprintf("%s has not been authorized yet — click Update Authorization in Settings → Channels → Google", info.Label),
			}
		}
	}
	return nil
}

func (s *Service) effectiveAuthModeLocked(configured, connected bool) string {
	switch strings.ToLower(strings.TrimSpace(s.state.Config.AuthMode)) {
	case "browser":
		return "browser"
	case "oauth":
		return "oauth"
	}
	if connected || configured {
		return "oauth"
	}
	return "browser"
}

func (s *Service) statusUnlocked() Status {
	cfg := s.state.Config
	tok := s.state.Token
	configured := strings.TrimSpace(cfg.ClientID) != "" && strings.TrimSpace(cfg.ClientSecret) != ""
	connected := s.isConnectedLocked()
	enabled := s.enabledServicesLocked()
	granted := s.grantedServicesLocked()
	scopes := s.effectiveScopesLocked()
	if scopes == nil {
		scopes = []string{}
	}
	avail := make([]ServiceInfo, len(AllServices))
	copy(avail, AllServices)

	needsReauth := connected && !sameStringSlice(enabled, granted)

	st := Status{
		AuthMode:          s.effectiveAuthModeLocked(configured, connected),
		BrowserSignedIn:   cfg.BrowserSignedIn,
		Configured:        configured,
		Connected:         connected,
		Email:             tok.Email,
		ClientID:          cfg.ClientID,
		HasClientSecret:   strings.TrimSpace(cfg.ClientSecret) != "",
		RedirectURI:       s.effectiveRedirectURILocked(""),
		EnabledServices:   enabled,
		GrantedServices:   granted,
		AvailableServices: avail,
		NeedsReauth:       needsReauth,
		GcloudInstalled:   isGcloudInstalled(),
		Scopes:            scopes,
		LastError:         s.state.LastError,
	}
	if tok.ExpiryUnix > 0 {
		st.ExpiresAt = time.Unix(tok.ExpiryUnix, 0).UTC().Format(time.RFC3339)
	}
	return st
}
