package fakes

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

// LLM is a fake of the OpenAI Responses API with fixed answers, so end-to-end
// tests never call a real provider. What it does depends on the message:
//
//	contains "lambat"            takes SlowDelay to answer (tests the 5 second limit)
//	contains "rusak"             answers HTTP 500
//	contains "lima belas ribu"   one expense of Rp15.000
//	anything else                a clarifying question
//
// GET /_calls returns how many requests reached it.
type LLM struct {
	// SlowDelay is how long a "lambat" message takes. Zero means 10 seconds.
	SlowDelay time.Duration
	calls     atomic.Int64
}

func NewLLM() *LLM { return &LLM{} }

// Calls is the number of API requests received.
func (l *LLM) Calls() int64 { return l.calls.Load() }

func (l *LLM) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/healthz":
		w.Write([]byte("ok"))
		return
	case r.Method == http.MethodGet && r.URL.Path == "/_calls":
		json.NewEncoder(w).Encode(map[string]int64{"calls": l.Calls()})
		return
	case r.Method != http.MethodPost || r.URL.Path != "/v1/responses":
		http.NotFound(w, r)
		return
	}
	l.calls.Add(1)

	var req struct {
		Input string `json:"input"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var in struct {
		Message string `json:"message"`
		Now     string `json:"now"`
	}
	json.Unmarshal([]byte(req.Input), &in)
	msg := strings.ToLower(in.Message)

	switch {
	case strings.Contains(msg, "lambat"):
		delay := l.SlowDelay
		if delay == 0 {
			delay = 10 * time.Second
		}
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
			return
		}
	case strings.Contains(msg, "rusak"):
		http.Error(w, "upstream failure", http.StatusInternalServerError)
		return
	}

	out := map[string]any{"kind": "clarification", "transactions": []any{}, "clarification": "Maksudnya apa ya?",
		"query": map[string]any{"type": "EXPENSE", "categories": []string{}, "start": "", "end": ""}}
	if strings.Contains(msg, "lima belas ribu") {
		out["kind"] = "transactions"
		out["clarification"] = ""
		out["transactions"] = []any{map[string]any{
			"type": "EXPENSE", "amount": 15000, "description": "kopi susu", "category": "Makanan & Minuman",
			"occurred_at": in.Now, "confidence": 0.9,
		}}
	}
	text, _ := json.Marshal(out)
	json.NewEncoder(w).Encode(map[string]any{
		"status": "completed",
		"output": []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": string(text)}}}},
		"usage":  map[string]int{"input_tokens": 100, "output_tokens": 30},
	})
}
