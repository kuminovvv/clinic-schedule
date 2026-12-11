package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Test-only Linux telemetry. RSS includes shared mappings; it must not be
// added to cgroup memory as though it were a disjoint allocation. Cgroup
// memory.peak is cumulative, while sampled current is a per-request estimate.
type candidateMemorySample struct {
	Current, Peak, Anon, File, Kernel    int64
	GoRSS, GoAnon, PythonRSS, PythonAnon int64
	PythonCount                          int
}

func candidateMemoryNumber(path string) (int64, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return 0, e
	}
	return strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
}

func candidateMemoryFields(path string) (map[string]int64, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return nil, e
	}
	m := map[string]int64{}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		v, e := strconv.ParseInt(f[1], 10, 64)
		if e != nil {
			continue
		}
		if len(f) >= 3 && f[2] == "kB" {
			v *= 1024
		}
		m[strings.TrimSuffix(f[0], ":")] = v
	}
	return m, nil
}

func candidateSampleMemory() (candidateMemorySample, error) {
	var s candidateMemorySample
	var e error
	s.Current, e = candidateMemoryNumber("/sys/fs/cgroup/memory.current")
	if e != nil {
		return s, e
	}
	s.Peak, e = candidateMemoryNumber("/sys/fs/cgroup/memory.peak")
	if e != nil {
		return s, e
	}
	m, e := candidateMemoryFields("/sys/fs/cgroup/memory.stat")
	if e != nil {
		return s, e
	}
	s.Anon, s.File, s.Kernel = m["anon"], m["file"], m["kernel"]
	self, e := candidateMemoryFields("/proc/self/status")
	if e != nil {
		return s, e
	}
	s.GoRSS, s.GoAnon = self["VmRSS"], self["RssAnon"]
	if s.GoRSS <= 0 || s.Current <= 0 {
		return s, fmt.Errorf("missing memory counters")
	}
	entries, e := os.ReadDir("/proc")
	if e != nil {
		return s, e
	}
	for _, entry := range entries {
		if _, e := strconv.Atoi(entry.Name()); e != nil {
			continue
		}
		p := filepath.Join("/proc", entry.Name())
		status, e := candidateMemoryFields(filepath.Join(p, "status"))
		if e != nil || status["PPid"] != int64(os.Getpid()) {
			continue
		}
		cmd, e := os.ReadFile(filepath.Join(p, "cmdline"))
		if e != nil || !bytes.Contains(cmd, []byte("python")) || !bytes.Contains(cmd, []byte("/app/optimizer/")) {
			continue
		}
		s.PythonCount++
		s.PythonRSS += status["VmRSS"]
		s.PythonAnon += status["RssAnon"]
	}
	return s, nil
}

type candidateMemoryWindow struct {
	Samples                            int
	AtCurrentMax, AtPythonMax, AtGoMax candidateMemorySample
	MaxPythonCount                     int
	Error                              string `json:",omitempty"`
}

func candidateWatchMemory(stop <-chan struct{}, done chan<- candidateMemoryWindow) {
	var w candidateMemoryWindow
	defer func() { done <- w }()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		s, e := candidateSampleMemory()
		if e != nil {
			w.Error = e.Error()
			return
		}
		w.Samples++
		if s.Current > w.AtCurrentMax.Current {
			w.AtCurrentMax = s
		}
		if s.PythonRSS > w.AtPythonMax.PythonRSS {
			w.AtPythonMax = s
		}
		if s.GoRSS > w.AtGoMax.GoRSS {
			w.AtGoMax = s
		}
		w.MaxPythonCount = max(w.MaxPythonCount, s.PythonCount)
		select {
		case <-stop:
			return
		case <-ticker.C:
		}
	}
}

