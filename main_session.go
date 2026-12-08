package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ongspxm/ahweb/harness"
)

func (a *app) lastOpenedAt(realFolder, sessID string) int64 {
	a.lastOpened.Lock()
	defer a.lastOpened.Unlock()
	if a.lastOpened.times == nil {
		a.lastOpened.times = make(map[string]map[string]int64)
	}
	if a.lastOpened.times[realFolder] == nil {
		a.lastOpened.times[realFolder] = make(map[string]int64)
	}
	if a.lastOpened.times[realFolder][sessID] == 0 {
		a.lastOpened.times[realFolder][sessID] = a.serverStartTimestampMs
	}
	return a.lastOpened.times[realFolder][sessID]
}

func (a *app) setLastOpened(realFolder, sessID string) {
	a.lastOpened.Lock()
	defer a.lastOpened.Unlock()
	if a.lastOpened.times == nil {
		a.lastOpened.times = make(map[string]map[string]int64)
	}
	if a.lastOpened.times[realFolder] == nil {
		a.lastOpened.times[realFolder] = make(map[string]int64)
	}
	a.lastOpened.times[realFolder][sessID] = time.Now().UnixMilli()
}

// utils
func (a *app) sessionLocked(folder, harnessName, sessID string) *harness.Session {
	// this has to be called when the a.mu is locked
	return a.sessions[folder][sessionKey{harness: harnessName, id: sessID}]
}
func (a *app) listFolderSessions(folder string) error {
	var listErrors []error
	for name, adapter := range a.adapters {
		started := time.Now()
		listed, err := adapter.ListSessions(folder)
		a.perfCall("adapter", name+".ListSessions", started)
		if err != nil {
			log.Printf("adapter.list(%s, %s) failed: %v", name, folder, err)
			listErrors = append(listErrors, fmt.Errorf("%s: %w", name, err))
			continue
		}
		a.mu.Lock()
		if a.sessions[folder] == nil {
			a.sessions[folder] = make(map[sessionKey]*harness.Session)
		}
		for _, s := range listed {
			key := sessionKey{harness: s.Harness, id: s.ID}
			if existing := a.sessions[folder][key]; existing != nil {
				// Keep identity fields immutable; poll workers read them without s.Mu.
				existing.Mu.Lock()
				if existing.IsDeleting || existing.IsDeleted {
					existing.Mu.Unlock()
					continue
				}
				if s.FirstUserMsg != "" {
					existing.FirstUserMsg = s.FirstUserMsg
				}
				existing.LastTimestampMs = s.LastTimestampMs
				existing.ParentSessID = s.ParentSessID
				if s.ReadOnly {
					existing.ReadOnly = true
				}
				existing.Mu.Unlock()
			} else {
				a.sessions[folder][key] = &harness.Session{SessionLite: s}
			}
		}
		a.mu.Unlock()
	}
	return errors.Join(listErrors...)
}

func sessionName(s harness.SessionLite) string {
	name := []rune(strings.TrimSpace(s.FirstUserMsg))
	if len(name) > 140 {
		name = name[:140]
	}
	return string(name)
}

// handle fns
func (a *app) handleList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		apiMethodNotAllowed(w)
		return
	}
	realFolder, err := getAbsPath(r.URL.Query().Get("folder"))
	if err != nil {
		apiWriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	a.listFolderSessions(realFolder)

	type apiSession struct {
		SessID        string `json:"sessid"`
		Name          string `json:"name"`
		LastTimestamp int64  `json:"last_timestamp"`
		LastOpened    int64  `json:"last_opened"`
		Harness       string `json:"harness"`
		Busy          bool   `json:"busy"`
		ParentSessID  string `json:"parent_sessid,omitempty"`
	}
	response := struct {
		Folder   string       `json:"folder"`
		Sessions []apiSession `json:"sessions"`
	}{Folder: realFolder}
	a.mu.Lock()
	for _, value := range a.sessions[realFolder] {
		s := value
		busy := s.GetIsBusy()
		s.Mu.Lock()
		lite := s.SessionLite
		s.Mu.Unlock()
		response.Sessions = append(response.Sessions, apiSession{
			SessID: lite.ID, Name: sessionName(lite), Harness: lite.Harness, Busy: busy, LastTimestamp: lite.LastTimestampMs, LastOpened: a.lastOpenedAt(realFolder, lite.ID), ParentSessID: lite.ParentSessID})
	}
	a.mu.Unlock()
	sort.Slice(response.Sessions, func(i, j int) bool {
		a, b := response.Sessions[i].LastTimestamp, response.Sessions[j].LastTimestamp
		if a == 0 || b == 0 {
			return a == 0 && b != 0
		}
		return a > b
	})
	apiWriteJSON(w, http.StatusOK, response)
}

