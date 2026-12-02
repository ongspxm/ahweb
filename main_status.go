package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
	"time"

	"os/exec"

	"golang.org/x/mod/semver"
)

func (a *app) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		apiMethodNotAllowed(w)
		return
	}

	// list models (parallel)
	modelsResult := make(chan struct{})
	go func() {
		a.loadModels()
		close(modelsResult)
	}()

	// get update version (parallel)
	type updateResult struct {
		version, latest, notice string
		failed                  bool
	}
	updateResultChan := make(chan updateResult, 1)
	go func() {
		version, latest, notice, failed := checkUpdateNotice(&http.Client{Timeout: 3 * time.Second})
		updateResultChan <- updateResult{version, latest, notice, failed}
	}()

	type statusHarness struct {
		Name      string `json:"name"`
		Available bool   `json:"available"`
		Reason    string `json:"reason,omitempty"`
	}
	type statusWorktree struct {
		Path     string `json:"path"`
		Branch   string `json:"branch"`
		Sessions int    `json:"sessions"`
	}
	type statusProject struct {
		Root      string           `json:"root"`
		Error     string           `json:"error,omitempty"`
		Worktrees []statusWorktree `json:"worktrees"`
	}
	type statusCLI struct {
		Folder string `json:"folder"`
		PID    int    `json:"pid"`
	}

	// list adapters
	a.mu.Lock()
	roots := strings.FieldsFunc(a.config.GitRootRealDirs, func(r rune) bool { return r == '\n' || r == '\r' })
	pollStatus := a.pollStatus
	if pollStatus == "" {
		pollStatus = "poll.session 0"
	}
	sessionCounts := make(map[string]int, len(a.sessions))
	for folder, sessions := range a.sessions {
		sessionCounts[folder] = len(sessions)
	}
	harnesses := make([]statusHarness, 0, len(a.adapters)+len(a.unavailableAdapters))
	for name := range a.adapters {
		harnesses = append(harnesses, statusHarness{Name: name, Available: true})
	}
	for name, reason := range a.unavailableAdapters {
		harnesses = append(harnesses, statusHarness{Name: name, Available: false, Reason: reason})
	}
	a.mu.Unlock()
	sort.Slice(harnesses, func(i, j int) bool { return harnesses[i].Name < harnesses[j].Name })

	// list cli sessions
	a.cliMu.Lock()
	activeCLI := make([]statusCLI, 0, len(a.cliSessions))
	for folder, session := range a.cliSessions {
		session.mu.Lock()
		if !session.closed && session.cmd.Process != nil {
			activeCLI = append(activeCLI, statusCLI{Folder: folder, PID: session.cmd.Process.Pid})
		}
		session.mu.Unlock()
	}
	a.cliMu.Unlock()
	sort.Slice(activeCLI, func(i, j int) bool { return activeCLI[i].Folder < activeCLI[j].Folder })

	// list projects
	projects := make([]statusProject, 0, len(roots))
	for _, root := range roots {
		project := statusProject{Root: root, Worktrees: []statusWorktree{}}
		dirs, err := gitDirs(root, false)
		if err != nil {
			project.Error = err.Error()
		} else {
			for _, dir := range dirs {
				project.Worktrees = append(project.Worktrees, statusWorktree{
					Path: dir.Dirname, Branch: dir.Branch, Sessions: sessionCounts[dir.Dirname],
				})
			}
		}
		projects = append(projects, project)
	}

	<-modelsResult
	update := <-updateResultChan
	apiWriteJSON(w, http.StatusOK, struct {
		Version           string          `json:"version"`
		Latest            string          `json:"latest"`
		Update            string          `json:"update"`
		UpdateCommand     string          `json:"update_command"`
		UpdateCheckFailed bool            `json:"update_check_failed"`
		PollStatus        string          `json:"poll_status"`
		ActiveCLI         []statusCLI     `json:"active_cli"`
		Harnesses         []statusHarness `json:"harnesses"`
		Projects          []statusProject `json:"projects"`
	}{Version: update.version, Latest: update.latest, Update: update.notice, UpdateCommand: updateCommand, UpdateCheckFailed: update.failed, PollStatus: pollStatus, ActiveCLI: activeCLI, Harnesses: harnesses, Projects: projects})
}

const (
	updateCheckURL = "https://proxy.golang.org/github.com/ongspxm/ahweb/@latest"
	updateCommand  = "go install github.com/ongspxm/ahweb@latest && ahweb restart"
)

func checkUpdateNotice(client *http.Client) (current, latest, notice string, failed bool) {
	info, ok := debug.ReadBuildInfo()
	current = "unknown"
	if ok && info.Main.Version != "" {
		current = info.Main.Version
	}
	resp, err := client.Get(updateCheckURL)
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			err = fmt.Errorf("update service returned %s", resp.Status)
		} else {
			var fetched struct {
				Version string `json:"Version"`
			}
			if err = json.NewDecoder(resp.Body).Decode(&fetched); err == nil {
				latest = fetched.Version
			}
		}
	}
	if !semver.IsValid(latest) {
		latest = "(error)"
		err = fmt.Errorf("invalid latest version %q", latest)
	}
	return current, latest, formatUpdateNotice(current, latest), err != nil || !semver.IsValid(current)
}

func formatUpdateNotice(current, latest string) string {
	if !semver.IsValid(current) || !semver.IsValid(latest) || semver.Compare(latest, current) <= 0 {
		return ""
	}
	return fmt.Sprintf("Update available: %s.", latest)
}

func (a *app) handleUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		apiMethodNotAllowed(w)
		return
	}
	exe, err := os.Executable()
	if err != nil {
		apiWriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	cmd := exec.Command("go", "install", "github.com/ongspxm/ahweb@latest")
	cmd.Env = append(os.Environ(), "GOBIN="+filepath.Dir(exe))
	if err := cmd.Start(); err != nil {
		apiWriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	go func() {
		if err := cmd.Wait(); err != nil {
			log.Printf("update go install failed: %v", err)
			return
		}
		if err := serviceRestart(); errors.Is(err, errNotInstalled) {
			log.Printf("update installed new binary at %s; service not installed, restart manually", exe)
		} else if err != nil {
			log.Printf("update restart failed: %v", err)
		}
	}()
	apiWriteJSON(w, http.StatusAccepted, map[string]string{"status": "update started"})
}
