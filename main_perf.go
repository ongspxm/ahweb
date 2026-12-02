package main

import (
	"io"
	"net/http"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const perfWindow = 512

type perfSample struct {
	ms    float64
	bytes int
}

type perfStats struct {
	mu     sync.RWMutex
	series map[string]*perfRing
}

type perfRing struct {
	mu      sync.Mutex
	samples [perfWindow]perfSample
	next    int
	count   int
}

func (p *perfStats) add(key string, elapsed time.Duration, bytes int) {
	p.mu.RLock()
	series := p.series[key]
	p.mu.RUnlock()
	if series == nil {
		p.mu.Lock()
		if p.series == nil {
			p.series = make(map[string]*perfRing)
		}
		series = p.series[key]
		if series == nil {
			series = &perfRing{}
			p.series[key] = series
		}
		p.mu.Unlock()
	}
	series.mu.Lock()
	series.samples[series.next] = perfSample{ms: float64(elapsed) / float64(time.Millisecond), bytes: bytes}
	series.next = (series.next + 1) % len(series.samples)
	if series.count < len(series.samples) {
		series.count++
	}
	series.mu.Unlock()
}

func (p *perfStats) snapshot() map[string][]perfSample {
	p.mu.RLock()
	seriesByKey := make(map[string]*perfRing, len(p.series))
	for key, series := range p.series {
		seriesByKey[key] = series
	}
	p.mu.RUnlock()
	result := make(map[string][]perfSample, len(seriesByKey))
	for key, series := range seriesByKey {
		series.mu.Lock()
		entries := make([]perfSample, series.count)
		start := (series.next - series.count + len(series.samples)) % len(series.samples)
		for i := range entries {
			entries[i] = series.samples[(start+i)%len(series.samples)]
		}
		result[key] = entries
		series.mu.Unlock()
	}
	return result
}

func (a *app) trackAPI(path string, handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		out := &perfResponseWriter{ResponseWriter: w}
		method := r.Method
		switch method {
		case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch, http.MethodHead, http.MethodOptions:
		default:
			method = "OTHER"
		}
		defer func() { a.perf.add("endpoint:"+method+" "+path, time.Since(start), out.bytes) }()
		handler(out, r)
	}
}

type perfResponseWriter struct {
	http.ResponseWriter
	bytes int
}

func (w *perfResponseWriter) Write(data []byte) (int, error) {
	n, err := w.ResponseWriter.Write(data)
	w.bytes += n
	return n, err
}

func (w *perfResponseWriter) ReadFrom(r io.Reader) (int64, error) {
	n, err := io.Copy(w.ResponseWriter, r)
	w.bytes += int(n)
	return n, err
}

type perfRow struct {
	Name      string  `json:"name"`
	Count     int     `json:"count"`
	P50Ms     float64 `json:"p50_ms"`
	P95Ms     float64 `json:"p95_ms"`
	LastMs    float64 `json:"last_ms"`
	LastBytes int     `json:"last_bytes,omitempty"`
}

// === api endpoint
func (a *app) handlePerf(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		apiMethodNotAllowed(w)
		return
	}
	samples := a.perf.snapshot()
	groups := map[string]map[string][]perfSample{"endpoints": {}, "adapters": {}}
	totalSamples := 0
	var queue []perfSample
	for key, entries := range samples {
		totalSamples += len(entries)
		kind, name, ok := strings.Cut(key, ":")
		if !ok {
			continue
		}
		if kind == "queue" {
			queue = entries
			continue
		}
		if groups[kind+"s"] == nil {
			continue
		}
		groups[kind+"s"][name] = entries
	}
	rows := func(values map[string][]perfSample) []perfRow {
		result := make([]perfRow, 0, len(values))
		for name, entries := range values {
			if len(entries) == 0 {
				continue
			}
			ms := make([]float64, len(entries))
			for i, entry := range entries {
				ms[i] = entry.ms
			}
			sort.Float64s(ms)
			result = append(result, perfRow{
				Name: name, Count: len(entries), P50Ms: ms[(len(ms)-1)/2],
				P95Ms:  ms[max(0, (len(ms)*95+99)/100-1)],
				LastMs: entries[len(entries)-1].ms, LastBytes: entries[len(entries)-1].bytes,
			})
		}
		sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
		return result
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	queueRows := rows(map[string][]perfSample{"poll": queue})
	var queueRow perfRow
	if len(queueRows) > 0 {
		queueRow = queueRows[0]
	}
	apiWriteJSON(w, http.StatusOK, struct {
		Window     int       `json:"window"`
		Endpoints  []perfRow `json:"endpoints"`
		Adapters   []perfRow `json:"adapters"`
		PollQueue  perfRow   `json:"poll_queue_wait"`
		HeapAllocB uint64    `json:"heap_alloc_bytes"`
		Goroutines int       `json:"goroutines"`
		Samples    int       `json:"samples"`
	}{Window: perfWindow, Endpoints: rows(groups["endpoints"]), Adapters: rows(groups["adapters"]), PollQueue: queueRow, HeapAllocB: mem.HeapAlloc, Goroutines: runtime.NumGoroutine(), Samples: totalSamples})
}

// === perf fn calls
func (a *app) perfCall(kind, name string, start time.Time) {
	a.perf.add(kind+":"+name, time.Since(start), 0)
}

func (a *app) perfQueueWait(queuedAt time.Time) {
	if !queuedAt.IsZero() {
		a.perf.add("queue:poll", time.Since(queuedAt), 0)
	}
}
