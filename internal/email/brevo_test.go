package email

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBrevoSend(t *testing.T) {
	status := http.StatusCreated
	var got, key string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got, key = r.Method+" "+string(b), r.Header.Get("api-key")
		w.WriteHeader(status)
		io.WriteString(w, `{"code":"invalid_parameter","message":"ada@example.com is blocked"}`)
	}))
	defer srv.Close()
	b := NewBrevo("k1", "site@example.com")
	b.url = srv.URL

	if err := b.Send(context.Background(), "ada@example.com", "Hi", "One\nTwo"); err != nil {
		t.Fatal(err)
	}
	want := `POST {"sender":{"name":"theTicketing","email":"site@example.com"},"to":[{"email":"ada@example.com"}],"subject":"Hi","textContent":"One\nTwo"}`
	if got != want || key != "k1" {
		t.Errorf("sent %s with key %q\nwant %s", got, key, want)
	}

	status = http.StatusBadRequest
	err := b.Send(context.Background(), "ada@example.com", "Hi", "x")
	if err == nil || !strings.Contains(err.Error(), "invalid_parameter") || strings.Contains(err.Error(), "ada@") || strings.Contains(err.Error(), "k1") {
		t.Errorf("refused: %v", err)
	}
}
