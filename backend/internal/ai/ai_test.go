package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAIClientOfflineGracefulAndOnlineDispatch(t *testing.T) {
	offline := NewClient("http://127.0.0.1:1")
	st := offline.Health(context.Background())
	if st.Available {
		t.Fatal("expected offline ai-worker to report Available=false")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"device": "cuda",
				"models": []string{"htdemucs", "whisperx", "deepfilternet"},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/jobs/demucs":
			_ = json.NewEncoder(w).Encode(JobStatus{
				JobID:  "ai-1",
				Kind:   "demucs",
				Status: "queued",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	online := NewClient(srv.URL)
	hst := online.Health(context.Background())
	if !hst.Available || hst.Device != "cuda" {
		t.Fatalf("unexpected online health: %+v", hst)
	}
	job, err := online.StartDemucs(context.Background(), "/tmp/in.mkv", "/tmp/out")
	if err != nil || job.JobID != "ai-1" {
		t.Fatalf("unexpected demucs dispatch: job=%+v err=%v", job, err)
	}
}
