package api

import (
	"context"
	"net/url"
	"strings"
)

// PiSetupStatus mirrors piruntime.SetupStatus from GET /api/pi-runtime/status.
type PiSetupStatus struct {
	Installed        bool     `json:"installed"`
	BinaryPath       string   `json:"binaryPath,omitempty"`
	ManagedInstall   bool     `json:"managedInstall"`
	Version          string   `json:"version,omitempty"`
	NodeInstalled    bool     `json:"nodeInstalled"`
	NpmInstalled     bool     `json:"npmInstalled"`
	AuthConfigured   bool     `json:"authConfigured"`
	PiOAuthProviders []string `json:"piOAuthProviders,omitempty"`
	AlmaProviders    []string `json:"almaProviders,omitempty"`
	EnvProviders     []string `json:"envProviders,omitempty"`
	Missing          []string `json:"missing,omitempty"`
	Installing       bool     `json:"installing"`
	LastInstallError string   `json:"lastInstallError,omitempty"`
}

// PiRuntimeStatus queries the backend for Pi Agent CLI preflight status.
func (c *Client) PiRuntimeStatus(ctx context.Context, customBinary string) (PiSetupStatus, error) {
	var out PiSetupStatus
	path := "/api/pi-runtime/status"
	if b := strings.TrimSpace(customBinary); b != "" {
		path += "?binary=" + url.QueryEscape(b)
	}
	err := c.do(ctx, "GET", path, nil, &out)
	return out, err
}

// InstallPiRuntime triggers a managed local npm install of @mariozechner/pi-coding-agent.
func (c *Client) InstallPiRuntime(ctx context.Context, customBinary string) (PiSetupStatus, error) {
	var out PiSetupStatus
	body := map[string]any{}
	if b := strings.TrimSpace(customBinary); b != "" {
		body["binary"] = b
	}
	err := c.do(ctx, "POST", "/api/pi-runtime/install", body, &out)
	return out, err
}
