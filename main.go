// Package main implements a minimal URL shortening service.
//
// Endpoints:
//
//	POST /shorten         shorten a URL, optionally with a custom alias
//	GET  /{code}          redirect to the original URL
//	GET  /stats           return count of stored URLs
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
	"sync/atomic"
)

const (
	alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	codeLen  = 6
	port     = ":8080"
)

type store struct {
	mu      sync.RWMutex
	urls    map[string]string
	hits    map[string]*atomic.Int64
	total   atomic.Int64
}

func newStore() *store {
	return &store{
		urls: make(map[string]string),
		hits: make(map[string]*atomic.Int64),
	}
}

// save stores a mapping from code to rawURL. Returns false if the code is already taken.
func (s *store) save(code, rawURL string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.urls[code]; exists {
		return false
	}
	s.urls[code] = rawURL
	s.hits[code] = new(atomic.Int64)
	s.total.Add(1)
	return true
}

func (s *store) get(code string) (string, bool) {
	s.mu.RLock()
	u, ok := s.urls[code]
	counter := s.hits[code]
	s.mu.RUnlock()
	if ok {
		counter.Add(1)
	}
	return u, ok
}

// stats returns the total number of stored URLs and per-code hit counts.
func (s *store) stats() (total int64, hits map[string]int64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	h := make(map[string]int64, len(s.hits))
	for code, counter := range s.hits {
		h[code] = counter.Load()
	}
	return s.total.Load(), h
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

func main() {
	s := newStore()
	mux := http.NewServeMux()

	// POST /shorten
	// Body: {"url": "https://...", "alias": "optional-custom-code"}
	// Returns: {"code": "...", "short": "http://localhost:8080/..."}
	mux.HandleFunc("POST /shorten", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			URL   string `json:"url"`
			Alias string `json:"alias,omitempty"`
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

		code := req.Alias
		if code == "" {
			code, err = randomCode()
			if err != nil {
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
			}
		}

		if !s.save(code, req.URL) {
			http.Error(w, "alias already taken", http.StatusConflict)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{
			"short": fmt.Sprintf("http://localhost%s/%s", port, code),
			"code":  code,
		})
	})

	// GET /{code} — redirect to the original URL.
	mux.HandleFunc("GET /{code}", func(w http.ResponseWriter, r *http.Request) {
		code := r.PathValue("code")
		target, ok := s.get(code)
		if !ok {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, target, http.StatusFound)
	})

	// GET /stats — return total URL count and per-code hit counts.
	mux.HandleFunc("GET /stats", func(w http.ResponseWriter, r *http.Request) {
		total, hits := s.stats()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"total": total,
			"hits":  hits,
		})
	})

	log.Printf("listening on %s", port)
	log.Fatal(http.ListenAndServe(port, mux))
}
