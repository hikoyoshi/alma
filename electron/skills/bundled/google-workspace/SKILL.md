---
name: google-workspace
description: Read, search, create, and manage personal Google services — Gmail, Google Drive, Google Docs, Google Sheets, and Google Calendar — using either Zero-Setup Browser Sign-in mode or Free Personal @gmail.com OAuth2 API, plus local Office/PDF document extraction and generation workflows. Use whenever the user mentions Gmail, Google Drive, Google Docs, Google Sheets, Google Calendar, emails, spreadsheets, documents, schedules, or office files (PDF/DOCX/XLSX).
allowed-tools:
  - Bash
  - Read
  - Write
description-zh: "連結個人 Google 服務（Gmail、Drive、Docs、Sheets、Calendar），支援免設定瀏覽器登入與免費個人帳號 OAuth API 雙模式，以及 PDF/Office 文書工作流"
---

# Personal Google Services & Documents

This skill gives the personal assistant unified access to **personal Google services** (**Gmail**, **Google Drive**, **Google Docs**, **Google Sheets**, and **Google Calendar**) — works with any **free personal `@gmail.com` account** (no paid enterprise Google Workspace subscription required) — plus local document processing (`PDF`, `DOCX`, `XLSX`, `Markdown`).

## 1. Check connection mode & enabled services first

Run `scripts/gws.mjs` **relative to this skill's directory** (not the user's project workspace). It automatically discovers Alma's live local port via `ALMA_API_URL`, `ALMA_PORT`, `server-runtime.json`, or loopback scan:

```bash
node <skill-dir>/scripts/gws.mjs status
```

Inspect `authMode` (`"browser"` or `"oauth"`), `browserSignedIn`, `configured`, `connected`, `enabledServices`, `grantedServices`, `needsReauth`, and `redirectUri`:
- **Strict per-service rule**: Only use services listed in `enabledServices` (`gmail`, `drive`, `docs`, `sheets`, `calendar`). **Never enable, authorize, or access services the user did not choose.**
- **Mode 1 — Zero-Setup Browser Sign-in (`authMode: "browser"` or OAuth not connected)**:
  - Use the `google-drive` skill (`alma iab` + `drive.js`) to browse, search (by filename or inside text/PDFs), and export Google Docs (`.md`/`.docx`) or Google Sheets (`.xlsx`/`.csv`) directly with the signed-in personal browser session.
  - Use the `browser` skill (`alma iab`) to view/interact with `mail.google.com`, `calendar.google.com`, `docs.google.com`, or `drive.google.com`.
  - **Honest editing note for Google Docs / Google Sheets**: Because Docs & Sheets render on HTML canvas, browser automation can do light cell/text edits (e.g. via the Sheets Name Box + keyboard input) or download → edit locally → re-upload, whereas **heavy/precise online Docs & Sheets editing** is much faster and more reliable via **Mode 2 (Personal OAuth API)**.
- **Mode 2 — Free Personal `@gmail.com` OAuth2 API (`connected: true` and service in `grantedServices`)**:
  - Use `scripts/gws.mjs` directly for fast, reliable full read/write access (Gmail, Drive, Docs, Sheets, Calendar) on both Desktop and Linux headless VPS.

## 1b. Guided Installation / Alma-Assisted Setup (Personal `@gmail.com`)

When the user clicks **Ask Alma to Set Up** in **Settings → Channels → Google** or asks you to configure personal Google services:

1. **Confirm which services the user wants** (never connect all 5 by default!):
   - Available IDs: `gmail`, `drive`, `docs`, `sheets`, `calendar`.
   - Save only the chosen services:
     ```bash
     node scripts/gws.mjs services gmail,drive
     ```
2. **Respect the user's chosen mode (both work with free personal `@gmail.com`)**:
   - **Mode 1 — Zero-Setup Browser Sign-in (`node scripts/gws.mjs mode browser`)**:
     - No Google Cloud Console required. Guide the user to click **Sign in with Personal Google Account** in **Settings → Channels → Google** (or open `https://drive.google.com/drive/my-drive` in `alma iab` so they sign in once), then verify with `alma iab`.
   - **Mode 2 — Free Personal `@gmail.com` OAuth2 API (`node scripts/gws.mjs mode oauth`)**:
     - **CRITICAL for personal `@gmail.com` accounts (NOT enterprise Google Workspace)**:
       - Free Google Cloud Console project (no credit card or paid Workspace required).
       - On **OAuth consent screen**, ALWAYS choose **External** (NEVER **Internal**, which is restricted to paid Workspace organizations).
       - Add the user's own `@gmail.com` address under **Test users** (allows immediate personal use without Google app verification).
     - Enable **only** the Google Cloud APIs matching the user's selected services:
       - `gmail` → `gmail.googleapis.com`
       - `drive` → `drive.googleapis.com`
       - `docs` → `docs.googleapis.com`
       - `sheets` → `sheets.googleapis.com`
       - `calendar` → `calendar-json.googleapis.com`
     - Create an OAuth Client ID (Desktop app or Web application with the exact `redirectUri` from `status`), download `client_secret_*.json`, and import it directly:
       ```bash
       node scripts/gws.mjs import-json ~/Downloads/client_secret_xxx.json
       node scripts/gws.mjs auth-start
       ```
       Open the returned `authUrl` in the browser (or give it to the user on headless VPS to approve and paste back the callback URL).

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
