---
name: a2ui
description: Render live, interactive A2UI (Agent-to-UI) declarative cards, approval forms, checklists, tables, and dashboards directly inside chat and Bot Rooms with two-way userAction callbacks. Use whenever the user benefits from interactive buttons, editable approval forms (e.g. confirm sending Gmail, creating a Calendar event), live status dashboards, or structured checklists.
description-zh: "在聊天室與 Bot Room 中即時顯示互動式 A2UI 卡片、確認表單（如寄信／建行程確認）、待辦清單與儀表板，並支援雙向 userAction 回呼"
---

# A2UI Live Interactive UI

Alma natively renders **A2UI** declarative UI surfaces across Desktop, Browser Web UI, and Mobile.

## Two ways to emit an A2UI surface

1. **Standard LLM Bots** — call the built-in `a2uiSurface` tool directly.
2. **`pi` Agent Bots or Markdown replies** — emit a fenced ` ```a2ui ` code block containing JSON or A2UI JSONL messages (`surfaceUpdate`, `dataModelUpdate`, `beginRendering`).

## Supported Components

- **Layout**: `Card`, `Column`, `Row`, `List`, `Tabs`, `Divider`
- **Display**: `Text` (`usageHint`: `h1`..`h4`, `body`, `caption`), `Badge` (`tone`: `primary`/`success`/`warning`/`destructive`), `Metric` (`label`, `value`, `delta`), `KeyValue` (`items`), `Progress` (`label`, `value` 0–100), `Table` (`columns`, `rows`), `Image`
- **Two-way Interactive Inputs** (bind to `dataModel` with JSON Pointer paths like `{"path": "/draft/subject"}`):
  - `TextField`, `TextArea`
  - `CheckBox` / `Switch`
  - `ChoicePicker` / `Select`
  - `DateTimeInput`, `Slider`
  - `Button` (`variant`: `primary`/`secondary`/`outline`/`destructive`, `action: { name, context }`)

## Example: Gmail Send Approval Card (two-way interactive)

```a2ui
{
  "surfaceId": "gmail-confirm",
  "title": "寄信前確認",
  "root": "root",
  "dataModel": {
    "draft": {
      "to": "alice@example.com",
      "subject": "本週進度摘要",
      "body": "Hi Alice，\n\n以下是本週完成項目..."
    }
  },
  "components": [
    { "id": "root", "type": "Card", "children": ["h", "to", "subj", "body", "actions"] },
    { "id": "h", "type": "Text", "usageHint": "h3", "text": "確認寄出 Gmail" },
    { "id": "to", "type": "TextField", "label": "收件人", "text": { "path": "/draft/to" } },
    { "id": "subj", "type": "TextField", "label": "主旨", "text": { "path": "/draft/subject" } },
    { "id": "body", "type": "TextArea", "label": "內容", "rows": 5, "text": { "path": "/draft/body" } },
    { "id": "actions", "type": "Row", "children": ["sendBtn", "draftBtn", "cancelBtn"] },
    {
      "id": "sendBtn",
      "type": "Button",
      "variant": "primary",
      "label": "確認寄出",
      "action": {
        "name": "confirm_send_gmail",
        "context": {
          "to": { "path": "/draft/to" },
          "subject": { "path": "/draft/subject" },
          "body": { "path": "/draft/body" }
        }
      }
    },
    { "id": "draftBtn", "type": "Button", "variant": "outline", "label": "存為草稿", "action": { "name": "save_gmail_draft" } },
    { "id": "cancelBtn", "type": "Button", "variant": "destructive", "label": "取消", "action": { "name": "cancel_gmail" } }
  ]
}
```

## Handling Incoming `[A2UI Action: ...]` Replies

When the user edits fields and clicks a button, Alma sends a structured follow-up message:

```text
[A2UI Action: confirm_send_gmail]
{"userAction":{"name":"confirm_send_gmail","surfaceId":"gmail-confirm","context":{"to":"...","subject":"...","body":"..."}}}
```

Read `userAction.name` and `userAction.context` (which already contains the user's edited values), execute the requested action (e.g., `gws.mjs gmail send`), and confirm the result concisely.
