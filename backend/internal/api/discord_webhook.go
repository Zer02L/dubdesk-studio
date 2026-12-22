package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxDiscordWebhookRequestBytes = 10 << 20
	maxDiscordWebhookImageBytes   = 8 << 20
	maxDiscordContentRunes        = 2000
	maxDiscordUsernameRunes       = 80
)

var (
	discordWebhookHosts = []string{
		"discord.com",
		"discordapp.com",
		"ptb.discord.com",
		"canary.discord.com",
	}
	discordWebhookPathRe = regexp.MustCompile(`^/api(?:/v[0-9]{1,2})?/webhooks/([0-9]{10,25})/([A-Za-z0-9._-]{8,128})$`)
	discordSnowflakeRe   = regexp.MustCompile(`^[0-9]{10,25}$`)
)

func (s *Server) registerIntegrationRoutes() {
	s.router.Post("/api/integrations/discord/webhook", s.handleDiscordWebhook)
}

func newDiscordWebhookClient() *http.Client {
	return &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return errors.New("redirects are not allowed for webhooks")
		},
	}
}

func validateDiscordWebhookURL(rawURL string) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, errors.New("empty webhook url")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, errors.New("invalid webhook url")
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return nil, errors.New("webhook url must use https")
	}
	if u.User != nil {
		return nil, errors.New("webhook url must not contain credentials")
	}
	if u.Fragment != "" {
		return nil, errors.New("webhook url must not contain fragment")
	}
	if u.Port() != "" {
		return nil, errors.New("webhook url must not specify a custom port")
	}

	host := strings.ToLower(u.Hostname())
	allowedHost := false
	for _, candidate := range discordWebhookHosts {
		if host == candidate {
			allowedHost = true
			break
		}
	}
	if !allowedHost {
		return nil, errors.New("webhook host is not allowed")
	}

	if u.EscapedPath() != u.Path || !discordWebhookPathRe.MatchString(u.Path) {
		return nil, errors.New("webhook path is invalid")
	}

	rawQuery := u.Query()
	canonicalQuery := url.Values{}
	for key, vals := range rawQuery {
		switch key {
		case "thread_id":
			if len(vals) != 1 || !discordSnowflakeRe.MatchString(vals[0]) {
				return nil, errors.New("invalid thread_id")
			}
			canonicalQuery.Set("thread_id", vals[0])
		case "wait":
			if len(vals) != 1 || (vals[0] != "true" && vals[0] != "false") {
				return nil, errors.New("invalid wait parameter")
			}
		default:
			return nil, errors.New("unsupported webhook query parameter")
		}
	}
	canonicalQuery.Set("wait", "true")

	return &url.URL{
		Scheme:   "https",
		Host:     host,
		Path:     u.Path,
		RawQuery: canonicalQuery.Encode(),
	}, nil
}

func sanitizeWebhookImageFilename(rawName, contentType string) string {
	ext := ".png"
	switch contentType {
	case "image/jpeg":
		ext = ".jpg"
	case "image/webp":
		ext = ".webp"
	}

	normalized := strings.ReplaceAll(strings.TrimSpace(rawName), "\\", "/")
	base := path.Base(normalized)
	if base == "." || base == "/" || base == "" {
		base = "dubdesk-roles"
	}
	if dot := strings.LastIndex(base, "."); dot > 0 {
		base = base[:dot]
	}

	var b strings.Builder
	for _, r := range base {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	cleaned := strings.Trim(b.String(), "._-")
	if cleaned == "" {
		cleaned = "dubdesk-roles"
	}
	if len(cleaned) > 80 {
		cleaned = cleaned[:80]
	}
	return cleaned + ext
}

func truncateRunes(s string, maxRunes int) string {
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	return string(runes[:maxRunes])
}

func (s *Server) handleDiscordWebhook(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxDiscordWebhookRequestBytes)
	// #nosec G120 -- request body size bounded by http.MaxBytesReader above
	if err := r.ParseMultipartForm(maxDiscordWebhookRequestBytes); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Не удалось прочитать форму запроса"})
		return
	}
	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
	}

	targetURL, err := validateDiscordWebhookURL(r.FormValue("webhook_url"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Некорректный URL вебхука Discord"})
		return
	}

	content := strings.TrimSpace(r.FormValue("content"))
	if utf8.RuneCountInString(content) > maxDiscordContentRunes {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Текст сообщения превышает лимит Discord (2000 символов)"})
		return
	}

	username := strings.TrimSpace(r.FormValue("username"))
	if username == "" {
		username = "DubDesk Studio"
	} else {
		username = truncateRunes(username, maxDiscordUsernameRunes)
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Изображение не передано"})
		return
	}
	defer func() { _ = file.Close() }()

	imgBytes, err := io.ReadAll(io.LimitReader(file, maxDiscordWebhookImageBytes+1))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Не удалось прочитать изображение"})
		return
	}
	if len(imgBytes) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Изображение не передано"})
		return
	}
	if len(imgBytes) > maxDiscordWebhookImageBytes {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "Картинка превышает лимит 8 МБ"})
		return
	}

	detectedCT := http.DetectContentType(imgBytes)
	switch detectedCT {
	case "image/png", "image/jpeg", "image/webp":
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Поддерживаются только PNG, JPEG или WebP"})
		return
	}

	safeName := sanitizeWebhookImageFilename(header.Filename, detectedCT)

	var outBuf bytes.Buffer
	mw := multipart.NewWriter(&outBuf)

	payloadBytes, err := json.Marshal(struct {
		Username string `json:"username,omitempty"`
		Content  string `json:"content,omitempty"`
	}{
		Username: username,
		Content:  content,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Не удалось подготовить сообщение Discord"})
		return
	}
	if err := mw.WriteField("payload_json", string(payloadBytes)); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Не удалось подготовить сообщение Discord"})
		return
	}

	partHeader := textproto.MIMEHeader{}
	partHeader.Set("Content-Disposition", fmt.Sprintf(`form-data; name="files[0]"; filename="%s"`, safeName))
	partHeader.Set("Content-Type", detectedCT)
	part, err := mw.CreatePart(partHeader)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Не удалось прикрепить изображение"})
		return
	}
	if _, err := part.Write(imgBytes); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Не удалось прикрепить изображение"})
		return
	}
	if err := mw.Close(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Не удалось завершить формирование запроса"})
		return
	}

	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, targetURL.String(), &outBuf)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Не удалось создать запрос к Discord"})
		return
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("User-Agent", "DubDeskStudio/2.0")

	client := s.discordWebhookClient
	if client == nil {
		client = newDiscordWebhookClient()
	}

	resp, err := client.Do(req)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Не удалось связаться с Discord"})
		return
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": resp.StatusCode})
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusNotFound:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Вебхук Discord недействителен или удалён"})
	case resp.StatusCode == http.StatusRequestEntityTooLarge:
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "Файл превышает лимит размера Discord"})
	case resp.StatusCode == http.StatusTooManyRequests:
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Discord временно ограничил отправку, повторите через пару секунд"})
	default:
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": fmt.Sprintf("Discord вернул ошибку HTTP %d", resp.StatusCode)})
	}
}
