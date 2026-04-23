package main

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

const (
	alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	codeLen  = 6
	port     = ":8080"
)

type store struct {
	mu   sync.RWMutex
	urls map[string]string
}

func newStore() *store {
	return &store{urls: make(map[string]string)}
}

func (s *store) save(code, rawURL string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.urls[code] = rawURL
}

func (s *store) get(code string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.urls[code]
	return u, ok
}

func randomCode() (string, error) {
	b := make([]byte, codeLen)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			return "", err
		}
		b[i] = alphabet[n.Int64()]
	}
	return string(b), nil
}

func registerHandlers(mux *http.ServeMux, s *store) {
	mux.HandleFunc("POST /shorten", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			URL string `json:"url"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.URL == "" {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		parsed, err := url.ParseRequestURI(req.URL)
		if err != nil || !strings.HasPrefix(parsed.Scheme, "http") {
			http.Error(w, "invalid URL", http.StatusBadRequest)
			return
		}

		code, err := randomCode()
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		s.save(code, req.URL)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{
			"short": fmt.Sprintf("http://localhost%s/%s", port, code),
			"code":  code,
		})
	})

	mux.HandleFunc("GET /{code}", func(w http.ResponseWriter, r *http.Request) {
		code := r.PathValue("code")
		target, ok := s.get(code)
		if !ok {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, target, http.StatusFound)
	})
}

func main() {
	s := newStore()
	mux := http.NewServeMux()
	registerHandlers(mux, s)
	log.Printf("listening on %s", port)
	log.Fatal(http.ListenAndServe(port, mux))
}
