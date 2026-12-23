package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// HealthStatus reports whether the optional local Python ai-worker is online.
type HealthStatus struct {
	Available bool     `json:"available"`
	URL       string   `json:"url"`
	Device    string   `json:"device,omitempty"`
	Models    []string `json:"models,omitempty"`
	Error     string   `json:"error,omitempty"`
}

// JobStatus represents an asynchronous task on ai-worker.
type JobStatus struct {
	JobID      string  `json:"job_id"`
	Kind       string  `json:"kind"` // "demucs" | "whisperx" | "denoise"
	Status     string  `json:"status"`
	Progress   float64 `json:"progress"`
	OutputPath string  `json:"output_path,omitempty"`
	Error      string  `json:"error,omitempty"`
	Result     any     `json:"result,omitempty"`
}

// Client talks to the optional local Python ai-worker HTTP API.
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// NewClient constructs an ai-worker client (defaulting to http://127.0.0.1:8787 if baseURL is empty).
func NewClient(baseURL string) *Client {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = "http://127.0.0.1:8787"
	}
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		HTTP: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

// Health checks whether ai-worker is reachable and returns device diagnostics without erroring on offline state.
func (c *Client) Health(ctx context.Context) HealthStatus {
	st := HealthStatus{URL: c.BaseURL}
	reqCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, c.BaseURL+"/health", nil)
	if err != nil {
		st.Error = err.Error()
		return st
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		st.Error = "ai-worker не запущен (опциональный модуль)"
		return st
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		st.Error = fmt.Sprintf("ai-worker http %d", resp.StatusCode)
		return st
	}

	var body struct {
		Device string   `json:"device"`
		Models []string `json:"models"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		st.Error = err.Error()
		return st
	}
	st.Available = true
	st.Device = body.Device
	st.Models = body.Models
	return st
}

// StartDemucs submits a Demucs M&E vocal/instrumental separation task.
func (c *Client) StartDemucs(ctx context.Context, inputPath, outputDir string) (*JobStatus, error) {
	return c.postJob(ctx, "/jobs/demucs", map[string]any{
		"input_path": inputPath,
		"output_dir": outputDir,
		"segment":    7,
	})
}

// StartWhisperX submits a WhisperX alignment / transcription task.
func (c *Client) StartWhisperX(ctx context.Context, inputPath, language string) (*JobStatus, error) {
	return c.postJob(ctx, "/jobs/whisperx", map[string]any{
		"input_path": inputPath,
		"language":   language,
	})
}

// StartDenoise submits a DeepFilterNet studio denoising task.
func (c *Client) StartDenoise(ctx context.Context, inputPath, outputPath string) (*JobStatus, error) {
	return c.postJob(ctx, "/jobs/denoise", map[string]any{
		"input_path":  inputPath,
		"output_path": outputPath,
	})
}

// GetJob polls an ai-worker job status.
func (c *Client) GetJob(ctx context.Context, jobID string) (*JobStatus, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/jobs/"+jobID, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, ErrWorkerUnavailable
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("ai-worker http %d", resp.StatusCode)
	}
	var st JobStatus
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&st); err != nil {
		return nil, err
	}
	return &st, nil
}

func (c *Client) postJob(ctx context.Context, path string, payload map[string]any) (*JobStatus, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, ErrWorkerUnavailable
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("ai-worker http %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var st JobStatus
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&st); err != nil {
		return nil, err
	}
	return &st, nil
}

// ErrWorkerUnavailable indicates the optional ai-worker daemon is not running.
var ErrWorkerUnavailable = errors.New("ai: optional ai-worker is not running")
