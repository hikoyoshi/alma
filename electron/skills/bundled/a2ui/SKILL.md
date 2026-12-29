---
name: a2ui
description: Proactively render live, interactive declarative cards, editable forms, checklists, todo planners, multi-tab tables, surveys/pickers, KPI dashboards, and approval/confirmation dialogs directly inside chat and Bot Rooms with two-way button callbacks. Trigger AUTOMATICALLY from natural language — even when the user never mentions "A2UI" — whenever the user asks to create a form, checklist, weekly/daily planner, dashboard, interactive table, selection/voting card, or asks to draft/confirm an action (such as sending Gmail, creating a Calendar event, or approving a plan).
description-zh: "依據自然語言自動判斷並即時渲染互動式卡片、表單、待辦清單、規劃表、確認對話（如寄信／建行程前確認）、多頁籤表格與儀表板，支援雙向按鈕回呼，無須使用者刻意提及 A2UI"
---

# A2UI Live Interactive UI (Automatic)

Alma natively renders **A2UI** declarative UI surfaces across Desktop, Browser Web UI, and Mobile. **Proactively use A2UI automatically** whenever natural language calls for interactive controls (forms, checklists, planners, confirmation cards, dashboards, tabbed tables) — users should never have to say "use A2UI". Keep plain Q&A and prose explanations as regular Markdown.

## Two ways to emit an A2UI surface

1. **Standard LLM Chats & Bots** — call the built-in `a2uiSurface` tool directly (always available).
2. **`pi` Agent Bots, ACP Agents, or Markdown replies** — emit a fenced ` ```a2ui ` code block containing JSON or A2UI JSONL messages (`surfaceUpdate`, `dataModelUpdate`, `beginRendering`).

## Supported Components

- **Layout**: `Card`, `Column`, `Row`, `List`, `Tabs`, `Divider`
- **Display**: `Text` (`usageHint`: `h1`..`h4`, `body`, `caption`), `Badge` (`tone`: `primary`/`success`/`warning`/`destructive`), `Metric` (`label`, `value`, `delta`), `KeyValue` (`items`), `Progress` (`label`, `value` 0–100), `Table` (`columns`, `rows`), `Image`
- **Two-way Interactive Inputs** (bind to `dataModel` with JSON Pointer paths like `{"path": "/draft/subject"}`):
  - `TextField`, `TextArea`
  - `CheckBox` / `Switch`
  - `ChoicePicker` / `Select`
  - `DateTimeInput`, `Slider`
  - `Button` (`variant`: `primary`/`secondary`/`outline`/`destructive`, `action: { name, context }`)

## Quality Rules
- Always pre-fill complete, usable draft content inside `dataModel` (never leave fields empty when the user asked you to draft an email/plan).
- Ensure `root` matches an `id` in `components`, bind every interactive input to a `/path` in `dataModel`, and keep `Button` `action.context` aligned with those paths (or omit `context` to submit the entire `dataModel`).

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
