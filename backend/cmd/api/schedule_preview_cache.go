package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

const (
	schedulePreviewTTL        = 10 * time.Minute
	schedulePreviewMaxEntries = 16
	schedulePreviewMaxBytes   = 16 << 20
)

type cachedSchedulePreview struct {
	snapshot  string
	payload   []byte
	rejection string
	expires   time.Time
	timer     *time.Timer
}

// Process-local, bounded, expiring confirmation tickets. They are not drafts
// and never persist patient data to disk. A restart requires a fresh preview.
type schedulePreviewCache struct {
	mu      sync.Mutex
	entries map[string]*cachedSchedulePreview
	bytes   int
}

func (c *schedulePreviewCache) removeLocked(token string) {
	if entry := c.entries[token]; entry != nil {
		entry.timer.Stop()
		c.bytes -= len(entry.payload)
		delete(c.entries, token)
	}
}

func (c *schedulePreviewCache) forget(token string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.removeLocked(token)
}

func (c *schedulePreviewCache) store(snapshot string, result scheduleResponse) (string, error) {
	payload, err := json.Marshal(result)
	if err != nil || len(payload) > schedulePreviewMaxBytes {
		return "", fmt.Errorf("schedule preview cannot be retained")
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return "", fmt.Errorf("could not create schedule confirmation token")
	}
	token := hex.EncodeToString(secret[:])
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]*cachedSchedulePreview)
	}
	for len(c.entries) >= schedulePreviewMaxEntries || c.bytes+len(payload) > schedulePreviewMaxBytes {
		var oldest string
		for key, entry := range c.entries {
			if oldest == "" || entry.expires.Before(c.entries[oldest].expires) {
				oldest = key
			}
		}
		c.removeLocked(oldest)
	}
	entry := &cachedSchedulePreview{snapshot: snapshot, payload: payload, rejection: result.applyRejection, expires: time.Now().Add(schedulePreviewTTL)}
	entry.timer = time.AfterFunc(schedulePreviewTTL, func() { c.forget(token) })
	c.entries[token] = entry
	c.bytes += len(payload)
	return token, nil
}

func (c *schedulePreviewCache) lookup(token, snapshot string) (scheduleResponse, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry := c.entries[token]
	if entry == nil {
		return scheduleResponse{}, false
	}
	if !time.Now().Before(entry.expires) {
		c.removeLocked(token)
		return scheduleResponse{}, false
	}
	if entry.snapshot != snapshot {
		return scheduleResponse{}, false
	}
	var result scheduleResponse
	if err := json.Unmarshal(entry.payload, &result); err != nil {
		return scheduleResponse{}, false
	}
	result.applyRejection = entry.rejection
	return result, true
}

func (s *server) writeSchedulePreview(w http.ResponseWriter, snapshot string, result scheduleResponse) {
	if s.previewOnly {
		result.SnapshotToken = snapshot
	} else {
		token, err := s.schedulePreviews.store(snapshot, result)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "schedule preview cannot be retained")
			return
		}
		result.SnapshotToken = token
	}
	writeJSON(w, http.StatusOK, result)
}