func (a *app) handleEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		apiMethodNotAllowed(w)
		return
	}
	folder, err := getAbsPath(r.URL.Query().Get("folder"))
	if err != nil {
		apiWriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	sessID := strings.TrimSpace(r.URL.Query().Get("sessid"))
	if sessID == "" {
		apiWriteError(w, http.StatusBadRequest, "sessid is required")
		return
	}
	harnessName := strings.TrimSpace(r.URL.Query().Get("harness"))
	if harnessName == "" {
		apiWriteError(w, http.StatusBadRequest, "harness is required")
		return
	}
	startFrom := int64(0)
	if raw := strings.TrimSpace(r.URL.Query().Get("start_from")); raw != "" {
		startFrom, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || startFrom < -1 {
			apiWriteError(w, http.StatusBadRequest, "invalid start_from")
			return
		}
	}

	opened, err := strconv.ParseBool(r.URL.Query().Get("opened"))
	if err != nil && r.URL.Query().Get("opened") != "" {
		apiWriteError(w, http.StatusBadRequest, "invalid opened")
		return
	}
	a.mu.Lock()
	s := a.sessionLocked(folder, harnessName, sessID)
	a.mu.Unlock()
	if s == nil {
		apiWriteError(w, http.StatusNotFound, "session not found")
		return
	}
	if opened {
		a.setLastOpened(folder, sessID)
	}
	lastOpened := a.lastOpenedAt(folder, sessID)

	if startFrom == -1 {
		s.Mu.Lock()
		s.DoFullHistory = true
		if s.DoneFullHistory == nil {
			s.DoneFullHistory = make(chan struct{})
		}
		done := s.DoneFullHistory
		s.Mu.Unlock()
		select {
		case <-done:
		case <-r.Context().Done():
			return
		}
	}

	s.Mu.Lock()
	busy := s.GetIsBusyLocked()
	tstamp := s.LastTimestampMs
	type apiEvent struct {
		harness.Event
		Seq int64 `json:"seq"`
	}
	events := make([]apiEvent, 0, len(s.Events))
	for i, event := range s.Events {
		if int64(i) >= startFrom {
			events = append(events, apiEvent{Event: event, Seq: int64(i)})
		}
	}
	queued := s.QueuedMsg
	queuedImages := s.QueuedImages
	name := sessionName(s.SessionLite)
	stats := s.GetStatsMapLocked()
	s.Mu.Unlock()

	apiWriteJSON(w, http.StatusOK, map[string]any{"sessid": sessID, "name": name, "events": events, "busy": busy, "queued": queued, "queued_images": queuedImages, "stats": stats, "tstamp": tstamp, "last_opened": lastOpened})
}

