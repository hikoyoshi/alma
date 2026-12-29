package googleworkspace

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultAuthURL      = "https://accounts.google.com/o/oauth2/v2/auth"
	defaultTokenURL     = "https://oauth2.googleapis.com/token"
	defaultUserInfoURL  = "https://www.googleapis.com/oauth2/v2/userinfo"
	defaultGmailBase    = "https://gmail.googleapis.com/gmail/v1"
	defaultDriveBase    = "https://www.googleapis.com/drive/v3"
	defaultDriveUpBase  = "https://www.googleapis.com/upload/drive/v3"
	defaultDocsBase     = "https://docs.googleapis.com/v1"
	defaultSheetsBase   = "https://sheets.googleapis.com/v4"
	defaultCalendarBase = "https://www.googleapis.com/calendar/v3"
)

type pendingAuth struct {
	RedirectURI string
	Scopes      []string
	CreatedAt   time.Time
}

// Service manages Google OAuth2 credentials and calls Google Workspace APIs.
type Service struct {
	DataDir            string
	PublicPort         int
	DefaultRedirectURI string
	HTTPClient         *http.Client

	// Overridable API endpoints for tests.
	AuthURL      string
	TokenURL     string
	UserInfoURL  string
	GmailBase    string
	DriveBase    string
	DriveUpBase  string
	DocsBase     string
	SheetsBase   string
	CalendarBase string

	mu      sync.Mutex
	loaded  bool
	state   persistedState
	pending map[string]pendingAuth
}

// StartAuthResult is returned by StartAuth.
type StartAuthResult struct {
	AuthURL     string `json:"authUrl"`
	State       string `json:"state"`
	RedirectURI string `json:"redirectUri"`
}

