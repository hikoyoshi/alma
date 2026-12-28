package googleworkspace

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
)

// APIError wraps a non-2xx Google REST API response.
type APIError struct {
	Status int
	Body   string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("google api error (%d): %s", e.Status, e.Body)
}

func (s *Service) doJSON(ctx context.Context, method, rawURL string, reqBody any, out any) error {
	tok, err := s.AccessToken(ctx)
	if err != nil {
		return err
	}
	var reader io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		return &APIError{Status: resp.StatusCode, Body: strings.TrimSpace(string(body))}
	}
	if out != nil && len(body) > 0 {
		if err := json.Unmarshal(body, out); err != nil {
			return err
		}
	}
	return nil
}

// ─── Gmail ────────────────────────────────────────────────────────────────────

type GmailMessageSummary struct {
	ID       string   `json:"id"`
	ThreadID string   `json:"threadId"`
	Subject  string   `json:"subject"`
	From     string   `json:"from"`
	To       string   `json:"to"`
	Date     string   `json:"date"`
	Snippet  string   `json:"snippet"`
	LabelIDs []string `json:"labelIds,omitempty"`
}

type GmailAttachment struct {
	Filename     string `json:"filename"`
	MimeType     string `json:"mimeType"`
	Size         int64  `json:"size"`
	AttachmentID string `json:"attachmentId,omitempty"`
}

type GmailMessageDetail struct {
	GmailMessageSummary
	BodyText    string            `json:"bodyText,omitempty"`
	BodyHTML    string            `json:"bodyHtml,omitempty"`
	Attachments []GmailAttachment `json:"attachments,omitempty"`
}

type GmailComposeInput struct {
	To       string `json:"to"`
	Cc       string `json:"cc,omitempty"`
	Bcc      string `json:"bcc,omitempty"`
	Subject  string `json:"subject"`
	Body     string `json:"body"`
	ThreadID string `json:"threadId,omitempty"`
}

