package googleworkspace

import (
	"encoding/json"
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

// Config holds the Google OAuth2 client settings persisted in DataDir.
type Config struct {
	ClientID     string   `json:"clientId"`
	ClientSecret string   `json:"clientSecret"`
	RedirectURI  string   `json:"redirectUri,omitempty"`
	Scopes       []string `json:"scopes,omitempty"`
}

// Token holds the OAuth2 credentials for the signed-in Google account.
type Token struct {
	AccessToken  string `json:"accessToken,omitempty"`
	RefreshToken string `json:"refreshToken,omitempty"`
	TokenType    string `json:"tokenType,omitempty"`
	ExpiryUnix   int64  `json:"expiryUnix,omitempty"`
	Email        string `json:"email,omitempty"`
}

type persistedState struct {
	Config    Config `json:"config"`
	Token     Token  `json:"token"`
	LastError string `json:"lastError,omitempty"`
}

// Status is the safe public status returned by GET /api/google-workspace/status.
// It never exposes clientSecret, accessToken, or refreshToken.
type Status struct {
	Configured      bool     `json:"configured"`
	Connected       bool     `json:"connected"`
	Email           string   `json:"email,omitempty"`
	ClientID        string   `json:"clientId,omitempty"`
	HasClientSecret bool     `json:"hasClientSecret"`
	RedirectURI     string   `json:"redirectUri"`
	Scopes          []string `json:"scopes"`
	ExpiresAt       string   `json:"expiresAt,omitempty"`
	LastError       string   `json:"lastError,omitempty"`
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

func (s *Service) effectiveScopesLocked() []string {
	if len(s.state.Config.Scopes) > 0 {
		out := make([]string, 0, len(s.state.Config.Scopes))
		for _, sc := range s.state.Config.Scopes {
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
	cfg := s.state.Config
	tok := s.state.Token
	st := Status{
		Configured:      strings.TrimSpace(cfg.ClientID) != "" && strings.TrimSpace(cfg.ClientSecret) != "",
		Connected:       strings.TrimSpace(tok.RefreshToken) != "" || (strings.TrimSpace(tok.AccessToken) != "" && tok.ExpiryUnix > time.Now().Unix()),
		Email:           tok.Email,
		ClientID:        cfg.ClientID,
		HasClientSecret: strings.TrimSpace(cfg.ClientSecret) != "",
		RedirectURI:     s.effectiveRedirectURILocked(""),
		Scopes:          s.effectiveScopesLocked(),
		LastError:       s.state.LastError,
	}
	if tok.ExpiryUnix > 0 {
		st.ExpiresAt = time.Unix(tok.ExpiryUnix, 0).UTC().Format(time.RFC3339)
	}
	return st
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
	if len(in.Scopes) > 0 {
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

func (s *Service) statusUnlocked() Status {
	cfg := s.state.Config
	tok := s.state.Token
	st := Status{
		Configured:      strings.TrimSpace(cfg.ClientID) != "" && strings.TrimSpace(cfg.ClientSecret) != "",
		Connected:       strings.TrimSpace(tok.RefreshToken) != "" || (strings.TrimSpace(tok.AccessToken) != "" && tok.ExpiryUnix > time.Now().Unix()),
		Email:           tok.Email,
		ClientID:        cfg.ClientID,
		HasClientSecret: strings.TrimSpace(cfg.ClientSecret) != "",
		RedirectURI:     s.effectiveRedirectURILocked(""),
		Scopes:          s.effectiveScopesLocked(),
		LastError:       s.state.LastError,
	}
	if tok.ExpiryUnix > 0 {
		st.ExpiresAt = time.Unix(tok.ExpiryUnix, 0).UTC().Format(time.RFC3339)
	}
	return st
}
