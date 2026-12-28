package a2ui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Component is one entry in an A2UI adjacency list.
// It accepts both standard A2UI wrapped form:
//   {"id": "t1", "component": {"Text": {"text": {"literalString": "Hi"}}}}
// and compact flat form:
//   {"id": "t1", "type": "Text", "props": {"text": "Hi"}}
type Component struct {
	ID        string         `json:"id"`
	Type      string         `json:"type"`
	Props     map[string]any `json:"props,omitempty"`
	Weight    float64        `json:"weight,omitempty"`
	Component map[string]any `json:"component,omitempty"`
}

// SurfaceState is the normalized live state of an A2UI surface after applying messages.
type SurfaceState struct {
	SurfaceID   string               `json:"surfaceId"`
	Title       string               `json:"title,omitempty"`
	Description string               `json:"description,omitempty"`
	RootID      string               `json:"root,omitempty"`
	Components  map[string]Component `json:"components"`
	Order       []string             `json:"order,omitempty"`
	DataModel   map[string]any       `json:"dataModel"`
	Deleted     bool                 `json:"deleted,omitempty"`
}

// UserAction is the standard A2UI client-to-agent action event.
type UserAction struct {
	Name              string         `json:"name"`
	SurfaceID         string         `json:"surfaceId"`
	SourceComponentID string         `json:"sourceComponentId,omitempty"`
	Timestamp         string         `json:"timestamp,omitempty"`
	Context           map[string]any `json:"context,omitempty"`
}

// NewSurfaceState initializes an empty surface state.
func NewSurfaceState(surfaceID string) *SurfaceState {
	if strings.TrimSpace(surfaceID) == "" {
		surfaceID = "main"
	}
	return &SurfaceState{
		SurfaceID:  surfaceID,
		Components: map[string]Component{},
		DataModel:  map[string]any{},
	}
}

// ParseAndApply parses A2UI input in any supported format:
//  1. A single compact surface object ({surfaceId, root, components, dataModel, ...})
//  2. A wrapper object ({title, description, messages: [...]})
//  3. A JSON array of A2UI messages ([{surfaceUpdate:...}, {dataModelUpdate:...}, {beginRendering:...}])
//  4. JSONL lines of A2UI messages.
func ParseAndApply(raw []byte) (*SurfaceState, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, errors.New("empty a2ui payload")
	}

	st := NewSurfaceState("main")

	// Try JSON array of messages first.
	if trimmed[0] == '[' {
		var msgs []map[string]any
		if err := json.Unmarshal(trimmed, &msgs); err != nil {
			return nil, err
		}
		for _, m := range msgs {
			st.applyMessage(m)
		}
		st.inferRoot()
		return st, nil
	}

	// Try single JSON object.
	var obj map[string]any
	if err := json.Unmarshal(trimmed, &obj); err == nil {
		st.applyObject(obj)
		st.inferRoot()
		return st, nil
	}

	// Fall back to JSONL (one JSON message per line).
	applied := 0
	for _, line := range strings.Split(string(trimmed), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !strings.HasPrefix(line, "{") {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(line), &m) == nil {
			st.applyObject(m)
			applied++
		}
	}
	if applied == 0 {
		return nil, errors.New("invalid a2ui JSON/JSONL payload")
	}
	st.inferRoot()
	return st, nil
}

func (st *SurfaceState) applyObject(obj map[string]any) {
	if t, ok := obj["title"].(string); ok && t != "" {
		st.Title = t
	}
	if d, ok := obj["description"].(string); ok && d != "" {
		st.Description = d
	}
	if sid, ok := obj["surfaceId"].(string); ok && sid != "" {
		st.SurfaceID = sid
	}
	if msgs, ok := obj["messages"].([]any); ok {
		for _, item := range msgs {
			if m, ok := item.(map[string]any); ok {
				st.applyMessage(m)
			}
		}
	}
	// Standard A2UI message envelope keys.
	if _, hasSU := obj["surfaceUpdate"]; hasSU {
		st.applyMessage(obj)
		return
	}
	if _, hasDM := obj["dataModelUpdate"]; hasDM {
		st.applyMessage(obj)
		return
	}
	if _, hasBR := obj["beginRendering"]; hasBR {
		st.applyMessage(obj)
		return
	}
	if _, hasDS := obj["deleteSurface"]; hasDS {
		st.applyMessage(obj)
		return
	}
	// Compact direct surface payload.
	if root, ok := obj["root"].(string); ok && root != "" {
		st.RootID = root
	}
	if comps, ok := obj["components"].([]any); ok {
		st.mergeComponents(comps)
	}
	if dm, ok := obj["dataModel"].(map[string]any); ok {
		for k, v := range dm {
			st.DataModel[k] = v
		}
	}
	if dm, ok := obj["data"].(map[string]any); ok {
		for k, v := range dm {
			st.DataModel[k] = v
		}
	}
}

