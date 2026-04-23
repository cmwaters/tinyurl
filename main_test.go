package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestStore(t *testing.T) {
	s := newStore()

	s.save("abc123", "https://example.com")

	got, ok := s.get("abc123")
	if !ok {
		t.Fatal("expected to find saved code")
	}
	if got != "https://example.com" {
		t.Fatalf("got %q, want %q", got, "https://example.com")
	}

	_, ok = s.get("missing")
	if ok {
		t.Fatal("expected missing code to not be found")
	}
}

func TestStoreConcurrency(t *testing.T) {
	s := newStore()
	var wg sync.WaitGroup

	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			code := randomCodeUnsafe(i)
			s.save(code, "https://example.com")
			s.get(code)
		}(i)
	}
	wg.Wait()
}

// randomCodeUnsafe generates a deterministic code for testing without crypto/rand.
func randomCodeUnsafe(n int) string {
	b := make([]byte, codeLen)
	for i := range b {
		b[i] = alphabet[n%len(alphabet)]
		n /= len(alphabet)
	}
	return string(b)
}

func TestRandomCode(t *testing.T) {
	codes := make(map[string]struct{}, 100)
	for i := 0; i < 100; i++ {
		code, err := randomCode()
		if err != nil {
			t.Fatalf("randomCode error: %v", err)
		}
		if len(code) != codeLen {
			t.Fatalf("code length %d, want %d", len(code), codeLen)
		}
		codes[code] = struct{}{}
	}
	// Collisions are astronomically unlikely across 100 samples.
	if len(codes) < 95 {
		t.Fatalf("too many collisions: only %d unique codes from 100", len(codes))
	}
}

func newTestServer() *httptest.Server {
	s := newStore()
	mux := http.NewServeMux()
	registerHandlers(mux, s)
	return httptest.NewServer(mux)
}

func TestShortenAndRedirect(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	// Shorten a URL.
	body, _ := json.Marshal(map[string]string{"url": "https://example.com/long/path"})
	resp, err := http.Post(srv.URL+"/shorten", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("shorten status %d, want 200", resp.StatusCode)
	}

	var result map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	code := result["code"]
	if len(code) != codeLen {
		t.Fatalf("unexpected code %q", code)
	}

	// Follow the redirect (disable auto-follow).
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp2, err := client.Get(srv.URL + "/" + code)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()

	if resp2.StatusCode != http.StatusFound {
		t.Fatalf("redirect status %d, want 302", resp2.StatusCode)
	}
	if loc := resp2.Header.Get("Location"); loc != "https://example.com/long/path" {
		t.Fatalf("Location %q, want original URL", loc)
	}
}

func TestShortenInvalidURL(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	cases := []struct {
		body string
		desc string
	}{
		{`{"url":"not-a-url"}`, "non-http scheme"},
		{`{"url":""}`, "empty URL"},
		{`not json`, "bad JSON"},
	}
	for _, tc := range cases {
		resp, err := http.Post(srv.URL+"/shorten", "application/json", bytes.NewBufferString(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: got %d, want 400", tc.desc, resp.StatusCode)
		}
	}
}

func TestRedirectNotFound(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/xxxxxx")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("got %d, want 404", resp.StatusCode)
	}
}
