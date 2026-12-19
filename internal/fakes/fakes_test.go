package fakes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func post(h http.Handler, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
	return rec
}

func TestTelegramRecordsMessagesPerChat(t *testing.T) {
	tg := NewTelegram()
	srv := httptest.NewServer(tg)
	defer srv.Close()

	post(tg, "/bot000000:token/sendMessage", `{"chat_id":42,"text":"halo","reply_markup":{"inline_keyboard":[[{"text":"Ubah","callback_data":"ubah:1"}]]}}`)
	post(tg, "/bot000000:token/sendMessage", `{"chat_id":7,"text":"lain"}`)
	post(tg, "/bot000000:token/answerCallbackQuery", `{"callback_query_id":"1"}`)

	if got := tg.Sent(42); len(got) != 1 || got[0].Text != "halo" || got[0].Buttons[0][0].CallbackData != "ubah:1" {
		t.Errorf("chat 42: %+v", got)
	}
	if got := tg.Sent(0); len(got) != 2 {
		t.Errorf("all chats: %+v", got)
	}

	resp, err := http.Get(srv.URL + "/_sent?chat_id=7")
	if err != nil {
		t.Fatal(err)
	}
	var over []SentMessage
	json.NewDecoder(resp.Body).Decode(&over)
	resp.Body.Close()
	if len(over) != 1 || over[0].Text != "lain" {
		t.Errorf("over HTTP: %+v", over)
	}

	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/_sent", nil)
	http.DefaultClient.Do(req)
	if len(tg.Sent(0)) != 0 {
		t.Error("DELETE /_sent did not reset")
	}
}

func TestTelegramRemembersWebhookAndRejectsBadPaths(t *testing.T) {
	tg := NewTelegram()
	post(tg, "/bot1:abc/setWebhook", `{"url":"https://example.com/hook","secret_token":"s3"}`)
	rec := httptest.NewRecorder()
	tg.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_webhook", nil))
	if !strings.Contains(rec.Body.String(), `"secret_token":"s3"`) {
		t.Errorf("webhook = %s", rec.Body.String())
	}
	for _, path := range []string{"/", "/bot/sendMessage", "/x/sendMessage", "/bot1:abc"} {
		if rec := post(tg, path, `{}`); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: status %d, want 401", path, rec.Code)
		}
	}
}

func llmCall(h http.Handler, message string) *httptest.ResponseRecorder {
	input, _ := json.Marshal(map[string]string{"message": message, "now": "2026-10-30T20:00:00+07:00"})
	body, _ := json.Marshal(map[string]string{"input": string(input)})
	return post(h, "/v1/responses", string(body))
}

func outputOf(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var wire struct {
		Output []struct {
			Content []struct{ Text string } `json:"content"`
		} `json:"output"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &wire); err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(wire.Output[0].Content[0].Text), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestLLMAnswers(t *testing.T) {
	llm := NewLLM()
	out := outputOf(t, llmCall(llm, "Beli kopi susu lima belas ribu"))
	if out["kind"] != "transactions" {
		t.Errorf("kind = %v", out["kind"])
	}
	tx := out["transactions"].([]any)[0].(map[string]any)
	if tx["amount"].(float64) != 15000 || tx["occurred_at"] != "2026-10-30T20:00:00+07:00" {
		t.Errorf("transaction = %v", tx)
	}
	if out := outputOf(t, llmCall(llm, "asdf qwer")); out["kind"] != "clarification" {
		t.Errorf("kind = %v, want clarification", out["kind"])
	}
	if rec := llmCall(llm, "ini rusak"); rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
	if llm.Calls() != 3 {
		t.Errorf("calls = %d, want 3", llm.Calls())
	}
}

func TestLLMSlowAnswerHonoursCancellation(t *testing.T) {
	llm := &LLM{SlowDelay: time.Hour}
	srv := httptest.NewServer(llm)
	defer srv.Close()
	client := &http.Client{Timeout: 100 * time.Millisecond}
	begin := time.Now()
	input, _ := json.Marshal(map[string]string{"message": "tolong yang lambat"})
	body, _ := json.Marshal(map[string]string{"input": string(input)})
	if _, err := client.Post(srv.URL+"/v1/responses", "application/json", strings.NewReader(string(body))); err == nil {
		t.Fatal("want a client timeout")
	}
	if time.Since(begin) > 5*time.Second {
		t.Error("took far longer than the client timeout")
	}
}