func (s *Service) httpClient() *http.Client {
	if s.HTTPClient != nil {
		return s.HTTPClient
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (s *Service) authURL() string {
	if s.AuthURL != "" {
		return s.AuthURL
	}
	return defaultAuthURL
}

func (s *Service) tokenURL() string {
	if s.TokenURL != "" {
		return s.TokenURL
	}
	return defaultTokenURL
}

func (s *Service) userInfoURL() string {
	if s.UserInfoURL != "" {
		return s.UserInfoURL
	}
	return defaultUserInfoURL
}

func (s *Service) gmailBase() string {
	if s.GmailBase != "" {
		return strings.TrimRight(s.GmailBase, "/")
	}
	return defaultGmailBase
}

func (s *Service) driveBase() string {
	if s.DriveBase != "" {
		return strings.TrimRight(s.DriveBase, "/")
	}
	return defaultDriveBase
}

func (s *Service) driveUpBase() string {
	if s.DriveUpBase != "" {
		return strings.TrimRight(s.DriveUpBase, "/")
	}
	return defaultDriveUpBase
}

func (s *Service) docsBase() string {
	if s.DocsBase != "" {
		return strings.TrimRight(s.DocsBase, "/")
	}
	return defaultDocsBase
}

func (s *Service) sheetsBase() string {
	if s.SheetsBase != "" {
		return strings.TrimRight(s.SheetsBase, "/")
	}
	return defaultSheetsBase
}

func (s *Service) calendarBase() string {
	if s.CalendarBase != "" {
		return strings.TrimRight(s.CalendarBase, "/")
	}
	return defaultCalendarBase
}

// StartAuth generates a Google OAuth2 authorization URL using currently selected services/scopes.
func (s *Service) StartAuth(overrideRedirectURI string) (StartAuthResult, error) {
	return s.StartAuthWithServices(overrideRedirectURI, nil)
}

// StartAuthWithServices generates a Google OAuth2 authorization URL scoped strictly
// to the user's selected services (when services != nil, persists that selection first).
func (s *Service) StartAuthWithServices(overrideRedirectURI string, services []string) (StartAuthResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	if strings.TrimSpace(s.state.Config.ClientID) == "" || strings.TrimSpace(s.state.Config.ClientSecret) == "" {
		return StartAuthResult{}, errors.New("Google OAuth Client ID and Client Secret must be configured first")
	}
	if services != nil {
		norm := NormalizeServices(services)
		s.state.Config.Services = norm
		s.state.Config.ServicesConfigured = true
		s.state.Config.Scopes = ScopesForServices(norm)
		_ = s.saveLocked()
	}
	scopes := s.effectiveScopesLocked()
	if len(scopes) == 0 {
		return StartAuthResult{}, errors.New("please select at least one Google service (e.g. Gmail, Drive, Calendar) before connecting")
	}
	redir := s.effectiveRedirectURILocked(overrideRedirectURI)
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return StartAuthResult{}, err
	}
	st := hex.EncodeToString(buf)
	if s.pending == nil {
		s.pending = map[string]pendingAuth{}
	}
	// Prune stale states older than 20 minutes.
	now := time.Now()
	for k, v := range s.pending {
		if now.Sub(v.CreatedAt) > 20*time.Minute {
			delete(s.pending, k)
		}
	}
	s.pending[st] = pendingAuth{
		RedirectURI: redir,
		Scopes:      append([]string(nil), scopes...),
		CreatedAt:   now,
	}

	q := url.Values{}
	q.Set("client_id", s.state.Config.ClientID)
	q.Set("redirect_uri", redir)
	q.Set("response_type", "code")
	q.Set("scope", strings.Join(scopes, " "))
	q.Set("access_type", "offline")
	q.Set("prompt", "consent")
	// Only merge previously granted scopes for legacy configs without explicit per-service selection.
	if !s.state.Config.ServicesConfigured {
		q.Set("include_granted_scopes", "true")
	}
	q.Set("state", st)

	return StartAuthResult{
		AuthURL:     s.authURL() + "?" + q.Encode(),
		State:       st,
		RedirectURI: redir,
	}, nil
}

// ParseCodeOrURL extracts the OAuth authorization code and optional state from either
// a bare code string or a full pasted redirect callback URL (ideal for headless Linux VPS).
func ParseCodeOrURL(codeOrURL string) (code, state string) {
	raw := strings.TrimSpace(codeOrURL)
	if raw == "" {
		return "", ""
	}
	if strings.Contains(raw, "://") || strings.Contains(raw, "code=") {
		if u, err := url.Parse(raw); err == nil {
			if c := strings.TrimSpace(u.Query().Get("code")); c != "" {
				return c, strings.TrimSpace(u.Query().Get("state"))
			}
		}
		if vals, err := url.ParseQuery(strings.TrimPrefix(raw, "?")); err == nil {
			if c := strings.TrimSpace(vals.Get("code")); c != "" {
				return c, strings.TrimSpace(vals.Get("state"))
			}
		}
	}
	return raw, ""
}

// ExchangeCode exchanges an authorization code (or pasted callback URL) for OAuth2 tokens.
func (s *Service) ExchangeCode(ctx context.Context, codeOrURL, stateParam, overrideRedirectURI string) (Status, error) {
	code, parsedState := ParseCodeOrURL(codeOrURL)
	if code == "" {
		return Status{}, errors.New("authorization code is required")
	}
	if stateParam == "" {
		stateParam = parsedState
	}

	s.mu.Lock()
	s.loadLocked()
	cid := strings.TrimSpace(s.state.Config.ClientID)
	sec := strings.TrimSpace(s.state.Config.ClientSecret)
	redir := s.effectiveRedirectURILocked(overrideRedirectURI)
	var requestedScopes []string
	if stateParam != "" && s.pending != nil {
		if p, ok := s.pending[stateParam]; ok {
			if p.RedirectURI != "" {
				redir = p.RedirectURI
			}
			requestedScopes = p.Scopes
			delete(s.pending, stateParam)
		}
	}
	if len(requestedScopes) == 0 {
		requestedScopes = s.effectiveScopesLocked()
	}
	s.mu.Unlock()

	if cid == "" || sec == "" {
		return Status{}, errors.New("Google OAuth Client ID and Client Secret are not configured")
	}

	form := url.Values{}
	form.Set("code", code)
	form.Set("client_id", cid)
	form.Set("client_secret", sec)
	form.Set("redirect_uri", redir)
	form.Set("grant_type", "authorization_code")

	tokResp, err := s.postTokenForm(ctx, form)
	if err != nil {
		s.recordError(err.Error())
		return Status{}, err
	}

	email := s.fetchUserEmail(ctx, tokResp.AccessToken)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	s.state.Token.AccessToken = tokResp.AccessToken
	if tokResp.RefreshToken != "" {
		s.state.Token.RefreshToken = tokResp.RefreshToken
	}
	if tokResp.TokenType != "" {
		s.state.Token.TokenType = tokResp.TokenType
	}
	if tokResp.ExpiresIn > 0 {
		s.state.Token.ExpiryUnix = time.Now().Add(time.Duration(tokResp.ExpiresIn) * time.Second).Unix()
	}
	if email != "" {
		s.state.Token.Email = email
	}
	if fields := strings.Fields(tokResp.Scope); len(fields) > 0 {
		s.state.Token.GrantedScopes = fields
	} else if len(requestedScopes) > 0 {
		s.state.Token.GrantedScopes = requestedScopes
	}
	s.state.LastError = ""
	if err := s.saveLocked(); err != nil {
		return Status{}, err
	}
	return s.statusUnlocked(), nil
}

// Disconnect clears stored OAuth tokens while keeping client configuration intact.
func (s *Service) Disconnect() (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	s.state.Token = Token{}
	s.state.LastError = ""
	if err := s.saveLocked(); err != nil {
		return Status{}, err
	}
	return s.statusUnlocked(), nil
}

// AccessToken returns a valid Bearer access token, automatically refreshing if expired.
func (s *Service) AccessToken(ctx context.Context) (string, error) {
	s.mu.Lock()
	s.loadLocked()
	tok := s.state.Token
	cid := strings.TrimSpace(s.state.Config.ClientID)
	sec := strings.TrimSpace(s.state.Config.ClientSecret)
	if tok.AccessToken != "" && (tok.ExpiryUnix == 0 || time.Now().Unix() < tok.ExpiryUnix-60) {
		s.mu.Unlock()
		return tok.AccessToken, nil
	}
	refresh := strings.TrimSpace(tok.RefreshToken)
	s.mu.Unlock()

	if refresh == "" {
		return "", errors.New("Google Workspace is not connected; authorize via Settings → Channels → Google or fall back to browser automation")
	}
	if cid == "" || sec == "" {
		return "", errors.New("Google OAuth client credentials missing")
	}

	form := url.Values{}
	form.Set("client_id", cid)
	form.Set("client_secret", sec)
	form.Set("refresh_token", refresh)
	form.Set("grant_type", "refresh_token")

	tokResp, err := s.postTokenForm(ctx, form)
	if err != nil {
		s.recordError("token refresh failed: " + err.Error())
		return "", err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	s.state.Token.AccessToken = tokResp.AccessToken
	if tokResp.RefreshToken != "" {
		s.state.Token.RefreshToken = tokResp.RefreshToken
	}
	if tokResp.ExpiresIn > 0 {
		s.state.Token.ExpiryUnix = time.Now().Add(time.Duration(tokResp.ExpiresIn) * time.Second).Unix()
	}
	if fields := strings.Fields(tokResp.Scope); len(fields) > 0 {
		s.state.Token.GrantedScopes = fields
	}
	s.state.LastError = ""
	_ = s.saveLocked()
	return s.state.Token.AccessToken, nil
}

type oauthTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	Scope        string `json:"scope"`
	Error        string `json:"error"`
	ErrorDesc    string `json:"error_description"`
}

func (s *Service) postTokenForm(ctx context.Context, form url.Values) (oauthTokenResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.tokenURL(), strings.NewReader(form.Encode()))
	if err != nil {
		return oauthTokenResponse{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.httpClient().Do(req)
	if err != nil {
		return oauthTokenResponse{}, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var tr oauthTokenResponse
	_ = json.Unmarshal(body, &tr)
	if resp.StatusCode >= 400 || tr.Error != "" {
		msg := tr.ErrorDesc
		if msg == "" {
			msg = tr.Error
		}
		if msg == "" {
			msg = strings.TrimSpace(string(body))
		}
		return oauthTokenResponse{}, fmt.Errorf("google oauth error (%d): %s", resp.StatusCode, msg)
	}
	if tr.AccessToken == "" {
		return oauthTokenResponse{}, errors.New("google oauth returned empty access_token")
	}
	return tr, nil
}

func (s *Service) fetchUserEmail(ctx context.Context, accessToken string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.userInfoURL(), nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := s.httpClient().Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var info struct {
		Email string `json:"email"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&info)
	return strings.TrimSpace(info.Email)
}

func (s *Service) recordError(msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	s.state.LastError = msg
	_ = s.saveLocked()
}

func itoa(n int) string {
	return strconv.Itoa(n)
}