type gmailPart struct {
	PartID   string `json:"partId"`
	MimeType string `json:"mimeType"`
	Filename string `json:"filename"`
	Headers  []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"headers"`
	Body struct {
		AttachmentID string `json:"attachmentId"`
		Size         int64  `json:"size"`
		Data         string `json:"data"`
	} `json:"body"`
	Parts []gmailPart `json:"parts"`
}

type gmailRawMessage struct {
	ID       string    `json:"id"`
	ThreadID string    `json:"threadId"`
	LabelIDs []string  `json:"labelIds"`
	Snippet  string    `json:"snippet"`
	Payload  gmailPart `json:"payload"`
}

func headerVal(p gmailPart, name string) string {
	for _, h := range p.Headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value
		}
	}
	return ""
}

func decodeBase64URL(s string) string {
	if s == "" {
		return ""
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
	if err != nil {
		b, err = base64.URLEncoding.DecodeString(s)
		if err != nil {
			return ""
		}
	}
	return string(b)
}

func extractGmailParts(p gmailPart, textOut, htmlOut *string, atts *[]GmailAttachment) {
	if p.Filename != "" {
		*atts = append(*atts, GmailAttachment{
			Filename:     p.Filename,
			MimeType:     p.MimeType,
			Size:         p.Body.Size,
			AttachmentID: p.Body.AttachmentID,
		})
	}
	switch strings.ToLower(p.MimeType) {
	case "text/plain":
		if *textOut == "" && p.Body.Data != "" {
			*textOut = decodeBase64URL(p.Body.Data)
		}
	case "text/html":
		if *htmlOut == "" && p.Body.Data != "" {
			*htmlOut = decodeBase64URL(p.Body.Data)
		}
	}
	for _, sub := range p.Parts {
		extractGmailParts(sub, textOut, htmlOut, atts)
	}
}

func (s *Service) GmailListMessages(ctx context.Context, query string, labelIDs []string, maxResults int) ([]GmailMessageSummary, error) {
	if maxResults <= 0 || maxResults > 50 {
		maxResults = 15
	}
	q := url.Values{}
	q.Set("maxResults", strconv.Itoa(maxResults))
	if strings.TrimSpace(query) != "" {
		q.Set("q", strings.TrimSpace(query))
	}
	for _, l := range labelIDs {
		if t := strings.TrimSpace(l); t != "" {
			q.Add("labelIds", t)
		}
	}
	var list struct {
		Messages []struct {
			ID       string `json:"id"`
			ThreadID string `json:"threadId"`
		} `json:"messages"`
	}
	if err := s.doJSON(ctx, http.MethodGet, s.gmailBase()+"/users/me/messages?"+q.Encode(), nil, &list); err != nil {
		return nil, err
	}
	out := make([]GmailMessageSummary, 0, len(list.Messages))
	for _, m := range list.Messages {
		var raw gmailRawMessage
		metaURL := s.gmailBase() + "/users/me/messages/" + url.PathEscape(m.ID) +
			"?format=metadata&metadataHeaders=Subject&metadataHeaders=From&metadataHeaders=To&metadataHeaders=Date"
		if err := s.doJSON(ctx, http.MethodGet, metaURL, nil, &raw); err != nil {
			continue
		}
		out = append(out, GmailMessageSummary{
			ID:       raw.ID,
			ThreadID: raw.ThreadID,
			Subject:  headerVal(raw.Payload, "Subject"),
			From:     headerVal(raw.Payload, "From"),
			To:       headerVal(raw.Payload, "To"),
			Date:     headerVal(raw.Payload, "Date"),
			Snippet:  raw.Snippet,
			LabelIDs: raw.LabelIDs,
		})
	}
	return out, nil
}

func (s *Service) GmailGetMessage(ctx context.Context, id string) (GmailMessageDetail, error) {
	var raw gmailRawMessage
	u := s.gmailBase() + "/users/me/messages/" + url.PathEscape(id) + "?format=full"
	if err := s.doJSON(ctx, http.MethodGet, u, nil, &raw); err != nil {
		return GmailMessageDetail{}, err
	}
	var textBody, htmlBody string
	var atts []GmailAttachment
	extractGmailParts(raw.Payload, &textBody, &htmlBody, &atts)
	if textBody == "" && htmlBody == "" && raw.Payload.Body.Data != "" {
		textBody = decodeBase64URL(raw.Payload.Body.Data)
	}
	return GmailMessageDetail{
		GmailMessageSummary: GmailMessageSummary{
			ID:       raw.ID,
			ThreadID: raw.ThreadID,
			Subject:  headerVal(raw.Payload, "Subject"),
			From:     headerVal(raw.Payload, "From"),
			To:       headerVal(raw.Payload, "To"),
			Date:     headerVal(raw.Payload, "Date"),
			Snippet:  raw.Snippet,
			LabelIDs: raw.LabelIDs,
		},
		BodyText:    textBody,
		BodyHTML:    htmlBody,
		Attachments: atts,
	}, nil
}

func buildRFC2822Base64URL(in GmailComposeInput) string {
	var b strings.Builder
	b.WriteString("To: " + strings.TrimSpace(in.To) + "\r\n")
	if strings.TrimSpace(in.Cc) != "" {
		b.WriteString("Cc: " + strings.TrimSpace(in.Cc) + "\r\n")
	}
	if strings.TrimSpace(in.Bcc) != "" {
		b.WriteString("Bcc: " + strings.TrimSpace(in.Bcc) + "\r\n")
	}
	b.WriteString("Subject: " + mime.BEncoding.Encode("utf-8", in.Subject) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=\"UTF-8\"\r\n")
	b.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
	b.WriteString(base64.StdEncoding.EncodeToString([]byte(in.Body)))
	return base64.RawURLEncoding.EncodeToString([]byte(b.String()))
}

func (s *Service) GmailCreateDraft(ctx context.Context, in GmailComposeInput) (map[string]any, error) {
	if strings.TrimSpace(in.To) == "" {
		return nil, errors.New("recipient 'to' is required")
	}
	msg := map[string]any{"raw": buildRFC2822Base64URL(in)}
	if strings.TrimSpace(in.ThreadID) != "" {
		msg["threadId"] = strings.TrimSpace(in.ThreadID)
	}
	var out map[string]any
	err := s.doJSON(ctx, http.MethodPost, s.gmailBase()+"/users/me/drafts", map[string]any{"message": msg}, &out)
	return out, err
}

func (s *Service) GmailSendMessage(ctx context.Context, in GmailComposeInput) (map[string]any, error) {
	if strings.TrimSpace(in.To) == "" {
		return nil, errors.New("recipient 'to' is required")
	}
	msg := map[string]any{"raw": buildRFC2822Base64URL(in)}
	if strings.TrimSpace(in.ThreadID) != "" {
		msg["threadId"] = strings.TrimSpace(in.ThreadID)
	}
	var out map[string]any
	err := s.doJSON(ctx, http.MethodPost, s.gmailBase()+"/users/me/messages/send", msg, &out)
	return out, err
}

func (s *Service) GmailModifyLabels(ctx context.Context, id string, addIDs, removeIDs []string) (map[string]any, error) {
	body := map[string]any{
		"addLabelIds":    addIDs,
		"removeLabelIds": removeIDs,
	}
	var out map[string]any
	u := s.gmailBase() + "/users/me/messages/" + url.PathEscape(id) + "/modify"
	err := s.doJSON(ctx, http.MethodPost, u, body, &out)
	return out, err
}

// ─── Google Drive ─────────────────────────────────────────────────────────────

func (s *Service) DriveListFiles(ctx context.Context, qStr, folderID string, pageSize int, pageToken string) (map[string]any, error) {
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 25
	}
	var parts []string
	parts = append(parts, "trashed = false")
	if strings.TrimSpace(folderID) != "" {
		safe := strings.ReplaceAll(strings.TrimSpace(folderID), "'", "\\'")
		parts = append(parts, "'"+safe+"' in parents")
	}
	if strings.TrimSpace(qStr) != "" {
		parts = append(parts, "("+strings.TrimSpace(qStr)+")")
	}
	q := url.Values{}
	q.Set("q", strings.Join(parts, " and "))
	q.Set("pageSize", strconv.Itoa(pageSize))
	q.Set("orderBy", "folder,modifiedTime desc")
	q.Set("fields", "nextPageToken,files(id,name,mimeType,size,modifiedTime,parents,webViewLink)")
	q.Set("supportsAllDrives", "true")
	q.Set("includeItemsFromAllDrives", "true")
	if strings.TrimSpace(pageToken) != "" {
		q.Set("pageToken", strings.TrimSpace(pageToken))
	}
	var out map[string]any
	err := s.doJSON(ctx, http.MethodGet, s.driveBase()+"/files?"+q.Encode(), nil, &out)
	return out, err
}

func (s *Service) DriveGetFile(ctx context.Context, id string) (map[string]any, error) {
	u := s.driveBase() + "/files/" + url.PathEscape(id) + "?fields=id,name,mimeType,size,modifiedTime,parents,webViewLink,owners&supportsAllDrives=true"
	var out map[string]any
	err := s.doJSON(ctx, http.MethodGet, u, nil, &out)
	return out, err
}

func (s *Service) DriveDownloadOrExport(ctx context.Context, id, exportMime string) ([]byte, string, string, error) {
	meta, err := s.DriveGetFile(ctx, id)
	if err != nil {
		return nil, "", "", err
	}
	name, _ := meta["name"].(string)
	mimeType, _ := meta["mimeType"].(string)

	var targetURL string
	var contentType string
	if strings.HasPrefix(mimeType, "application/vnd.google-apps.") {
		em := strings.TrimSpace(exportMime)
		if em == "" {
			switch mimeType {
			case "application/vnd.google-apps.document":
				em = "text/plain"
			case "application/vnd.google-apps.spreadsheet":
				em = "text/csv"
			case "application/vnd.google-apps.presentation":
				em = "text/plain"
			default:
				em = "application/pdf"
			}
		}
		targetURL = s.driveBase() + "/files/" + url.PathEscape(id) + "/export?mimeType=" + url.QueryEscape(em)
		contentType = em
	} else {
		targetURL = s.driveBase() + "/files/" + url.PathEscape(id) + "?alt=media&supportsAllDrives=true"
		contentType = mimeType
	}

	tok, err := s.AccessToken(ctx)
	if err != nil {
		return nil, "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, "", "", err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := s.httpClient().Do(req)
	if err != nil {
		return nil, "", "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, "", "", err
	}
	if resp.StatusCode >= 400 {
		return nil, "", "", &APIError{Status: resp.StatusCode, Body: strings.TrimSpace(string(data))}
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		contentType = ct
	}
	return data, contentType, name, nil
}

func (s *Service) DriveCreateFolder(ctx context.Context, name, parentID string) (map[string]any, error) {
	if strings.TrimSpace(name) == "" {
		return nil, errors.New("folder name is required")
	}
	body := map[string]any{
		"name":     strings.TrimSpace(name),
		"mimeType": "application/vnd.google-apps.folder",
	}
	if strings.TrimSpace(parentID) != "" {
		body["parents"] = []string{strings.TrimSpace(parentID)}
	}
	var out map[string]any
	u := s.driveBase() + "/files?fields=id,name,mimeType,webViewLink&supportsAllDrives=true"
	err := s.doJSON(ctx, http.MethodPost, u, body, &out)
	return out, err
}

func (s *Service) DriveUploadFile(ctx context.Context, name, mimeType, parentID string, content []byte) (map[string]any, error) {
	if strings.TrimSpace(name) == "" {
		return nil, errors.New("file name is required")
	}
	if strings.TrimSpace(mimeType) == "" {
		mimeType = "text/plain; charset=utf-8"
	}
	meta := map[string]any{"name": strings.TrimSpace(name)}
	if strings.TrimSpace(parentID) != "" {
		meta["parents"] = []string{strings.TrimSpace(parentID)}
	}
	metaJSON, err := json.Marshal(meta)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	h1 := make(textproto.MIMEHeader)
	h1.Set("Content-Type", "application/json; charset=UTF-8")
	p1, err := mw.CreatePart(h1)
	if err != nil {
		return nil, err
	}
	_, _ = p1.Write(metaJSON)

	h2 := make(textproto.MIMEHeader)
	h2.Set("Content-Type", mimeType)
	p2, err := mw.CreatePart(h2)
	if err != nil {
		return nil, err
	}
	_, _ = p2.Write(content)
	_ = mw.Close()

	tok, err := s.AccessToken(ctx)
	if err != nil {
		return nil, err
	}
	u := s.driveUpBase() + "/files?uploadType=multipart&fields=id,name,mimeType,size,webViewLink&supportsAllDrives=true"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, &buf)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "multipart/related; boundary="+mw.Boundary())
	resp, err := s.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 400 {
		return nil, &APIError{Status: resp.StatusCode, Body: strings.TrimSpace(string(body))}
	}
	var out map[string]any
	_ = json.Unmarshal(body, &out)
	return out, nil
}

// ─── Google Docs ──────────────────────────────────────────────────────────────

type DocContent struct {
	DocumentID string `json:"documentId"`
	Title      string `json:"title"`
	RevisionID string `json:"revisionId,omitempty"`
	Text       string `json:"text"`
	EndIndex   int    `json:"endIndex"`
}

func extractDocText(raw map[string]any) (string, int) {
	body, _ := raw["body"].(map[string]any)
	content, _ := body["content"].([]any)
	var b strings.Builder
	endIdx := 1
	for _, elem := range content {
		em, _ := elem.(map[string]any)
		if ei, ok := em["endIndex"].(float64); ok && int(ei) > endIdx {
			endIdx = int(ei)
		}
		if para, ok := em["paragraph"].(map[string]any); ok {
			elems, _ := para["elements"].([]any)
			for _, pe := range elems {
				pem, _ := pe.(map[string]any)
				if tr, ok := pem["textRun"].(map[string]any); ok {
					if c, ok := tr["content"].(string); ok {
						b.WriteString(c)
					}
				}
			}
		} else if tbl, ok := em["table"].(map[string]any); ok {
			rows, _ := tbl["tableRows"].([]any)
			for _, row := range rows {
				rm, _ := row.(map[string]any)
				cells, _ := rm["tableCells"].([]any)
				var cols []string
				for _, cell := range cells {
					cm, _ := cell.(map[string]any)
					var cb strings.Builder
					for _, ce := range toSlice(cm["content"]) {
						cem, _ := ce.(map[string]any)
						if para, ok := cem["paragraph"].(map[string]any); ok {
							for _, pe := range toSlice(para["elements"]) {
								pem, _ := pe.(map[string]any)
								if tr, ok := pem["textRun"].(map[string]any); ok {
									if c, ok := tr["content"].(string); ok {
										cb.WriteString(strings.TrimSpace(c))
									}
								}
							}
						}
					}
					cols = append(cols, cb.String())
				}
				b.WriteString(strings.Join(cols, "\t") + "\n")
			}
		}
	}
	return b.String(), endIdx
}

func toSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

func (s *Service) DocsGet(ctx context.Context, id string) (DocContent, error) {
	var raw map[string]any
	if err := s.doJSON(ctx, http.MethodGet, s.docsBase()+"/documents/"+url.PathEscape(id), nil, &raw); err != nil {
		return DocContent{}, err
	}
	text, endIdx := extractDocText(raw)
	docID, _ := raw["documentId"].(string)
	title, _ := raw["title"].(string)
	rev, _ := raw["revisionId"].(string)
	return DocContent{
		DocumentID: docID,
		Title:      title,
		RevisionID: rev,
		Text:       text,
		EndIndex:   endIdx,
	}, nil
}

func (s *Service) DocsCreate(ctx context.Context, title, content string) (DocContent, error) {
	if strings.TrimSpace(title) == "" {
		return DocContent{}, errors.New("document title is required")
	}
	var raw map[string]any
	if err := s.doJSON(ctx, http.MethodPost, s.docsBase()+"/documents", map[string]any{"title": strings.TrimSpace(title)}, &raw); err != nil {
		return DocContent{}, err
	}
	docID, _ := raw["documentId"].(string)
	if content != "" && docID != "" {
		if err := s.DocsAppend(ctx, docID, content); err != nil {
			return DocContent{}, err
		}
	}
	return DocContent{DocumentID: docID, Title: strings.TrimSpace(title), Text: content}, nil
}

func (s *Service) DocsAppend(ctx context.Context, id, text string) error {
	if text == "" {
		return errors.New("text is required")
	}
	doc, err := s.DocsGet(ctx, id)
	if err != nil {
		return err
	}
	insertAt := doc.EndIndex - 1
	if insertAt < 1 {
		insertAt = 1
	}
	req := map[string]any{
		"requests": []map[string]any{
			{
				"insertText": map[string]any{
					"location": map[string]any{"index": insertAt},
					"text":     text,
				},
			},
		},
	}
	return s.doJSON(ctx, http.MethodPost, s.docsBase()+"/documents/"+url.PathEscape(id)+":batchUpdate", req, nil)
}

// ─── Google Sheets ────────────────────────────────────────────────────────────

func (s *Service) SheetsGet(ctx context.Context, id, rng string) (map[string]any, error) {
	var meta map[string]any
	u := s.sheetsBase() + "/spreadsheets/" + url.PathEscape(id) + "?fields=spreadsheetId,properties.title,sheets.properties"
	if err := s.doJSON(ctx, http.MethodGet, u, nil, &meta); err != nil {
		return nil, err
	}
	if strings.TrimSpace(rng) == "" {
		if sheets, ok := meta["sheets"].([]any); ok && len(sheets) > 0 {
			if sm, ok := sheets[0].(map[string]any); ok {
				if props, ok := sm["properties"].(map[string]any); ok {
					if title, ok := props["title"].(string); ok && title != "" {
						rng = title + "!A1:Z200"
					}
				}
			}
		}
	}
	if strings.TrimSpace(rng) != "" {
		var vals map[string]any
		vu := s.sheetsBase() + "/spreadsheets/" + url.PathEscape(id) + "/values/" + url.PathEscape(rng)
		if err := s.doJSON(ctx, http.MethodGet, vu, nil, &vals); err == nil {
			meta["range"] = vals["range"]
			meta["values"] = vals["values"]
		}
	}
	return meta, nil
}

func (s *Service) SheetsCreate(ctx context.Context, title string, sheetTitles []string, initialValues [][]any) (map[string]any, error) {
	if strings.TrimSpace(title) == "" {
		return nil, errors.New("spreadsheet title is required")
	}
	body := map[string]any{
		"properties": map[string]any{"title": strings.TrimSpace(title)},
	}
	if len(sheetTitles) > 0 {
		var sheets []map[string]any
		for _, st := range sheetTitles {
			if t := strings.TrimSpace(st); t != "" {
				sheets = append(sheets, map[string]any{"properties": map[string]any{"title": t}})
			}
		}
		if len(sheets) > 0 {
			body["sheets"] = sheets
		}
	}
	var out map[string]any
	if err := s.doJSON(ctx, http.MethodPost, s.sheetsBase()+"/spreadsheets", body, &out); err != nil {
		return nil, err
	}
	if len(initialValues) > 0 {
		if sid, _ := out["spreadsheetId"].(string); sid != "" {
			rng := "A1"
			if len(sheetTitles) > 0 && strings.TrimSpace(sheetTitles[0]) != "" {
				rng = strings.TrimSpace(sheetTitles[0]) + "!A1"
			}
			_, _ = s.SheetsUpdateValues(ctx, sid, rng, initialValues, "USER_ENTERED")
		}
	}
	return out, nil
}

func (s *Service) SheetsUpdateValues(ctx context.Context, id, rng string, values [][]any, opt string) (map[string]any, error) {
	if strings.TrimSpace(rng) == "" {
		return nil, errors.New("range is required")
	}
	if strings.TrimSpace(opt) == "" {
		opt = "USER_ENTERED"
	}
	u := s.sheetsBase() + "/spreadsheets/" + url.PathEscape(id) + "/values/" + url.PathEscape(rng) +
		"?valueInputOption=" + url.QueryEscape(opt)
	var out map[string]any
	err := s.doJSON(ctx, http.MethodPut, u, map[string]any{"values": values}, &out)
	return out, err
}

func (s *Service) SheetsAppendValues(ctx context.Context, id, rng string, values [][]any, opt string) (map[string]any, error) {
	if strings.TrimSpace(rng) == "" {
		rng = "A1"
	}
	if strings.TrimSpace(opt) == "" {
		opt = "USER_ENTERED"
	}
	u := s.sheetsBase() + "/spreadsheets/" + url.PathEscape(id) + "/values/" + url.PathEscape(rng) +
		":append?valueInputOption=" + url.QueryEscape(opt) + "&insertDataOption=INSERT_ROWS"
	var out map[string]any
	err := s.doJSON(ctx, http.MethodPost, u, map[string]any{"values": values}, &out)
	return out, err
}

// ─── Google Calendar ──────────────────────────────────────────────────────────

func (s *Service) CalendarListEvents(ctx context.Context, calendarID, timeMin, timeMax, qStr string, maxResults int) (map[string]any, error) {
	if strings.TrimSpace(calendarID) == "" {
		calendarID = "primary"
	}
	if maxResults <= 0 || maxResults > 100 {
		maxResults = 25
	}
	q := url.Values{}
	q.Set("singleEvents", "true")
	q.Set("orderBy", "startTime")
	q.Set("maxResults", strconv.Itoa(maxResults))
	if strings.TrimSpace(timeMin) != "" {
		q.Set("timeMin", strings.TrimSpace(timeMin))
	}
	if strings.TrimSpace(timeMax) != "" {
		q.Set("timeMax", strings.TrimSpace(timeMax))
	}
	if strings.TrimSpace(qStr) != "" {
		q.Set("q", strings.TrimSpace(qStr))
	}
	u := s.calendarBase() + "/calendars/" + url.PathEscape(calendarID) + "/events?" + q.Encode()
	var out map[string]any
	err := s.doJSON(ctx, http.MethodGet, u, nil, &out)
	return out, err
}

func (s *Service) CalendarCreateEvent(ctx context.Context, calendarID string, event map[string]any) (map[string]any, error) {
	if strings.TrimSpace(calendarID) == "" {
		calendarID = "primary"
	}
	u := s.calendarBase() + "/calendars/" + url.PathEscape(calendarID) + "/events"
	var out map[string]any
	err := s.doJSON(ctx, http.MethodPost, u, event, &out)
	return out, err
}

func (s *Service) CalendarUpdateEvent(ctx context.Context, calendarID, eventID string, patch map[string]any) (map[string]any, error) {
	if strings.TrimSpace(calendarID) == "" {
		calendarID = "primary"
	}
	u := s.calendarBase() + "/calendars/" + url.PathEscape(calendarID) + "/events/" + url.PathEscape(eventID)
	var out map[string]any
	err := s.doJSON(ctx, http.MethodPatch, u, patch, &out)
	return out, err
}

func (s *Service) CalendarDeleteEvent(ctx context.Context, calendarID, eventID string) error {
	if strings.TrimSpace(calendarID) == "" {
		calendarID = "primary"
	}
	u := s.calendarBase() + "/calendars/" + url.PathEscape(calendarID) + "/events/" + url.PathEscape(eventID)
	return s.doJSON(ctx, http.MethodDelete, u, nil, nil)
}
