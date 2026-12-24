package mail

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResendSendsOnePlainEmail(t *testing.T) {
	var got map[string]any
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{"id":"1"}`))
	}))
	defer srv.Close()
	err := NewResend("re_key", "Sunrise Cash <noreply@example.com>", srv.URL).Send(context.Background(), "dina@kampus.id", "Hi", "Body")
	if err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer re_key" || got["from"] != "Sunrise Cash <noreply@example.com>" || got["subject"] != "Hi" || got["text"] != "Body" {
		t.Errorf("sent %v with %q", got, auth)
	}
	if to, _ := got["to"].([]any); len(to) != 1 || to[0] != "dina@kampus.id" {
		t.Errorf("to = %v", got["to"])
	}
}

func TestResendReportsARefusal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message":"domain not verified"}`, http.StatusForbidden)
	}))
	defer srv.Close()
	err := NewResend("k", "a@b.c", srv.URL).Send(context.Background(), "x@y.z", "s", "t")
	if err == nil || !strings.Contains(err.Error(), "domain not verified") {
		t.Errorf("err = %v", err)
	}
}
