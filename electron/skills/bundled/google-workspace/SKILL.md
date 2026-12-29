---
name: google-workspace
description: Read, search, create, and manage Gmail, Google Drive, Google Docs, Google Sheets, and Google Calendar via Alma's built-in Google Workspace OAuth2 API, with automatic browser automation fallback when OAuth is not configured, plus local Office/PDF document extraction and generation workflows. Use whenever the user mentions Gmail, Google Drive, Google Docs, Google Sheets, Google Calendar, emails, spreadsheets, documents, schedules, or office files (PDF/DOCX/XLSX).
allowed-tools:
  - Bash
  - Read
  - Write
description-zh: "透過 OAuth2 API 或瀏覽器自動化備援，整合管理 Gmail、Google Drive、Docs、Sheets、Calendar 與 PDF/Office 文書工作流"
---

# Google Workspace & Personal Documents

This skill gives the personal assistant unified access to **Gmail**, **Google Drive**, **Google Docs**, **Google Sheets**, and **Google Calendar** through the local Alma server (`/api/google-workspace/*`), plus local document processing (`PDF`, `DOCX`, `XLSX`, `Markdown`).

## 1. Check connection & enabled services first

```bash
node scripts/gws.mjs status
```

Inspect `configured`, `connected`, `enabledServices`, `grantedServices`, `needsReauth`, and `redirectUri`:
- Only services listed in `enabledServices` & `grantedServices` are enabled via OAuth API (`gmail`, `drive`, `docs`, `sheets`, `calendar`). **Never enable or authorize services the user did not choose.**
- If `connected: true` and the target service is in `grantedServices`, use `scripts/gws.mjs` directly (fast, reliable, works on Linux headless VPS).
- If `connected: false` or the specific service is not enabled/authorized (or an operation requires a Google web surface not covered by REST API, such as Google Forms or Drive sharing settings):
  - **Fallback automatically** to the `google-drive` skill (`alma iab`) or `browser` skill (In-App Browser / Playwright), OR offer to enable just that service.

## 1b. Guided Installation / Alma-Assisted Setup

When the user clicks **Ask Alma to Set Up** in **Settings → Channels → Google** or asks you to install/configure Google Workspace:

1. **Confirm which services the user wants** (never connect all 5 by default!):
   - Available IDs: `gmail`, `drive`, `docs`, `sheets`, `calendar`.
   - Save only the chosen services:
     ```bash
     node scripts/gws.mjs services gmail,calendar
     ```
2. **Choose the easiest setup path with the user**:
   - **Option A — OAuth2 API (recommended for daily use & headless VPS)**:
     - Enable **only** the Google Cloud APIs matching the user's selected services:
       - `gmail` → `gmail.googleapis.com`
       - `drive` → `drive.googleapis.com`
       - `docs` → `docs.googleapis.com`
       - `sheets` → `sheets.googleapis.com`
       - `calendar` → `calendar-json.googleapis.com`
     - If `gcloudInstalled: true` and signed in, you can enable only those APIs with `gcloud services enable <apis>`. Otherwise use the browser tool (`alma iab` / Playwright) or clear step-by-step instructions to open Google Cloud Console → **APIs & Services → Library** and **Credentials → Create OAuth Client ID (Desktop app or Web application)** with the exact `redirectUri` from `status`.
     - Once the user downloads `client_secret_*.json` (often in `~/Downloads`), import it directly without manual copy-paste:
       ```bash
       node scripts/gws.mjs import-json ~/Downloads/client_secret_xxx.json
       ```
     - Trigger the OAuth flow scoped strictly to the selected services:
       ```bash
       node scripts/gws.mjs auth-start
       ```
       Open the returned `authUrl` in the browser (or give it to the user on headless VPS to approve and paste back the callback URL).
   - **Option B — Zero-OAuth Browser Mode**:
     - If the user prefers not to set up Google Cloud OAuth, open the desired service (`mail.google.com`, `drive.google.com`, `calendar.google.com`) in Alma's browser so they can sign in once, and automate directly.

## 2. Gmail Commands

```bash
node scripts/gws.mjs gmail list --q "is:unread" --max 10
node scripts/gws.mjs gmail get <messageId>
node scripts/gws.mjs gmail draft --to "alice@example.com" --subject "週報" --body "重點摘要..."
node scripts/gws.mjs gmail send --to "alice@example.com" --subject "週報" --body "重點摘要..."
node scripts/gws.mjs gmail labels <messageId> --add "STARRED" --remove "UNREAD"
```

> **Safety rule**: Before running `gmail send`, prefer creating a draft OR showing an interactive **A2UI approval card** (using `a2uiSurface` or an `a2ui` block) with editable To / Subject / Body fields and a **Confirm Send** button so the user can approve with one click.

## 3. Google Drive Commands

```bash
node scripts/gws.mjs drive list --q "name contains '報表'" --max 20
node scripts/gws.mjs drive list --folder <folderId>
node scripts/gws.mjs drive get <fileId>
node scripts/gws.mjs drive export <fileId> --out ./downloaded.txt [--mime text/csv]
node scripts/gws.mjs drive mkdir "2026 專案資料" [--parent <folderId>]
node scripts/gws.mjs drive upload ./report.md [--name "週報.md"] [--parent <folderId>]
```

## 4. Google Docs Commands

```bash
node scripts/gws.mjs docs get <documentId>
node scripts/gws.mjs docs create "會議紀錄 2026-12-28" --content "## 決議事項\n- ..."
node scripts/gws.mjs docs append <documentId> --text "\n- 新增追蹤項目\n"
```

## 5. Google Sheets Commands

```bash
node scripts/gws.mjs sheets get <spreadsheetId> [--range "Sheet1!A1:F50"]
node scripts/gws.mjs sheets create "個人開支表" --sheets "2026-12,彙總"
node scripts/gws.mjs sheets update <spreadsheetId> --range "Sheet1!A1:C2" --values '[["項目","金額","備註"],["VPS",12,"月費"]]'
node scripts/gws.mjs sheets append <spreadsheetId> --range "Sheet1!A1" --values '[["2026-12-28","咖啡",120]]'
```

## 6. Google Calendar Commands

```bash
node scripts/gws.mjs calendar list --min "2026-12-28T00:00:00+08:00" --max "2027-01-04T00:00:00+08:00"
node scripts/gws.mjs calendar create --summary "牙醫預約" --start "2026-12-29T14:00:00+08:00" --end "2026-12-29T15:00:00+08:00" --location "台北"
node scripts/gws.mjs calendar delete <eventId>
```

## 7. Local Office & PDF Document Workflows

Use `scripts/doc-tools.mjs` to inspect or produce local office files, then upload to Google Drive or email as needed:

```bash
node scripts/doc-tools.mjs read ./contract.docx
node scripts/doc-tools.mjs read ./budget.xlsx
node scripts/doc-tools.mjs read ./invoice.pdf
node scripts/doc-tools.mjs write-xlsx ./summary.xlsx --sheet "Summary" --json '[["項目","狀態"],["Phase 5","完成"]]'
```
