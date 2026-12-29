package api

import "context"

// GoogleWorkspaceServiceInfo describes one selectable Google Workspace service.
type GoogleWorkspaceServiceInfo struct {
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	GoogleAPI string   `json:"googleApi"`
	Scopes    []string `json:"scopes"`
}

// GoogleWorkspaceStatus is the safe status returned by GET /api/google-workspace/status.
type GoogleWorkspaceStatus struct {
	AuthMode          string                       `json:"authMode"` // "browser" | "oauth"
	BrowserSignedIn   bool                         `json:"browserSignedIn"`
	Configured        bool                         `json:"configured"`
	Connected         bool                         `json:"connected"`
	Email             string                       `json:"email,omitempty"`
	ClientID          string                       `json:"clientId,omitempty"`
	HasClientSecret   bool                         `json:"hasClientSecret"`
	RedirectURI       string                       `json:"redirectUri"`
	EnabledServices   []string                     `json:"enabledServices"`
	GrantedServices   []string                     `json:"grantedServices"`
	AvailableServices []GoogleWorkspaceServiceInfo `json:"availableServices,omitempty"`
	NeedsReauth       bool                         `json:"needsReauth"`
	GcloudInstalled   bool                         `json:"gcloudInstalled"`
	Scopes            []string                     `json:"scopes"`
	ExpiresAt         string                       `json:"expiresAt,omitempty"`
	LastError         string                       `json:"lastError,omitempty"`
}

// GoogleWorkspaceAuthStart is returned by POST /api/google-workspace/auth/start.
type GoogleWorkspaceAuthStart struct {
	AuthURL     string `json:"authUrl"`
	State       string `json:"state"`
	RedirectURI string `json:"redirectUri"`
}

func (c *Client) GoogleWorkspaceStatus(ctx context.Context) (GoogleWorkspaceStatus, error) {
	var out GoogleWorkspaceStatus
	err := c.do(ctx, "GET", "/api/google-workspace/status", nil, &out)
	return out, err
}

func (c *Client) SaveGoogleWorkspaceConfig(ctx context.Context, clientID, clientSecret, redirectURI string, services []string) (GoogleWorkspaceStatus, error) {
	var out GoogleWorkspaceStatus
	body := map[string]any{
		"clientId":     clientID,
		"clientSecret": clientSecret,
		"redirectUri":  redirectURI,
	}
	if services != nil {
		body["services"] = services
		body["servicesConfigured"] = true
	}
	err := c.do(ctx, "POST", "/api/google-workspace/config", body, &out)
	return out, err
}

func (c *Client) SaveGoogleWorkspaceServices(ctx context.Context, services []string) (GoogleWorkspaceStatus, error) {
	var out GoogleWorkspaceStatus
	if services == nil {
		services = []string{}
	}
	body := map[string]any{
		"services": services,
	}
	err := c.do(ctx, "POST", "/api/google-workspace/services", body, &out)
	return out, err
}

func (c *Client) SaveGoogleWorkspaceMode(ctx context.Context, authMode string, browserSignedIn *bool) (GoogleWorkspaceStatus, error) {
	var out GoogleWorkspaceStatus
	body := map[string]any{}
	if authMode != "" {
		body["authMode"] = authMode
	}
	if browserSignedIn != nil {
		body["browserSignedIn"] = *browserSignedIn
	}
	err := c.do(ctx, "POST", "/api/google-workspace/mode", body, &out)
	return out, err
}

func (c *Client) ImportGoogleWorkspaceJSON(ctx context.Context, rawJSON, redirectURI string, services []string) (GoogleWorkspaceStatus, error) {
	var out GoogleWorkspaceStatus
	body := map[string]any{
		"rawJson": rawJSON,
	}
	if redirectURI != "" {
		body["redirectUri"] = redirectURI
	}
	if services != nil {
		body["services"] = services
	}
	err := c.do(ctx, "POST", "/api/google-workspace/import-json", body, &out)
	return out, err
}

func (c *Client) StartGoogleWorkspaceAuth(ctx context.Context, redirectURI string, services []string) (GoogleWorkspaceAuthStart, error) {
	var out GoogleWorkspaceAuthStart
	body := map[string]any{}
	if redirectURI != "" {
		body["redirectUri"] = redirectURI
	}
	if services != nil {
		body["services"] = services
	}
	err := c.do(ctx, "POST", "/api/google-workspace/auth/start", body, &out)
	return out, err
}

func (c *Client) ExchangeGoogleWorkspaceCode(ctx context.Context, code, state, redirectURI string) (GoogleWorkspaceStatus, error) {
	var out GoogleWorkspaceStatus
	body := map[string]any{
		"code":        code,
		"state":       state,
		"redirectUri": redirectURI,
	}
	err := c.do(ctx, "POST", "/api/google-workspace/auth/exchange", body, &out)
	return out, err
}

func (c *Client) DisconnectGoogleWorkspace(ctx context.Context) (GoogleWorkspaceStatus, error) {
	var out GoogleWorkspaceStatus
	err := c.do(ctx, "POST", "/api/google-workspace/disconnect", map[string]any{}, &out)
	return out, err
}
