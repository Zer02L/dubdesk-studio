package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const defaultUserAgent = "DubDeskStudio/2.0 (+https://dubdesk.local)"

const browserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

func doGetJSON(ctx context.Context, client *http.Client, reqURL string, headers map[string]string, dst any) error {
	raw, _, err := doGetBytes(ctx, client, reqURL, withDefaultHeader(headers, "Accept", "application/json"), 8*1024*1024)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

func doGetText(ctx context.Context, client *http.Client, reqURL string, headers map[string]string) (string, error) {
	raw, _, err := doGetBytes(ctx, client, reqURL, headers, 8*1024*1024)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func doGetBytes(ctx context.Context, client *http.Client, reqURL string, headers map[string]string, maxBytes int64) ([]byte, http.Header, error) {
	if client == nil {
		client = http.DefaultClient
	}
	if maxBytes <= 0 {
		maxBytes = 8 * 1024 * 1024
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", browserUserAgent)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	release, err := AcquireHostRequest(ctx, reqURL)
	if err != nil {
		return nil, nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		release(0, nil)
		return nil, nil, err
	}
	release(resp.StatusCode, resp.Header)
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, resp.Header, fmt.Errorf("http %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	return raw, resp.Header, err
}

func doPostFormText(ctx context.Context, client *http.Client, reqURL string, form url.Values, headers map[string]string) (string, error) {
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	req.Header.Set("User-Agent", browserUserAgent)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	release, err := AcquireHostRequest(ctx, reqURL)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		release(0, nil)
		return "", err
	}
	release(resp.StatusCode, resp.Header)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", fmt.Errorf("http %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	return string(raw), err
}

func doPostJSON(ctx context.Context, client *http.Client, reqURL string, payload any, headers map[string]string, dst any) error {
	if client == nil {
		client = http.DefaultClient
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", defaultUserAgent)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	release, err := AcquireHostRequest(ctx, reqURL)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		release(0, nil)
		return err
	}
	release(resp.StatusCode, resp.Header)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("http %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if dst == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8*1024*1024)).Decode(dst)
}

func withDefaultHeader(headers map[string]string, key, value string) map[string]string {
	out := make(map[string]string, len(headers)+1)
	out[key] = value
	for k, v := range headers {
		out[k] = v
	}
	return out
}
