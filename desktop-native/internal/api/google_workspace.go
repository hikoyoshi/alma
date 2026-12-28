package api

import "context"

// GoogleWorkspaceStatus is the safe status returned by GET /api/google-workspace/status.
type GoogleWorkspaceStatus struct {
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

func (c *Client) SaveGoogleWorkspaceConfig(ctx context.Context, clientID, clientSecret, redirectURI string) (GoogleWorkspaceStatus, error) {
	var out GoogleWorkspaceStatus
	body := map[string]any{
		"clientId":     clientID,
		"clientSecret": clientSecret,
		"redirectUri":  redirectURI,
	}
	err := c.do(ctx, "POST", "/api/google-workspace/config", body, &out)
	return out, err
}

func (c *Client) StartGoogleWorkspaceAuth(ctx context.Context, redirectURI string) (GoogleWorkspaceAuthStart, error) {
	var out GoogleWorkspaceAuthStart
	body := map[string]any{}
	if redirectURI != "" {
		body["redirectUri"] = redirectURI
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
