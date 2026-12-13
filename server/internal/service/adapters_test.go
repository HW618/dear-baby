package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
)

func TestOpenAIWhisperAndLLMHTTPAdapters(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/audio/transcriptions" {
			if r.Header.Get("Authorization") != "Bearer asr-k" {
				w.WriteHeader(401)
				return
			}
			_, _ = w.Write([]byte(`{"text":"喂了120毫升奶粉"}`))
			return
		}
		if r.URL.Path == "/chat/completions" {
			if r.Header.Get("Authorization") != "Bearer llm-k" {
				w.WriteHeader(401)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{
						"message": map[string]any{
							"content": `{"records":[{"action":"create_care","category":"feeding","sub_type":"formula","detail_payload":{"amount_ml":120},"confidence":0.97,"summary":"配方奶 120ml"}]}`,
						},
					},
				},
			})
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()

	asr := &openAIWhisperASRClient{
		endpoint: srv.URL,
		apiKey:   "asr-k",
		model:    "whisper-1",
		client:   srv.Client(),
	}
	txt, prov, err := asr.Transcribe(context.Background(), []byte("audio-bytes"), "rec.m4a", "audio/m4a")
	if err != nil || prov != "whisper" || txt != "喂了120毫升奶粉" {
		t.Fatalf("unexpected asr result: txt=%q prov=%q err=%v", txt, prov, err)
	}

	parser := &openAICompatibleIntentParser{
		endpoint: srv.URL,
		apiKey:   "llm-k",
		model:    "gpt-4o-mini",
		client:   srv.Client(),
		fallback: ruleVoiceIntentParser{},
	}
	drafts, pProv, err := parser.Parse(context.Background(), VoiceParseInput{
		Transcript: txt,
		TZ:         "Asia/Shanghai",
		Now:        time.Now().UTC(),
	})
	if err != nil || !strings.HasPrefix(pProv, "llm:") || len(drafts) != 1 || drafts[0].SubType != "formula" {
		t.Fatalf("unexpected llm result: drafts=%+v prov=%q err=%v", drafts, pProv, err)
	}

	// Fallback triggers gracefully when LLM endpoint fails
	badParser := &openAICompatibleIntentParser{
		endpoint: srv.URL + "/broken",
		apiKey:   "llm-k",
		model:    "gpt-4o-mini",
		client:   srv.Client(),
		fallback: ruleVoiceIntentParser{},
	}
	fbDrafts, fbProv, err := badParser.Parse(context.Background(), VoiceParseInput{
		Transcript: "喂了90ml奶粉",
		TZ:         "Asia/Shanghai",
		Now:        time.Now().UTC(),
	})
	if err != nil || fbProv != "builtin_rules" || len(fbDrafts) != 1 {
		t.Fatalf("expected fallback parser success, got drafts=%+v prov=%q err=%v", fbDrafts, fbProv, err)
	}
}

func TestASRConnectionFailureIsServiceUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	endpoint := srv.URL
	srv.Close()

	asr := &openAIWhisperASRClient{
		endpoint: endpoint,
		apiKey:   "asr-k",
		model:    "whisper-1",
		client:   &http.Client{Timeout: time.Second},
	}
	_, _, err := asr.Transcribe(context.Background(), []byte("audio"), "rec.m4a", "audio/m4a")
	appErr, ok := err.(*domain.AppError)
	if !ok || appErr.HTTPStatus != http.StatusServiceUnavailable || appErr.Code != domain.ErrCodeBackendUnavailable {
		t.Fatalf("asr connection failure = %#v, want 503 %s", err, domain.ErrCodeBackendUnavailable)
	}
}