func candidateLogIdleMemory(t *testing.T, label string) {
	t.Helper()
	s, e := candidateSampleMemory()
	if e != nil {
		t.Fatal(e)
	}
	if s.PythonCount != 0 {
		t.Errorf("%s: retained Python child", label)
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem) // Observation only: do not force GC or scavenging.
	row := struct {
		Label                                            string
		Memory                                           candidateMemorySample
		HeapAlloc, HeapInuse, HeapSys, HeapReleased, Sys uint64
		NumGC                                            uint32
		Goroutines                                       int
	}{label, s, mem.HeapAlloc, mem.HeapInuse, mem.HeapSys, mem.HeapReleased, mem.Sys, mem.NumGC, runtime.NumGoroutine()}
	b, e := json.Marshal(row)
	if e != nil {
		t.Fatal(e)
	}
	t.Logf("HTTP_MEMORY_IDLE %s", b)
}

func TestCandidatePreviewHTTPMemorySeries(t *testing.T) {
	if os.Getenv("CLINIC_CP_CANDIDATE_HTTP") != "1" || runtime.GOOS != "linux" {
		t.Skip("explicit isolated Linux HTTP candidate test required")
	}
	db := cpDisposablePreviewDatabase(t)
	c, err := makeLinkedProtectedCase(6)
	if err != nil {
		t.Fatal(err)
	}
	seedCandidateCourse(t, db, c)
	before := candidateDBFingerprint(t, db)
	body, err := json.Marshal(scheduleRequest{Date: c.input.start.Format("2006-01-02"), Preview: true})
	if err != nil {
		t.Fatal(err)
	}
	statsCh := make(chan previewSearchStats, 1)
	api := &server{db: db, previewOnly: true, previewOptimizer: func(ctx context.Context, day time.Time, plans []patientPlan, cat map[string]procedure, cfg settings, occupied []timeSlot, absences map[int]map[string]bool) (scheduleResponse, error) {
		if mandatoryDemand(plans, cat) != c.fullDemand-len(c.protected) {
			return scheduleResponse{}, fmt.Errorf("residual demand changed in API")
		}
		r, stats, e := adaptiveCoursePreviewTrial(ctx, day, plans, cat, cfg, occupied, absences, adaptivePreviewBudget, true)
		statsCh <- stats
		if e == nil {
			e = validateGeneratedCourse(day, plans, cat, cfg, occupied, absences, r)
		}
		return r, e
	}}
	srv := httptest.NewUnstartedServer(withHeaders(candidatePreviewGate(api.routes())))
	srv.Config.ReadHeaderTimeout = 5 * time.Second
	srv.Config.ReadTimeout = 10 * time.Second
	srv.Config.WriteTimeout = 30 * time.Second
	srv.Start()
	defer srv.Close()
	client := srv.Client()
	client.Timeout = 30 * time.Second
	candidateLogIdleMemory(t, "baseline")
	releaseObserved := false
	const repeats = 6
	for i := 1; i <= repeats; i++ {
		stop, done := make(chan struct{}), make(chan candidateMemoryWindow, 1)
		go candidateWatchMemory(stop, done)
		start := time.Now()
		resp, e := client.Post(srv.URL+"/v1/schedules/generate", "application/json", bytes.NewReader(body))
		var result scheduleResponse
		if e == nil {
			e = json.NewDecoder(resp.Body).Decode(&result)
			resp.Body.Close()
		}
		elapsed := time.Since(start)
		close(stop)
		w := <-done
		if e != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("request %d failed: %v", i, e)
		}
		var stats previewSearchStats
		select {
		case stats = <-statsCh:
		default:
			t.Fatal("missing optimizer stats")
		}
		for _, phase := range stats.Phases {
			if mode := os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_PORTFOLIO"); mode != "" && mode != "off" && phase.Name == "exact" {
				if len(phase.SegmentPortfolio) == 0 {
					t.Errorf("request %d: missing actual portfolio telemetry", i)
				}
				for _, sample := range phase.SegmentPortfolio {
					if sample.Workers != 4 || len(sample.Full) != 3 || len(sample.First) != 1 {
						t.Errorf("request %d: unexpected actual portfolio: %+v", i, sample)
					}
					if (mode == "lp-lite" || mode == "combined") && (sample.ConfiguredCutLevel == nil || *sample.ConfiguredCutLevel != 0) {
						t.Errorf("request %d: missing configured cut level zero: %+v", i, sample)
					}
					if mode == "quick" || mode == "combined" {
						found := map[string]bool{}
						for _, name := range sample.Full {
							found[name] = true
						}
						if !found["default_lp"] || !found["no_lp"] || !found["quick_restart"] {
							t.Errorf("request %d: wrong experimental portfolio: %+v", i, sample)
						}
					}
				}
				if mode == "combined" {
					releases := 0
					for _, sample := range phase.SegmentMemory {
						if sample.Stage == "after-release" {
							releases++
						}
					}
					if releases != len(phase.SegmentPortfolio)-1 {
						t.Errorf("request %d: solver recreation count %d vs %d searches", i, releases, len(phase.SegmentPortfolio))
					}
				}
			}
			if os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_COMPACT_FREQUENCY") == "1" && phase.Name == "exact" {
				m := phase.SegmentFrequency
				if m == nil {
					t.Errorf("request %d: missing frequency telemetry", i)
				} else {
					removed := 0
					for _, row := range []frequencyReduction{m.FixedWeekly, m.Weekly, m.Spacing} {
						if row.Original != row.Retained+row.Trivial+row.Dominated+row.SpacingImplied {
							t.Errorf("request %d: inconsistent frequency telemetry: %+v", i, row)
						}
						removed += row.Original - row.Retained
					}
					if removed <= 0 {
						t.Errorf("request %d: ineffective frequency reduction", i)
					}
				}
			}
			if os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_COMPACT_LINKS") == "1" && phase.Name == "exact" {
				m := phase.SegmentLinks
				if m == nil || m.Initial.Witnesses <= 0 || m.Initial.Equalities != m.Initial.Witnesses {
					t.Errorf("request %d: missing or ineffective link reduction telemetry: %+v", i, m)
				}
			}
			if os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_MERGE_AMO") == "1" && phase.Name == "exact" {
				m := phase.SegmentMerge
				if m == nil || m.Pairwise+m.Compulsory <= m.Merged || m.MergedTerms > m.OriginalTerms {
					t.Errorf("request %d: missing or ineffective AMO merge telemetry: %+v", i, m)
				}
			}
			for _, sample := range phase.SegmentMemory {
				if sample.Stage == "after-release" {
					releaseObserved = true
				}
			}
		}
		row := struct {
			Run, Placed, Demand int
			Seconds             float64
			Memory              candidateMemoryWindow
			Stats               previewSearchStats
		}{i, result.ScheduledCount, c.fullDemand, elapsed.Seconds(), w, stats}
		b, e := json.Marshal(row)
		if e != nil {
			t.Fatal(e)
		}
		t.Logf("HTTP_MEMORY_RUN %s", b)
		if w.Error != "" || w.Samples < 2 || w.MaxPythonCount != 1 || w.AtPythonMax.PythonRSS == 0 || stats.SolverCalls == 0 {
			t.Errorf("request %d: insufficient or unexpected child telemetry", i)
		}
		if result.ScheduledCount+result.UnscheduledCount != c.fullDemand {
			t.Fatal("mandatory count mismatch")
		}
		if result.UnscheduledCount != 0 {
			t.Errorf("request %d: incomplete %d/%d", i, result.ScheduledCount, c.fullDemand)
		}
		if elapsed > 20*time.Second {
			t.Errorf("request %d: HTTP target exceeded: %v", i, elapsed)
		}
		result.ScheduledCount -= len(c.protected)
		if e := auditLinkedProtected(c, result); e != nil {
			t.Fatalf("request %d: independent audit: %v", i, e)
		}
		if candidateDBFingerprint(t, db) != before || db.Stat().AcquiredConns() != 0 {
			t.Fatal("database changed or connection retained")
		}
		time.Sleep(time.Second)
		candidateLogIdleMemory(t, fmt.Sprintf("after-%d", i))
	}
	if os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_RELEASE_ROUND") == "1" && !releaseObserved {
		t.Error("experimental round release was not observed")
	}
	time.Sleep(5 * time.Second)
	candidateLogIdleMemory(t, "settled-5s")
}
