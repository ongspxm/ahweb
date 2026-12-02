package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCheckUpdateShouldReportDevBuild(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"Version":"v9.9.9"}`)),
		}, nil
	})}
	version, latest, notice, failed := checkUpdateNotice(client)
	if version != "(devel)" {
		t.Skipf("test binary version = %q, want development build", version)
	}
	if latest != "v9.9.9" {
		t.Fatalf("latest = %q, want v9.9.9", latest)
	}
	if notice != "" || !failed {
		t.Fatalf("development build check = (%q, %t), want no notice and failure", notice, failed)
	}
}

func TestCheckUpdateShouldReportLatestError(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("network down")
	})}
	_, latest, notice, failed := checkUpdateNotice(client)
	if latest != "(error)" {
		t.Fatalf("latest = %q, want (error)", latest)
	}
	if notice != "" || !failed {
		t.Fatalf("check = (%q, %t), want no notice and failure", notice, failed)
	}
}

func TestStatusAPIShouldIncludeUpdateCheckFields(t *testing.T) {
	a := &app{cliSessions: map[string]*cliSession{
		"/work/active": {cmd: &exec.Cmd{Process: &os.Process{Pid: 123}}},
		"/work/closed": {cmd: &exec.Cmd{Process: &os.Process{Pid: 456}}, closed: true},
	}}
	res := testRequest(a.handleStatus, http.MethodGet, "/api/status", "")
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", res.Code, http.StatusOK)
	}
	var body struct {
		Latest            string `json:"latest"`
		UpdateCheckFailed *bool  `json:"update_check_failed"`
		UpdateCommand     string `json:"update_command"`
		Update            string `json:"update"`
		ActiveCLI         []struct {
			Folder string `json:"folder"`
			PID    int    `json:"pid"`
		} `json:"active_cli"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Latest == "" {
		t.Fatal("response is missing latest")
	}
	if body.UpdateCheckFailed == nil {
		t.Fatal("response is missing update_check_failed")
	}
	if body.UpdateCommand != "go install github.com/ongspxm/ahweb@latest && ahweb restart" {
		t.Fatalf("update_command = %q", body.UpdateCommand)
	}
	if len(body.ActiveCLI) != 1 || body.ActiveCLI[0].Folder != "/work/active" || body.ActiveCLI[0].PID != 123 {
		t.Fatalf("active_cli = %+v, want active shell only", body.ActiveCLI)
	}
	if body.Update != "" {
		if !strings.HasPrefix(body.Update, "Update available: ") {
			t.Fatalf("update = %q, want availability notice", body.Update)
		}
		if strings.Contains(body.Update, body.UpdateCommand) {
			t.Fatalf("update = %q, should not contain update_command", body.Update)
		}
	}
}

func TestFormatUpdateNotice(t *testing.T) {
	tests := []struct {
		name    string
		current string
		latest  string
		want    string
	}{
		{name: "newer release", current: "v1.2.3", latest: "v1.2.4", want: "Update available: v1.2.4."},
		{name: "equal versions", current: "v1.2.3", latest: "v1.2.3", want: ""},
		{name: "older latest", current: "v1.2.4", latest: "v1.2.3", want: ""},
		{name: "invalid current", current: "invalid", latest: "v1.2.4", want: ""},
		{name: "empty current", current: "", latest: "v1.2.4", want: ""},
		{name: "invalid latest", current: "v1.2.3", latest: "invalid", want: ""},
		{name: "empty latest", current: "v1.2.3", latest: "", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatUpdateNotice(tt.current, tt.latest); got != tt.want {
				t.Fatalf("formatUpdateNotice(%q, %q) = %q, want %q", tt.current, tt.latest, got, tt.want)
			}
		})
	}
}
