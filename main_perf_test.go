package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPerfReportsEndpointAdapterAndQueueSamples(t *testing.T) {
	a := &app{}
	endpoint := a.trackAPI("/api/status", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	a.perfCall("adapter", "pi.Poll", time.Now().Add(-time.Millisecond))
	a.perfQueueWait(time.Now().Add(-time.Millisecond))
	mux := http.NewServeMux()
	mux.HandleFunc("/api/status", endpoint)
	mux.HandleFunc("/api/perf", a.handlePerf)
	server := httptest.NewServer(mux)
	defer server.Close()
	if response, err := http.Get(server.URL + "/api/status"); err != nil {
		t.Fatal(err)
	} else {
		response.Body.Close()
	}

	response, err := http.Get(server.URL + "/api/perf")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Endpoints []perfRow `json:"endpoints"`
		Adapters  []perfRow `json:"adapters"`
		PollQueue perfRow   `json:"poll_queue_wait"`
	}
	if err := json.Unmarshal(data, &body); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || len(body.Endpoints) != 1 || body.Endpoints[0].Name != "GET /api/status" || body.Endpoints[0].LastBytes != 2 {
		t.Fatalf("endpoint metrics = %d %s %+v", response.StatusCode, data, body.Endpoints)
	}
	if len(body.Adapters) != 1 || body.Adapters[0].Name != "pi.Poll" || body.PollQueue.Count != 1 {
		t.Fatalf("adapter/queue metrics = %+v / %+v", body.Adapters, body.PollQueue)
	}
}