func (st *SurfaceState) applyMessage(m map[string]any) {
	if su, ok := m["surfaceUpdate"].(map[string]any); ok {
		if sid, ok := su["surfaceId"].(string); ok && sid != "" {
			st.SurfaceID = sid
		}
		if comps, ok := su["components"].([]any); ok {
			st.mergeComponents(comps)
		}
	}
	if dm, ok := m["dataModelUpdate"].(map[string]any); ok {
		if sid, ok := dm["surfaceId"].(string); ok && sid != "" {
			st.SurfaceID = sid
		}
		pathStr, _ := dm["path"].(string)
		if contents, ok := dm["contents"].([]any); ok {
			val := decodeDataEntries(contents)
			setAtPath(st.DataModel, pathStr, val)
		} else if dataObj, ok := dm["data"].(map[string]any); ok {
			setAtPath(st.DataModel, pathStr, dataObj)
		} else if value, exists := dm["value"]; exists {
			setAtPath(st.DataModel, pathStr, value)
		}
	}
	if br, ok := m["beginRendering"].(map[string]any); ok {
		if sid, ok := br["surfaceId"].(string); ok && sid != "" {
			st.SurfaceID = sid
		}
		if root, ok := br["root"].(string); ok && root != "" {
			st.RootID = root
		}
	}
	if ds, ok := m["deleteSurface"].(map[string]any); ok {
		if sid, ok := ds["surfaceId"].(string); ok && (sid == "" || sid == st.SurfaceID) {
			st.Deleted = true
		}
	}
}

func (st *SurfaceState) mergeComponents(list []any) {
	for _, raw := range list {
		cm, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		id, _ := cm["id"].(string)
		if strings.TrimSpace(id) == "" {
			continue
		}
		comp := Component{ID: id}
		if w, ok := cm["weight"].(float64); ok {
			comp.Weight = w
		}
		if wrapped, ok := cm["component"].(map[string]any); ok && len(wrapped) > 0 {
			for k, v := range wrapped {
				comp.Type = k
				if pm, ok := v.(map[string]any); ok {
					comp.Props = pm
				} else {
					comp.Props = map[string]any{"value": v}
				}
				break
			}
		} else if typ, ok := cm["type"].(string); ok && typ != "" {
			comp.Type = typ
			if pm, ok := cm["props"].(map[string]any); ok {
				comp.Props = pm
			} else {
				props := map[string]any{}
				for k, v := range cm {
					if k == "id" || k == "type" || k == "weight" {
						continue
					}
					props[k] = v
				}
				comp.Props = props
			}
		}
		if comp.Type == "" {
			continue
		}
		if _, exists := st.Components[id]; !exists {
			st.Order = append(st.Order, id)
		}
		st.Components[id] = comp
	}
}

func (st *SurfaceState) inferRoot() {
	if st.RootID != "" {
		return
	}
	if _, ok := st.Components["root"]; ok {
		st.RootID = "root"
		return
	}
	if len(st.Order) > 0 {
		st.RootID = st.Order[0]
	}
}

func decodeDataEntries(entries []any) map[string]any {
	out := map[string]any{}
	for _, item := range entries {
		em, ok := item.(map[string]any)
		if !ok {
			continue
		}
		key, _ := em["key"].(string)
		if key == "" {
			continue
		}
		switch {
		case em["valueString"] != nil:
			out[key] = em["valueString"]
		case em["valueNumber"] != nil:
			out[key] = em["valueNumber"]
		case em["valueBoolean"] != nil:
			out[key] = em["valueBoolean"]
		case em["valueMap"] != nil:
			if sub, ok := em["valueMap"].([]any); ok {
				out[key] = decodeDataEntries(sub)
			} else {
				out[key] = em["valueMap"]
			}
		case em["valueArray"] != nil:
			out[key] = em["valueArray"]
		case em["value"] != nil:
			out[key] = em["value"]
		}
	}
	return out
}

func setAtPath(root map[string]any, pathStr string, val any) {
	trimmed := strings.Trim(strings.TrimSpace(pathStr), "/")
	if trimmed == "" {
		if m, ok := val.(map[string]any); ok {
			for k, v := range m {
				root[k] = v
			}
		}
		return
	}
	segs := strings.Split(trimmed, "/")
	cur := root
	for i := 0; i < len(segs)-1; i++ {
		seg := segs[i]
		next, ok := cur[seg].(map[string]any)
		if !ok {
			next = map[string]any{}
			cur[seg] = next
		}
		cur = next
	}
	cur[segs[len(segs)-1]] = val
}

// FormatActionPrompt converts a client UserAction into a structured prompt sent back
// to the active thread / Bot Room / DM so the Bot (LLM or Pi Agent) handles the interaction.
func FormatActionPrompt(a UserAction) string {
	if a.Timestamp == "" {
		a.Timestamp = time.Now().UTC().Format(time.RFC3339)
	}
	payload := map[string]any{
		"userAction": a,
	}
	b, _ := json.Marshal(payload)
	return fmt.Sprintf("[A2UI Action: %s]\n```json\n%s\n```", a.Name, string(b))
}