func (a *app) handleRewind(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		apiMethodNotAllowed(w)
		return
	}
	q := r.URL.Query()
	folder, err := getAbsPath(q.Get("folder"))
	if err != nil {
		apiWriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	sessID, harnessName, rewindID := strings.TrimSpace(q.Get("sessid")), strings.TrimSpace(q.Get("harness")), strings.TrimSpace(q.Get("rewind_id"))
	if sessID == "" || harnessName == "" || rewindID == "" {
		apiWriteError(w, http.StatusBadRequest, "sessid, harness, and rewind_id are required")
		return
	}

	// chk that we can perform rewind
	a.mu.Lock()
	s := a.sessionLocked(folder, harnessName, sessID)
	adapter := a.adapters[harnessName]
	a.mu.Unlock()
	if s == nil {
		apiWriteError(w, http.StatusNotFound, "session not found")
		return
	}
	if adapter == nil {
		apiWriteError(w, http.StatusBadRequest, "unsupported harness")
		return
	}
	if a.pollJobs == nil {
		apiWriteError(w, http.StatusServiceUnavailable, "poll workers are not running")
		return
	}
	s.Mu.Lock()
	if s.IsRewinding || !s.GetCanRewindLocked() {
		s.Mu.Unlock()
		apiWriteError(w, http.StatusConflict, "cannot rewind a busy session")
		return
	}

	// find the rewind target and send rewind polljob over
	var prompt string
	var promptImages []string
	found := false
	for _, event := range s.Events {
		if event.RewindID == rewindID && event.Type == harness.EventUser {
			prompt, promptImages, found = event.Content, append([]string{}, event.Images...), true
			break
		}
	}
	if !found {
		s.Mu.Unlock()
		apiWriteError(w, http.StatusBadRequest, "rewind user event not found")
		return
	}
	s.IsRewinding = true
	s.Mu.Unlock()
	result, done := make(chan error, 1), &sync.WaitGroup{}
	done.Add(1)
	select {
	case a.pollJobs <- pollJob{session: s, pollJobsDone: done, rewindResult: result, rewindTargetMsgID: rewindID, queuedAt: time.Now()}:
	case <-r.Context().Done():
		done.Done()
		s.Mu.Lock()
		s.IsRewinding = false
		s.Mu.Unlock()
		return
	}

	// rewind poll job is done
	select {
	case err = <-result:
		done.Wait()
	case <-r.Context().Done():
		return
	}
	if err != nil {
		apiWriteError(w, http.StatusBadGateway, err.Error())
		return
	}
	s.Mu.Lock()
	defer s.Mu.Unlock()
	type apiEvent struct {
		harness.Event
		Seq int64 `json:"seq"`
	}
	events := make([]apiEvent, 0, len(s.Events))
	for i, event := range s.Events {
		events = append(events, apiEvent{Event: event, Seq: int64(i)})
	}
	stats := s.GetStatsMapLocked()
	busy := s.GetIsBusyLocked()
	apiWriteJSON(w, http.StatusOK, map[string]any{"sessid": sessID, "prompt": prompt, "prompt_images": promptImages, "name": sessionName(s.SessionLite), "events": events, "busy": busy, "queued": s.QueuedMsg, "queued_images": s.QueuedImages, "stats": stats, "tstamp": s.LastTimestampMs})
}

func (a *app) handleStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		apiMethodNotAllowed(w)
		return
	}
	folder, err := getAbsPath(r.URL.Query().Get("folder"))
	if err != nil {
		apiWriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	sessID := strings.TrimSpace(r.URL.Query().Get("sessid"))
	if sessID == "" {
		apiWriteError(w, http.StatusBadRequest, "sessid is required")
		return
	}
	harnessName := strings.TrimSpace(r.URL.Query().Get("harness"))
	if harnessName == "" {
		apiWriteError(w, http.StatusBadRequest, "harness is required")
		return
	}
	a.mu.Lock()
	s := a.sessionLocked(folder, harnessName, sessID)
	a.mu.Unlock()
	if s == nil {
		apiWriteError(w, http.StatusNotFound, "session not found")
		return
	}
	s.Mu.Lock()
	if s.IsDeleted || s.IsDeleting || s.IsStopping || s.IsRewinding {
		s.Mu.Unlock()
		apiWriteError(w, http.StatusConflict, "session is being deleted, stopped, or rewound")
		return
	}
	s.IsStopping = true
	s.Mu.Unlock()
	if err := a.adapters[s.Harness].Stop(s); err != nil {
		log.Printf("session.stop failed: sessid=%s error=%v", sessID, err)
		s.OpMu.Lock()
		_ = a.adapters[s.Harness].CleanUp(s)
		s.OpMu.Unlock()
		s.Mu.Lock()
		s.IsStopping = false
		s.Mu.Unlock()
		apiWriteError(w, http.StatusBadGateway, err.Error())
		return
	}
	s.Mu.Lock()
	s.IsStopping = false
	queued := s.SendingMsg
	if queued != "" && s.QueuedMsg != "" {
		queued += "\n"
	}
	queued += s.QueuedMsg
	queuedImages := append(append([]string{}, s.SendingImages...), s.QueuedImages...)
	s.QueuedMsg = ""
	s.QueuedImages = nil
	s.ShouldSteer = false
	s.SendingShouldSteer, s.SendingMsg, s.SendingImages = false, "", nil
	s.BusyMsg, s.BusyCli = false, false
	s.Mu.Unlock()
	apiWriteJSON(w, http.StatusOK, map[string]any{"sessid": sessID, "busy": s.GetIsBusy(), "queued": queued, "queued_images": queuedImages})
}

