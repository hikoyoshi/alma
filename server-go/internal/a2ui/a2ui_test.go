package a2ui

import (
	"strings"
	"testing"
)

func TestParseStandardA2UIJSONL(t *testing.T) {
	jsonl := strings.Join([]string{
		`{"surfaceUpdate":{"surfaceId":"email-approval","components":[{"id":"root","component":{"Card":{"child":"col"}}},{"id":"col","component":{"Column":{"children":{"explicitList":["title","subj","btn"]}}}},{"id":"title","component":{"Text":{"usageHint":"h3","text":{"literalString":"確認寄出 Gmail"}}}},{"id":"subj","component":{"TextField":{"label":{"literalString":"主旨"},"text":{"path":"/draft/subject"}}}},{"id":"btn","component":{"Button":{"primary":true,"label":{"literalString":"確認寄出"},"action":{"name":"send_gmail","context":[{"key":"subject","value":{"path":"/draft/subject"}}]}}}}]}}`,
		`{"dataModelUpdate":{"surfaceId":"email-approval","path":"/draft","contents":[{"key":"subject","valueString":"週報摘要"}]}}`,
		`{"beginRendering":{"surfaceId":"email-approval","root":"root"}}`,
	}, "\n")

	st, doc, err := BuildDocument([]byte(jsonl), true)
	if err != nil {
		t.Fatal(err)
	}
	if st.SurfaceID != "email-approval" || st.RootID != "root" {
		t.Fatalf("unexpected surface metadata: %+v", st)
	}
	if len(st.Components) != 5 {
		t.Fatalf("expected 5 components, got %d", len(st.Components))
	}
	draft, ok := st.DataModel["draft"].(map[string]any)
	if !ok || draft["subject"] != "週報摘要" {
		t.Fatalf("unexpected dataModel: %+v", st.DataModel)
	}
	if !strings.Contains(doc, "a2ui-root") || !strings.Contains(doc, "a2ui-action") {
		t.Fatalf("rendered document missing A2UI runtime markers")
	}
}

func TestParseCompactSurfaceAndFormatAction(t *testing.T) {
	compact := `{
		"surfaceId": "todo-card",
		"title": "今日待辦",
		"root": "root",
		"components": [
			{"id": "root", "type": "Column", "children": ["t1", "b1"]},
			{"id": "t1", "type": "Text", "text": "完成 Phase 6"},
			{"id": "b1", "type": "Button", "variant": "primary", "label": "標記完成", "action": {"name": "complete_todo"}}
		],
		"dataModel": {"done": false}
	}`
	st, err := ParseAndApply([]byte(compact))
	if err != nil {
		t.Fatal(err)
	}
	if st.Title != "今日待辦" || st.RootID != "root" || len(st.Components) != 3 {
		t.Fatalf("unexpected compact surface: %+v", st)
	}

	prompt := FormatActionPrompt(UserAction{
		Name:      "complete_todo",
		SurfaceID: "todo-card",
		Context:   map[string]any{"done": true},
	})
	if !strings.Contains(prompt, "[A2UI Action: complete_todo]") || !strings.Contains(prompt, `"done":true`) {
		t.Fatalf("unexpected action prompt: %s", prompt)
	}
}
