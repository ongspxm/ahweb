package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ongspxm/ahweb/harness"
)

type fullPollFlagAdapter struct {
	harness.DefaultAdapter
	fullHistory bool
}

func (a *fullPollFlagAdapter) Connect(*harness.Session, bool) error { return nil }
func (a *fullPollFlagAdapter) Poll(s *harness.Session) error {
	s.Mu.Lock()
	a.fullHistory = s.DoFullHistory
	s.Mu.Unlock()
	return nil
}

func TestPollSessionForcesFullHistoryAfterEmptyPolls(t *testing.T) {
	s := &harness.Session{SessionLite: harness.SessionLite{ID: "sess", Harness: "test"}, EmptyPollCnt: 1}
	adapter := &fullPollFlagAdapter{}
	a := &app{config: appConfig{NumEmptyPollBeforeCLIReset: 0}, adapters: map[string]harness.Adapter{"test": adapter}}
	var pollJobsDone sync.WaitGroup
	pollJobsDone.Add(1)
	a.pollSession(pollJob{session: s, pollJobsDone: &pollJobsDone})
	pollJobsDone.Wait()
	if !adapter.fullHistory {
		t.Fatal("Poll did not receive the forced full-history flag")
	}
}

// ordering check, between session fns like Connect(), Poll(), etc etc
type startupAdapter struct {
	harness.DefaultAdapter
	calls    []string
	failSend bool
}

func (a *startupAdapter) Connect(*harness.Session, bool) error {
	a.calls = append(a.calls, "connect")
	return nil
}
func (a *startupAdapter) Poll(*harness.Session) error { a.calls = append(a.calls, "poll"); return nil }
func (a *startupAdapter) Rewind(*harness.Session, string) error {
	a.calls = append(a.calls, "rewind")
	return nil
}
func (a *startupAdapter) CleanUp(*harness.Session) error {
	a.calls = append(a.calls, "cleanup")
	return nil
}
func (a *startupAdapter) SendPrompt(*harness.Session) error {
	a.calls = append(a.calls, "send")
	if a.failSend {
		return errors.New("send failed")
	}
	return nil
}

func TestRewindConnectsBeforeRewind(t *testing.T) {
	s := &harness.Session{SessionLite: harness.SessionLite{ID: "sess", Harness: "test"}}
	adapter := &startupAdapter{}
	a := &app{adapters: map[string]harness.Adapter{"test": adapter}}
	pollJobsDone := &sync.WaitGroup{}
	pollJobsDone.Add(1)
	result := make(chan error, 1)
	a.pollSession(pollJob{session: s, pollJobsDone: pollJobsDone, rewindResult: result, rewindTargetMsgID: "entry"})
	pollJobsDone.Wait()
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(adapter.calls, ","); got != "connect,rewind,connect,poll" {
		t.Fatalf("calls = %s, want connect,rewind,connect,poll", got)
	}
}

func TestFirstPromptBeforePoll(t *testing.T) {
	for _, tc := range []struct {
		name               string
		first, fail, empty bool
		want               string
	}{
		{"new", true, false, false, "connect,send,poll"},
		{"existing", false, false, false, "connect,poll,send"},
		{"new send failure", true, true, false, "connect,send"},
		{"existing send failure", false, true, false, "connect,poll,send"},
		{"waiting for queue", true, false, true, "connect"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &harness.Session{SessionLite: harness.SessionLite{ID: "sess", Harness: "test"}, NeedsFirstPrompt: tc.first, QueuedMsg: "hello"}
			if tc.empty {
				s.QueuedMsg = ""
			}
			adapter := &startupAdapter{failSend: tc.fail}
			a := &app{adapters: map[string]harness.Adapter{"test": adapter}}
			var pollJobsDone sync.WaitGroup
			pollJobsDone.Add(1)
			a.pollSession(pollJob{session: s, pollJobsDone: &pollJobsDone})
			pollJobsDone.Wait()
			if got := strings.Join(adapter.calls, ","); got != tc.want {
				t.Fatalf("calls = %s, want %s", got, tc.want)
			}
			if s.NeedsFirstPrompt != (tc.first && (tc.fail || tc.empty)) || (s.QueuedMsg != "") != tc.fail {
				t.Fatalf("unexpected prompt state: first=%v queued=%q", s.NeedsFirstPrompt, s.QueuedMsg)
			}
			if tc.first && tc.fail {
				adapter.failSend = false
				var pollJobsDone sync.WaitGroup
				pollJobsDone.Add(1)
				a.pollSession(pollJob{session: s, pollJobsDone: &pollJobsDone})
				pollJobsDone.Wait()
				if got := strings.Join(adapter.calls, ","); got != "connect,send,connect,send,poll" || s.NeedsFirstPrompt || s.QueuedMsg != "" {
					t.Fatalf("first prompt retry failed: calls=%s first=%v queued=%q", got, s.NeedsFirstPrompt, s.QueuedMsg)
				}
			}
		})
	}
}