func (a *app) handleUnqueue(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		apiMethodNotAllowed(w)
		return
	}
	folder, err := getAbsPath(r.URL.Query().Get("folder"))
	if err != nil {
		apiWriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	sessID := strings.TrimSpace(r.URL.Query().Get("sessid"))
	if sessID == "" {
		apiWriteError(w, http.StatusBadRequest, "sessid is required")
		return
	}
	harnessName := strings.TrimSpace(r.URL.Query().Get("harness"))
	if harnessName == "" {
		apiWriteError(w, http.StatusBadRequest, "harness is required")
		return
	}
	a.mu.Lock()
	s := a.sessionLocked(folder, harnessName, sessID)
	a.mu.Unlock()
	if s == nil {
		apiWriteError(w, http.StatusNotFound, "session not found")
		return
	}
	s.Mu.Lock()
	if s.IsDeleted || s.IsDeleting || s.IsStopping {
		s.Mu.Unlock()
		apiWriteError(w, http.StatusConflict, "session is being deleted or stopped")
		return
	}
	queued, queuedImages := s.QueuedMsg, append([]string{}, s.QueuedImages...)
	s.QueuedMsg, s.QueuedImages = "", nil
	s.ShouldSteer = false
	s.Mu.Unlock()
	apiWriteJSON(w, http.StatusOK, map[string]any{"sessid": sessID, "busy": s.GetIsBusy(), "queued": queued, "queued_images": queuedImages})
}

