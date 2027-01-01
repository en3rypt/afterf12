package main

// Request IDs as the program has them: each runs once, and what became of one
// can be asked. -lose and -swallow cut a press off, to try that, and
// -lose-answer and -swallow-answer an answer to a request.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"deck/internal/model"
)

// withCut sets -lose and -swallow.
func withCut(lose, swallow int) func(*mock) error {
	return func(m *mock) error {
		if lose < 0 || swallow < 0 {
			return fmt.Errorf("-lose and -swallow must not be negative")
		}
		m.loseStart, m.swallowStart = lose, swallow
		return nil
	}
}

// kept takes in an answer so that it can be kept and sent again.
type kept struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (k *kept) Header() http.Header         { return k.header }
func (k *kept) Write(p []byte) (int, error) { return k.body.Write(p) }
func (k *kept) WriteHeader(status int)      { k.status = status }

// once runs each request ID of a phone once and remembers the answer, for every
// POST of the API but pairing. A request without an ID goes straight through.
func (m *mock) once(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api/pair" {
			next.ServeHTTP(w, r)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPhoneBody))
		r.Body = io.NopCloser(bytes.NewReader(body))
		var head struct {
			RID string `json:"rid"`
		}
		if err != nil || json.Unmarshal(body, &head) != nil || head.RID == "" {
			next.ServeHTTP(w, r)
			return
		}

		m.mu.Lock()
		seen := m.seen
		// Presses and answers to requests are counted apart.
		var lose, swallow bool
		switch r.URL.Path {
		case "/api/press":
			m.presses++
			lose, swallow = m.presses == m.loseStart, m.presses == m.swallowStart
		case "/api/approval":
			m.ended.answers++
			lose, swallow = m.ended.answers == m.end.loseAnswer, m.ended.answers == m.end.swallow
		}
		m.mu.Unlock()
		if swallow {
			cut(w, "not carried out")
		}

		run := r
		// A phone that drops the connection doesn't stop the work. An outcome is
		// waited for only as long as it is asked for.
		if r.URL.Path != "/api/outcome" {
			run = r.WithContext(context.WithoutCancel(r.Context()))
		}
		status, answer, ok := seen.Once(r.Context(), deviceOf(r), head.RID, func() (int, []byte) {
			got := &kept{header: http.Header{}, status: http.StatusOK}
			next.ServeHTTP(got, run)
			return got.status, got.body.Bytes()
		})
		if !ok {
			return
		}
		if lose {
			cut(w, "carried out")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		_, _ = w.Write(answer) // the phone has gone if this fails
	})
}

// cut ends a request without an answer. The head of one is sent first: a browser
// sends a request again by itself while nothing at all has come back.
func cut(w http.ResponseWriter, what string) {
	slog.Info("Request cut without an answer", "request", what)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", "1")
	w.WriteHeader(http.StatusOK)
	_ = http.NewResponseController(w).Flush()
	panic(http.ErrAbortHandler)
}

// outcome is POST /api/outcome.
func (m *mock) outcome(r *http.Request, req model.OutcomeRequest) reply {
	m.mu.Lock()
	seen := m.seen
	m.mu.Unlock()
	answer, err := seen.Outcome(r.Context(), deviceOf(r), req)
	if err != nil {
		return fail(model.ErrInvalid, "The request body is not valid")
	}
	return ok(answer)
}