// === test for steering / sending prompt
type autoSteerTestAdapter struct {
	harness.DefaultAdapter
	busyAtSend  []bool
	steerAtSend []bool
}

func (*autoSteerTestAdapter) Connect(*harness.Session, bool) error { return nil }
func (*autoSteerTestAdapter) Poll(*harness.Session) error          { return nil }
func (a *autoSteerTestAdapter) SendPrompt(s *harness.Session) error {
	s.Mu.Lock()
	a.busyAtSend = append(a.busyAtSend, s.BusyCli)
	a.steerAtSend = append(a.steerAtSend, s.SendingShouldSteer)
	s.BusyCli = true
	s.Mu.Unlock()
	return nil
}

func TestQueuedPromptShouldSendWhenIdleOrSteered(t *testing.T) {
	for _, tc := range []struct {
		name      string
		busyCli   bool
		busyMsg   bool
		steer     bool
		wantSend  bool
		wantSteer bool
	}{
		{"idle", false, false, false, true, false},
		{"busy without steer request", true, false, false, false, false},
		{"busy with steer request", true, false, true, true, true},
		{"message busy but cli idle", false, true, false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			folder := t.TempDir()
			s := &harness.Session{SessionLite: harness.SessionLite{ID: "sess", RealPath: folder, Harness: "test"}, BusyCli: tc.busyCli}
			if tc.busyMsg {
				now := time.Now().UnixMilli()
				s.LastTimestampMs = now
				s.Events = []harness.Event{{Type: harness.EventUser, TimestampMs: now}}
			}
			adapter := &autoSteerTestAdapter{}
			a := &app{
				adapters: map[string]harness.Adapter{"test": adapter},
				models:   map[string]map[string]harness.Model{"test": {"model": {ID: "model"}}},
				sessions: map[string]map[sessionKey]*harness.Session{folder: {{harness: "test", id: s.ID}: s}},
			}
			a.lastOpened.times = make(map[string]map[string]int64)
			body, err := json.Marshal(map[string]any{"folder": folder, "sessid": s.ID, "prompt": "hello", "harness": "test", "model": "model", "steer": tc.steer})
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(a.handlePrompt))
			defer server.Close()
			res, err := server.Client().Post(server.URL+"/api/prompt", "application/json", bytes.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			responseBody, err := io.ReadAll(res.Body)
			if err != nil {
				t.Fatal(err)
			}
			if res.StatusCode != http.StatusAccepted {
				t.Fatalf("POST /api/prompt status = %d, want %d: %s", res.StatusCode, http.StatusAccepted, responseBody)
			}
			var response struct {
				Busy   bool   `json:"busy"`
				Queued string `json:"queued"`
			}
			if err := json.Unmarshal(responseBody, &response); err != nil {
				t.Fatal(err)
			}
			if !response.Busy || response.Queued != "hello" {
				t.Fatalf("prompt response = busy %v queued %q, want busy true queued hello", response.Busy, response.Queued)
			}

			var pollJobsDone sync.WaitGroup
			pollJobsDone.Add(1)
			a.pollSession(pollJob{session: s, pollJobsDone: &pollJobsDone})
			pollJobsDone.Wait()
			if sent := len(adapter.busyAtSend) != 0; sent != tc.wantSend {
				t.Fatalf("sent = %v, want %v", sent, tc.wantSend)
			}
			if tc.wantSend && adapter.busyAtSend[0] != tc.busyCli {
				t.Fatalf("BusyCli at SendPrompt = %v, want %v", adapter.busyAtSend[0], tc.busyCli)
			}
			if tc.wantSend != (s.QueuedMsg == "") || s.ShouldSteer {
				t.Fatalf("prompt state after poll = queued %q steer %v, want cleared %v", s.QueuedMsg, s.ShouldSteer, tc.wantSend)
			}
			if tc.wantSend && adapter.steerAtSend[0] != tc.wantSteer {
				t.Fatalf("steer flag at SendPrompt = %v, want %v", adapter.steerAtSend[0], tc.wantSteer)
			}
		})
	}
}