func (a *app) handlePrompt(w http.ResponseWriter, r *http.Request) {
	// handling api params
	if r.Method != http.MethodPost {
		apiMethodNotAllowed(w)
		return
	}
	var req struct {
		Folder    string   `json:"folder"`
		SessID    string   `json:"sessid"`
		Prompt    string   `json:"prompt"`
		Harness   string   `json:"harness"`
		Model     string   `json:"model"`
		Reasoning string   `json:"reasoning"`
		Images    []string `json:"images"`
		Steer     bool     `json:"steer"`
	}
	a.mu.Lock()
	maxImageBytes, maxPromptImages := int64(a.config.MaxImageMB)*(1<<20), a.config.MaxPromptImages
	a.mu.Unlock()
	r.Body = http.MaxBytesReader(w, r.Body, int64(maxPromptImages)*(maxImageBytes*4/3+256)+1<<20)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			apiWriteError(w, http.StatusRequestEntityTooLarge, "request too large")
		} else {
			apiWriteError(w, http.StatusBadRequest, "invalid request body")
		}
		return
	}
	req.Harness = strings.TrimSpace(req.Harness)
	if req.Harness == "" {
		apiWriteError(w, http.StatusBadRequest, "harness is required")
		return
	}
	if len(req.Images) > maxPromptImages {
		apiWriteError(w, http.StatusBadRequest, "too many images")
		return
	}
	for _, uri := range req.Images {
		img, err := harness.ParseImage(uri)
		if err != nil {
			apiWriteError(w, http.StatusBadRequest, "invalid image")
			return
		}
		data, err := base64.StdEncoding.DecodeString(img.Data)
		if err != nil {
			apiWriteError(w, http.StatusBadRequest, "invalid image data")
			return
		}
		if int64(len(data)) > maxImageBytes {
			apiWriteError(w, http.StatusRequestEntityTooLarge, "image too large")
			return
		}
	}
	folder, err := getAbsPath(req.Folder)
	if err != nil {
		apiWriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(req.Prompt) == "" {
		apiWriteError(w, http.StatusBadRequest, "prompt is required")
		return
	}
	if strings.TrimSpace(req.Model) == "" {
		apiWriteError(w, http.StatusBadRequest, "model is required")
		return
	}
	// get correct sess; create one when no session is selected.
	harnessName := req.Harness
	a.mu.Lock()
	if a.adapters[harnessName] == nil {
		a.mu.Unlock()
		apiWriteError(w, http.StatusBadRequest, "unsupported harness")
		return
	}
	var s *harness.Session
	if strings.TrimSpace(req.SessID) != "" {
		s = a.sessionLocked(folder, harnessName, req.SessID)
	} else {
		idBytes := make([]byte, 16)
		if _, err := rand.Read(idBytes); err != nil {
			a.mu.Unlock()
			apiWriteError(w, http.StatusInternalServerError, "could not create session")
			return
		}
		id := hex.EncodeToString(idBytes)
		s = &harness.Session{SessionLite: harness.SessionLite{ID: id, RealPath: folder, Harness: harnessName}, NeedsFirstPrompt: true}
		if a.sessions[folder] == nil {
			a.sessions[folder] = make(map[sessionKey]*harness.Session)
		}
		a.sessions[folder][sessionKey{harness: harnessName, id: id}] = s
	}
	a.mu.Unlock()
	if s == nil {
		apiWriteError(w, http.StatusNotFound, "session not found")
		return
	}
	var model *harness.Model
	a.mu.Lock()
	cached, ok := a.models[s.Harness][req.Model]
	a.mu.Unlock()
	if !ok {
		apiWriteError(w, http.StatusBadRequest, "unknown model")
		return
	}
	model = &cached
	if req.Reasoning != "" {
		valid := false
		for _, level := range model.Reasoning {
			valid = valid || level == req.Reasoning
		}
		if !valid {
			apiWriteError(w, http.StatusBadRequest, "invalid reasoning level")
			return
		}
	}

	// update the QueuedMsg + other stuff
	s.Mu.Lock()
	if s.IsDeleted || s.IsDeleting || s.IsStopping || s.IsRewinding {
		s.Mu.Unlock()
		apiWriteError(w, http.StatusConflict, "session is being deleted, stopped, or rewound")
		return
	}
	if s.ReadOnly {
		parentID := s.ParentSessID
		s.Mu.Unlock()
		msg := "session is read-only and does not accept direct messages"
		if parentID != "" {
			msg += "; prompt its parent session instead"
		}
		apiWriteError(w, http.StatusConflict, msg)
		return
	}
	if s.QueuedMsg != "" && strings.TrimSpace(req.Prompt) != "" {
		s.QueuedMsg += "\n"
	}
	s.QueuedMsg += strings.TrimSpace(req.Prompt)
	s.QueuedImages = append(s.QueuedImages, req.Images...)
	s.ShouldSteer = s.ShouldSteer || req.Steer
	s.PromptModel, s.PromptReasoning = model, req.Reasoning
	queued, queuedImages := s.QueuedMsg, append([]string{}, s.QueuedImages...)
	s.Mu.Unlock()
	a.setLastOpened(folder, s.ID)
	apiWriteJSON(w, http.StatusAccepted, map[string]any{"sessid": s.ID, "harness": s.Harness, "queued": queued, "queued_images": queuedImages, "busy": s.GetIsBusy()})
}

func (a *app) loadModels() {
	type modelResult struct {
		name   string
		models map[string]harness.Model
		err    error
	}
	results := make(chan modelResult, len(a.adapters))
	for name, adapter := range a.adapters {
		go func(name string, adapter harness.Adapter) {
			models, err := adapter.GetModels()
			results <- modelResult{name: name, models: models, err: err}
		}(name, adapter)
	}
	loaded := make([]modelResult, 0, len(a.adapters))
	for range a.adapters {
		result := <-results
		if result.err != nil {
			log.Printf("adapter.models(%s) failed: %v", result.name, result.err)
		}
		loaded = append(loaded, result)
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	for _, result := range loaded {
		if result.err != nil {
			delete(a.models, result.name)
			continue
		}
		if a.models == nil {
			a.models = make(map[string]map[string]harness.Model)
		}
		a.models[result.name] = result.models
	}
}

func (a *app) handleModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		apiMethodNotAllowed(w)
		return
	}
	a.mu.Lock()
	needsLoad := len(a.models) == 0
	a.mu.Unlock()
	if needsLoad {
		a.loadModels()
	}
	result := make(map[string]map[string][]string, len(a.adapters))
	a.mu.Lock()
	for name, models := range a.models {
		entry := make(map[string][]string, len(models))
		for modelID, model := range models {
			reasoning := model.Reasoning
			if reasoning == nil {
				reasoning = []string{}
			}
			entry[modelID] = reasoning
		}
		result[name] = entry
	}
	a.mu.Unlock()
	apiWriteJSON(w, http.StatusOK, result)
}
