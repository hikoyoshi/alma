package googleworkspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// ServiceInfo describes one individually selectable Google Workspace service.
type ServiceInfo struct {
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	GoogleAPI string   `json:"googleApi"`
	Scopes    []string `json:"scopes"`
}

const userInfoEmailScope = "https://www.googleapis.com/auth/userinfo.email"

// AllServices lists every Google Workspace service users can selectively connect.
var AllServices = []ServiceInfo{
	{
		ID:        "gmail",
		Label:     "Gmail",
		GoogleAPI: "gmail.googleapis.com",
		Scopes: []string{
			"https://www.googleapis.com/auth/gmail.modify",
			"https://www.googleapis.com/auth/gmail.compose",
		},
	},
	{
		ID:        "drive",
		Label:     "Google Drive",
		GoogleAPI: "drive.googleapis.com",
		Scopes: []string{
			"https://www.googleapis.com/auth/drive",
		},
	},
	{
		ID:        "docs",
		Label:     "Google Docs",
		GoogleAPI: "docs.googleapis.com",
		Scopes: []string{
			"https://www.googleapis.com/auth/documents",
		},
	},
	{
		ID:        "sheets",
		Label:     "Google Sheets",
		GoogleAPI: "sheets.googleapis.com",
		Scopes: []string{
			"https://www.googleapis.com/auth/spreadsheets",
		},
	},
	{
		ID:        "calendar",
		Label:     "Google Calendar",
		GoogleAPI: "calendar-json.googleapis.com",
		Scopes: []string{
			"https://www.googleapis.com/auth/calendar",
		},
	},
}

func serviceInfoByID(id string) (ServiceInfo, bool) {
	id = strings.ToLower(strings.TrimSpace(id))
	for _, s := range AllServices {
		if s.ID == id {
			return s, true
		}
	}
	return ServiceInfo{}, false
}

// NormalizeServices filters unknown IDs, deduplicates, and returns IDs in canonical order.
func NormalizeServices(in []string) []string {
	want := map[string]bool{}
	for _, raw := range in {
		id := strings.ToLower(strings.TrimSpace(raw))
		if _, ok := serviceInfoByID(id); ok {
			want[id] = true
		}
	}
	out := make([]string, 0, len(want))
	for _, s := range AllServices {
		if want[s.ID] {
			out = append(out, s.ID)
		}
	}
	return out
}

// ScopesForServices expands selected service IDs into OAuth2 scopes plus minimal email identity scope.
func ScopesForServices(services []string) []string {
	norm := NormalizeServices(services)
	if len(norm) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, id := range norm {
		info, _ := serviceInfoByID(id)
		for _, sc := range info.Scopes {
			if !seen[sc] {
				seen[sc] = true
				out = append(out, sc)
			}
		}
	}
	if !seen[userInfoEmailScope] {
		out = append(out, userInfoEmailScope)
	}
	return out
}

// ServicesFromScopes infers which Google Workspace services are covered by a set of OAuth scopes.
func ServicesFromScopes(scopes []string) []string {
	if len(scopes) == 0 {
		return []string{}
	}
	has := map[string]bool{}
	for _, raw := range scopes {
		for _, part := range strings.Fields(raw) {
			has[strings.TrimSpace(part)] = true
		}
	}
	out := make([]string, 0, len(AllServices))
	for _, info := range AllServices {
		matched := false
		for _, sc := range info.Scopes {
			if has[sc] {
				matched = true
				break
			}
		}
		if matched {
			out = append(out, info.ID)
		}
	}
	return out
}

func sameStringSlice(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ParseClientSecretJSON parses a downloaded Google Cloud OAuth client_secret_*.json
// payload (supporting "installed", "web", or flat {"client_id","client_secret"} shapes).
func ParseClientSecretJSON(raw string) (clientID, clientSecret, redirectURI string, err error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", "", errors.New("JSON content is empty")
	}
	type inner struct {
		ClientID     string   `json:"client_id"`
		ClientSecret string   `json:"client_secret"`
		RedirectURIs []string `json:"redirect_uris"`
	}
	var wrap struct {
		Installed    *inner `json:"installed"`
		Web          *inner `json:"web"`
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
		ClientIDCam  string `json:"clientId"`
		ClientSecCam string `json:"clientSecret"`
		RedirectURI  string `json:"redirectUri"`
	}
	if err := json.Unmarshal([]byte(raw), &wrap); err != nil {
		return "", "", "", fmt.Errorf("invalid Google OAuth JSON: %w", err)
	}
	var src *inner
	if wrap.Web != nil && strings.TrimSpace(wrap.Web.ClientID) != "" {
		src = wrap.Web
	} else if wrap.Installed != nil && strings.TrimSpace(wrap.Installed.ClientID) != "" {
		src = wrap.Installed
	}
	if src != nil {
		clientID = strings.TrimSpace(src.ClientID)
		clientSecret = strings.TrimSpace(src.ClientSecret)
		for _, u := range src.RedirectURIs {
			if strings.Contains(u, "/api/google-workspace/auth/callback") {
				redirectURI = strings.TrimSpace(u)
				break
			}
		}
	} else {
		clientID = strings.TrimSpace(wrap.ClientID)
		if clientID == "" {
			clientID = strings.TrimSpace(wrap.ClientIDCam)
		}
		clientSecret = strings.TrimSpace(wrap.ClientSecret)
		if clientSecret == "" {
			clientSecret = strings.TrimSpace(wrap.ClientSecCam)
		}
		redirectURI = strings.TrimSpace(wrap.RedirectURI)
	}
	if clientID == "" || clientSecret == "" {
		return "", "", "", errors.New("JSON must contain client_id and client_secret (from Google Cloud OAuth Client download)")
	}
	return clientID, clientSecret, redirectURI, nil
}

func isGcloudInstalled() bool {
	_, err := exec.LookPath("gcloud")
	return err == nil
}
