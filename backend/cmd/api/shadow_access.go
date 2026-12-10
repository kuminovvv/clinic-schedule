package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

// Standalone CP-SAT shadow authorization, not authentication for the ordinary
// clinic backend. This never accepts a token supplied through an environment
// variable and is only installed by main() in preview-only mode.
type shadowIdentity struct {
	ID     string `json:"id"`
	Role   string `json:"role"`
	SHA256 string `json:"token_sha256"`
}

type shadowAccessGuard struct {
	users     []shadowAuthUser
	active    chan struct{}
	requests  atomic.Uint64
	denied    atomic.Uint64
	busy      atomic.Uint64
	completed atomic.Uint64
}

type shadowAuthUser struct {
	id   string
	role string
	hash [sha256.Size]byte
}

func loadShadowAccessGuard(filename string) (*shadowAccessGuard, error) {
	if filename == "" {
		return nil, errors.New("auth file required")
	}
	stat, err := os.Stat(filename)
	if err != nil || !stat.Mode().IsRegular() || stat.Size() < 20 || stat.Size() > 32768 {
		return nil, errors.New("invalid auth file")
	}
	raw, err := os.ReadFile(filename)
	if err != nil {
		return nil, errors.New("cannot read auth file")
	}
	var parsed struct {
		Users []shadowIdentity `json:"users"`
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&parsed); err != nil {
		return nil, errors.New("invalid auth format")
	}
	// Require exactly one JSON document, without trailing objects or junk.
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, errors.New("trailing auth document")
	}
	if len(parsed.Users) < 1 || len(parsed.Users) > 32 {
		return nil, errors.New("invalid user count")
	}
	guard := &shadowAccessGuard{active: make(chan struct{}, 1)}
	ids := make(map[string]bool)
	hashes := make(map[[sha256.Size]byte]bool)
	runners := 0
	for _, user := range parsed.Users {
		if !safeShadowID(user.ID) || ids[user.ID] ||
			(user.Role != "preview_runner" && user.Role != "auditor") {
			return nil, errors.New("invalid auth identity")
		}
		bytes, err := hex.DecodeString(user.SHA256)
		if err != nil || len(bytes) != sha256.Size {
			return nil, errors.New("invalid token hash")
		}
		var digest [sha256.Size]byte
		copy(digest[:], bytes)
		if hashes[digest] {
			return nil, errors.New("reused token hash")
		}
		ids[user.ID] = true
		hashes[digest] = true
		if user.Role == "preview_runner" {
			runners++
		}
		guard.users = append(guard.users, shadowAuthUser{user.ID, user.Role, digest})
	}
	if runners == 0 {
		return nil, errors.New("preview runner missing")
	}
	return guard, nil
}

func safeShadowID(id string) bool {
	if len(id) < 1 || len(id) > 48 {
		return false
	}
	for _, c := range id {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func (guard *shadowAccessGuard) authenticate(header []string) (string, string, bool) {
	if len(header) != 1 {
		return "", "", false
	}
	const prefix = "Bearer "
	if !strings.HasPrefix(header[0], prefix) {
		return "", "", false
	}
	token := strings.TrimPrefix(header[0], prefix)
	if len(token) < 32 || len(token) > 128 || strings.TrimSpace(token) != token {
		return "", "", false
	}
	hash := sha256.Sum256([]byte(token))
	id, role := "", ""
	for _, user := range guard.users {
		if subtle.ConstantTimeCompare(hash[:], user.hash[:]) == 1 {
			id, role = user.id, user.role
		}
	}
	return id, role, role != ""
}

type shadowStatusWriter struct {
	http.ResponseWriter
	status int
}

func (w *shadowStatusWriter) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}
func (w *shadowStatusWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(data)
}

func (guard *shadowAccessGuard) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}
		if r.URL.Path != "/v1/schedules/generate" && r.URL.Path != "/v1/shadow/status" {
			next.ServeHTTP(w, r) // write endpoints are absent from preview mux
			return
		}
		start := time.Now()
		guard.requests.Add(1)
		action := "preview"
		if r.URL.Path == "/v1/shadow/status" {
			action = "status"
		}
		actor, role, ok := guard.authenticate(r.Header.Values("Authorization"))
		sw := &shadowStatusWriter{ResponseWriter: w}
		defer func() {
			if sw.status == 0 {
				sw.status = http.StatusOK
			}
			if actor == "" {
				actor = "-"
			}
			if role == "" {
				role = "-"
			}
			log.Printf("shadow_audit actor=%s role=%s action=%s status=%d duration_ms=%d",
				actor, role, action, sw.status, time.Since(start).Milliseconds())
		}()
		if !ok {
			guard.denied.Add(1)
			sw.Header().Set("WWW-Authenticate", "Bearer")
			writeError(sw, http.StatusUnauthorized, "authentication required")
			return
		}
		if action == "status" {
			if r.Method != http.MethodGet {
				guard.denied.Add(1)
				writeError(sw, http.StatusMethodNotAllowed, "method not allowed")
				return
			}
			writeJSON(sw, http.StatusOK, map[string]any{
				"requests": guard.requests.Load(), "denied": guard.denied.Load(),
				"overloaded": guard.busy.Load(), "completed": guard.completed.Load(),
				"active": len(guard.active),
			})
			return
		}
		if r.Method != http.MethodPost || role != "preview_runner" {
			guard.denied.Add(1)
			writeError(sw, http.StatusForbidden, "preview runner role required")
			return
		}
		select {
		case guard.active <- struct{}{}:
			defer func() { <-guard.active; guard.completed.Add(1) }()
		default:
			guard.busy.Add(1)
			sw.Header().Set("Retry-After", "1")
			writeError(sw, http.StatusServiceUnavailable, "preview busy; retry later")
			return
		}
		r.Body = http.MaxBytesReader(sw, r.Body, 16<<10)
		next.ServeHTTP(sw, r)
	})
}
