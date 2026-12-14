package main

import (
	"testing"
	"time"
)

func TestSchedulePreviewCacheBindsExactResultAndExpires(t *testing.T) {
	var cache schedulePreviewCache
	first, err := cache.store("snapshot", scheduleResponse{Appointments: []appointment{{ID: "first"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer cache.forget(first)
	second, err := cache.store("snapshot", scheduleResponse{Appointments: []appointment{{ID: "second"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer cache.forget(second)
	if first == second {
		t.Fatal("different previews shared a confirmation token")
	}
	if _, ok := cache.lookup(first, "changed"); ok {
		t.Fatal("accepted changed snapshot")
	}
	result, ok := cache.lookup(first, "snapshot")
	if !ok || result.Appointments[0].ID != "first" {
		t.Fatal("wrong preview")
	}
	result.Appointments[0].ID = "mutated"
	result, ok = cache.lookup(first, "snapshot")
	if !ok || result.Appointments[0].ID != "first" {
		t.Fatal("cached preview was mutated")
	}
	cache.forget(first)
	if _, ok := cache.lookup(first, "snapshot"); ok {
		t.Fatal("consumed confirmation accepted")
	}
	cache.mu.Lock()
	cache.entries[second].expires = time.Now().Add(-time.Second)
	cache.mu.Unlock()
	if _, ok := cache.lookup(second, "snapshot"); ok {
		t.Fatal("expired confirmation accepted")
	}
}

func TestSchedulePreviewCacheBounded(t *testing.T) {
	var cache schedulePreviewCache
	var tokens []string
	for i := 0; i <= schedulePreviewMaxEntries; i++ {
		token, err := cache.store("snapshot", scheduleResponse{})
		if err != nil {
			t.Fatal(err)
		}
		tokens = append(tokens, token)
		defer cache.forget(token)
	}
	if _, ok := cache.lookup(tokens[0], "snapshot"); ok {
		t.Fatal("oldest ticket not evicted")
	}
	if _, ok := cache.lookup(tokens[len(tokens)-1], "snapshot"); !ok {
		t.Fatal("latest ticket lost")
	}
}
