package grok

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/ongspxm/ahweb/harness"
	"github.com/ongspxm/ahweb/internal/processgroup"
)

// === adapter admin fns

type Adapter struct {
	harness.DefaultAdapter
	mu                sync.Mutex
	conns             map[string]map[string]*conn
	harnessIDToSessID map[string]map[string]string
	sessIDToHarnessID map[string]map[string]string

	// grok dun have direct access to childID, but the sessions do list child sess
	// so we populate this map so that we can use it later to identify parentID
	childRefsByFolder map[string]map[string]childRef
	modelMu           sync.RWMutex
	contextSizes      map[string]int64
}

type childRef struct {
	childID  string
	parentID string
	title    string
}

type conn struct {
	mu                sync.Mutex
	harnessID         string
	isExistingSession bool
	isChildSession    bool
	isClosing         bool

	nextAcpID int64
	pendingMu sync.Mutex
	pending   map[int64]chan acpResult

	cmd     *exec.Cmd
	stdin   io.WriteCloser
	stderr  bytes.Buffer
	writeMu sync.Mutex
	procErr error

	cmdDone        chan struct{}
	promptDone     chan struct{}
	isPromptActive bool

	activeModel      string
	activeReasoning  string
	modelContextSize int64

	seedingHistoricalUsage bool
	historicalUsage        usage
	currentAcpUsage        usage

	events     []harness.Event
	pendingErr []harness.Event
}

type acpResult struct {
	message map[string]any
	err     error
}

type usage struct {
	input, output, cacheRead, cacheWrite int64
	costTicks                            int64
}

func (a *Adapter) Ready() error {
	if _, err := exec.LookPath("grok"); err != nil {
		return fmt.Errorf("Grok Build CLI is not installed: %w", err)
	}
	a.mu.Lock()
	if a.harnessIDToSessID == nil {
		a.harnessIDToSessID = make(map[string]map[string]string)
	}
	if a.sessIDToHarnessID == nil {
		a.sessIDToHarnessID = make(map[string]map[string]string)
	}
	if a.conns == nil {
		a.conns = make(map[string]map[string]*conn)
	}
	if a.childRefsByFolder == nil {
		a.childRefsByFolder = make(map[string]map[string]childRef)
	}

	a.mu.Unlock()
	return nil
}

func (a *Adapter) GetModels() (map[string]harness.Model, error) {
	if err := a.Ready(); err != nil {
		return nil, err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("could not get working directory for Grok model catalog: %w", err)
	}
	messages, err := runACP(cwd, []any{map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": 1, "clientCapabilities": map[string]any{}}}})
	if err != nil {
		return nil, fmt.Errorf("could not initialize Grok ACP: %w", err)
	}
	var initialize map[string]any
	for _, message := range messages {
		if number(message["id"]) == 1 {
			initialize = message
			break
		}
	}
	if initialize == nil {
		return nil, errors.New("Grok ACP returned no model catalog")
	}
	if responseErr := initialize["error"]; responseErr != nil {
		return nil, fmt.Errorf("Grok ACP initialize failed: %s", rawContent(responseErr))
	}

	result, _ := initialize["result"].(map[string]any)
	meta, _ := result["_meta"].(map[string]any)
	modelState, _ := meta["modelState"].(map[string]any)
	items, _ := modelState["availableModels"].([]any)
	models := make(map[string]harness.Model)
	contextSizes := make(map[string]int64)
	for _, raw := range items {
		item, _ := raw.(map[string]any)
		modelID := mapString(item, "modelId")
		if modelID == "" {
			continue
		}
		model := harness.Model{Harness: "grok", ID: modelID}
		itemMeta, _ := item["_meta"].(map[string]any)
		efforts, _ := itemMeta["reasoningEfforts"].([]any)
		for _, rawEffort := range efforts {
			effort, _ := rawEffort.(map[string]any)
			value := mapString(effort, "value", "id")
			if value != "" {
				model.Reasoning = append(model.Reasoning, value)
			}
		}
		models[modelID] = model
		contextSizes[modelID] = number(itemMeta["totalContextTokens"])
	}
	if len(models) == 0 {
		return nil, errors.New("Grok ACP returned no models")
	}

	a.modelMu.Lock()
	a.contextSizes = contextSizes
	a.modelMu.Unlock()
	return models, nil
}

func (a *Adapter) ListSessions(realFolder string) ([]harness.SessionLite, error) {
	if err := a.Ready(); err != nil {
		return nil, err
	}
	if a.harnessIDToSessID[realFolder] == nil {
		a.harnessIDToSessID[realFolder] = make(map[string]string)
	}
	if a.sessIDToHarnessID[realFolder] == nil {
		a.sessIDToHarnessID[realFolder] = make(map[string]string)
	}
	if a.childRefsByFolder[realFolder] == nil {
		a.childRefsByFolder[realFolder] = make(map[string]childRef)
	}

	requests := []any{
		map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": 1, "clientCapabilities": map[string]any{}}},
		map[string]any{"jsonrpc": "2.0", "id": 2, "method": "session/list", "params": map[string]any{"cwd": realFolder}},
	}
	messages, err := runACP(realFolder, requests)
	if err != nil {
		return nil, fmt.Errorf("could not list Grok sessions: %w", err)
	}
	var items []any
	listed := false
	for _, message := range messages {
		if number(message["id"]) != 2 {
			continue
		}
		if responseErr, _ := message["error"].(map[string]any); responseErr != nil {
			return nil, fmt.Errorf("could not list Grok sessions: %s", mapString(responseErr, "message"))
		}
		result, _ := message["result"].(map[string]any)
		items, _ = result["sessions"].([]any)
		listed = true
	}
	if !listed {
		return nil, errors.New("Grok ACP did not return session list")
	}

	var result []harness.SessionLite
	seen := make(map[string]bool, len(items))
	a.mu.Lock()

	for _, raw := range items {
		item, _ := raw.(map[string]any)
		harnessID := mapString(item, "sessionId")
		cwd := mapString(item, "cwd")
		if harnessID == "" || cwd != realFolder {
			continue
		}
		sessID := a.harnessIDToSessID[realFolder][harnessID]
		if sessID == "" {
			sessID = sessIDFromHarnessID(harnessID)
		}
		a.harnessIDToSessID[realFolder][harnessID] = sessID
		a.sessIDToHarnessID[realFolder][sessID] = harnessID
		if seen[sessID] {
			continue
		}
		seen[sessID] = true
		lastTimestampMs := int64(0)
		if updatedAt, err := time.Parse(time.RFC3339Nano, mapString(item, "updatedAt")); err == nil {
			lastTimestampMs = updatedAt.UnixMilli()
		}
		result = append(result, harness.SessionLite{ID: sessID, RealPath: realFolder, Harness: "grok", FirstUserMsg: mapString(item, "title"), LastTimestampMs: lastTimestampMs})
	}

	for harnessID, child := range a.childRefsByFolder[realFolder] {
		parentID := a.harnessIDToSessID[realFolder][child.parentID]
		if harnessID == "" || parentID == "" {
			continue
		}
		sessID := a.harnessIDToSessID[realFolder][harnessID]
		if sessID == "" {
			sessID = sessIDFromHarnessID(harnessID)
		}
		a.harnessIDToSessID[realFolder][harnessID] = sessID
		a.sessIDToHarnessID[realFolder][sessID] = harnessID
		if seen[sessID] {
			continue
		}
		seen[sessID] = true
		result = append(result, harness.SessionLite{ID: sessID, RealPath: realFolder, Harness: "grok", FirstUserMsg: child.title, ParentSessID: parentID, ReadOnly: true})
	}
	a.mu.Unlock()
	return result, nil
}

// === session admin fns

func (a *Adapter) startACP(c *conn, s *harness.Session) error {
	cmd := exec.Command("grok", "agent", "--always-approve", "stdio")
	cmd.Dir = s.RealPath
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("could not open Grok ACP input: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("could not open Grok ACP output: %w", err)
	}
	c.mu.Lock()
	c.stderr.Reset()
	cmd.Stderr = &c.stderr
	c.mu.Unlock()
	if err := processgroup.Start(cmd); err != nil {
		return fmt.Errorf("could not start Grok ACP: %w", err)
	}
	c.mu.Lock()
	c.cmd, c.stdin, c.cmdDone = cmd, stdin, make(chan struct{})
	c.procErr, c.pending = nil, make(map[int64]chan acpResult)
	c.mu.Unlock()

	go func() {
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 64*1024), 10*1024*1024)
		_updateEvents := func(update, meta map[string]any, timestamp int64, defaultModel, defaultReasoning string) []harness.Event {
			var _contentImages func(any) []string
			_contentImages = func(value any) []string {
				var result []string
				switch value := value.(type) {
				case []any:
					for _, item := range value {
						result = append(result, _contentImages(item)...)
					}
				case map[string]any:
					if value["type"] == "image" {
						source, _ := value["source"].(map[string]any)
						mimeType, _ := source["media_type"].(string)
						if mimeType == "" {
							mimeType, _ = value["mimeType"].(string)
						}
						data, _ := source["data"].(string)
						if data == "" {
							data, _ = value["data"].(string)
						}
						if uri := harness.DataURI(mimeType, data); uri != "" {
							result = append(result, uri)
						}
					}
				}
				return result
			}
			kind, _ := update["sessionUpdate"].(string)
			model := mapString(meta, "modelId", "model_id")
			reasoning := mapString(meta, "reasoningEffort", "reasoning_effort")
			if model == "" {
				model = defaultModel
			}
			if reasoning == "" {
				reasoning = defaultReasoning
			}
			_toolName := func() string {
				if name := mapString(update, "toolName", "tool_name"); name != "" {
					return name
				}
				if updateMeta, ok := update["_meta"].(map[string]any); ok {
					if tool, ok := updateMeta["x.ai/tool"].(map[string]any); ok {
						if name, _ := tool["name"].(string); name != "" {
							return name
						}
					}
				}
				return mapString(update, "title")
			}
			_toolStart := func() harness.Event {
				return harness.Event{Type: harness.EventToolStart, ToolCallID: mapString(update, "toolCallId", "tool_call_id"), ToolName: _toolName(), Content: rawContent(firstValue(update, "rawInput", "input", "arguments")), TimestampMs: timestamp}
			}
			_toolEnd := func() harness.Event {
				status := strings.ToLower(mapString(update, "status"))
				failed := status == "failed" || status == "error" || status == "cancelled"
				output := contentText(update["content"])
				if output == "" {
					output = contentText(firstValue(update, "rawOutput", "output"))
				}
				return harness.Event{Type: harness.EventToolEnd, ToolCallID: mapString(update, "toolCallId", "tool_call_id"), ToolName: _toolName(), ToolFailed: failed, Content: output, TimestampMs: timestamp}
			}
			switch kind {
			case "user_message_chunk":
				return []harness.Event{{Type: harness.EventUser, Content: contentText(update["content"]), Images: _contentImages(update["content"]), TimestampMs: timestamp}}
			case "agent_message_chunk":
				return []harness.Event{{Type: harness.EventAssistant, Content: contentText(update["content"]), TimestampMs: timestamp, Model: model, Reasoning: reasoning}}
			case "agent_thought_chunk":
				return []harness.Event{{Type: harness.EventThinking, Content: contentText(update["content"]), TimestampMs: timestamp, Model: model, Reasoning: reasoning}}
			case "tool_call":
				events := []harness.Event{_toolStart()}
				switch strings.ToLower(mapString(update, "status")) {
				case "completed", "failed", "error", "cancelled":
					events = append(events, _toolEnd())
				}
				return events
			case "tool_call_update":
				switch strings.ToLower(mapString(update, "status")) {
				case "pending", "in_progress":
					return nil
				default:
					return []harness.Event{_toolEnd()}
				}
			}
			return nil
		}
		for scanner.Scan() {
			var message map[string]any
			decoder := json.NewDecoder(bytes.NewReader(scanner.Bytes()))
			decoder.UseNumber()
			if decoder.Decode(&message) != nil {
				continue
			}
			if method := mapString(message, "method"); method != "" {
				if method == "session/update" || method == "_x.ai/session/update" {
					params, _ := message["params"].(map[string]any)
					update, _ := params["update"].(map[string]any)
					if update != nil {
						meta, _ := params["_meta"].(map[string]any)
						updateMeta, _ := update["_meta"].(map[string]any)
						mergedMeta := make(map[string]any, len(meta)+len(updateMeta))
						for key, value := range meta {
							mergedMeta[key] = value
						}
						for key, value := range updateMeta {
							mergedMeta[key] = value
						}
						now := number(mergedMeta["agentTimestampMs"])
						c.mu.Lock()
						if update["sessionUpdate"] == "turn_completed" {
							if c.seedingHistoricalUsage {
								c.historicalUsage.add(update["usage"])
							}
							turnUsage, _ := update["usage"].(map[string]any)
							c.modelContextSize = number(turnUsage["inputTokens"]) + number(turnUsage["outputTokens"])
						}
						for _, event := range _updateEvents(update, mergedMeta, now, c.activeModel, c.activeReasoning) {
							c.events = append(c.events, event)
							if event.Model != "" {
								c.activeModel = event.Model
							}
							if event.Reasoning != "" {
								c.activeReasoning = event.Reasoning
							}
						}
						c.mu.Unlock()

						kind := mapString(update, "sessionUpdate")
						childID := mapString(update, "child_session_id", "childSessionId", "subagent_id", "subagentId")
						title := mapString(update, "description", "subagent_type", "subagentType")
						toolName := mapString(update, "toolName", "tool_name", "title")
						if toolName == "" {
							if tool, ok := mergedMeta["x.ai/tool"].(map[string]any); ok {
								toolName = mapString(tool, "name")
							}
						}
						call, _ := update["toolCall"].(map[string]any)
						if call == nil {
							call = update
						}
						if childID == "" && toolName == "spawn_subagent" {
							output, _ := firstValue(call, "rawOutput", "output").(map[string]any)
							childID = mapString(output, "subagent_id", "child_session_id", "childSessionId", "subagentId")
							input, _ := firstValue(call, "rawInput", "input").(map[string]any)
							if title == "" {
								title = mapString(input, "description")
							}
						}
						if childID != "" && childID != c.harnessID && (kind == "subagent_spawned" || toolName == "spawn_subagent") {
							a.mu.Lock()
							if a.childRefsByFolder[s.RealPath] == nil {
								a.childRefsByFolder[s.RealPath] = make(map[string]childRef)
							}
							a.childRefsByFolder[s.RealPath][childID] = childRef{childID: childID, parentID: c.harnessID, title: title}
							a.mu.Unlock()
						}
					}
				}
				if id := number(message["id"]); id != 0 {
					c.writeMu.Lock()
					c.mu.Lock()
					stdin := c.stdin
					c.mu.Unlock()
					_ = json.NewEncoder(stdin).Encode(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": -32601, "message": "ahweb client dumdum no suppork"}})
					c.writeMu.Unlock()
				}
				continue
			}
			id := number(message["id"])
			c.pendingMu.Lock()
			pending := c.pending[id]
			delete(c.pending, id)
			c.pendingMu.Unlock()
			if pending != nil {
				pending <- acpResult{message: message}
			}
		}
		err := scanner.Err()
		if waitErr := c.cmd.Wait(); err == nil {
			err = waitErr
		}
		if err == nil {
			err = errors.New("Grok ACP process exited")
		}
		c.mu.Lock()
		if message := strings.TrimSpace(c.stderr.String()); message != "" && err.Error() != "Grok ACP process exited" {
			err = fmt.Errorf("%w: %s", err, message)
		}
		c.procErr = err
		c.mu.Unlock()
		c.pendingMu.Lock()
		for id, pending := range c.pending {
			delete(c.pending, id)
			pending <- acpResult{err: err}
		}
		c.pendingMu.Unlock()
		close(c.cmdDone)
	}()

	_, err = c.callAcpWithTimeout("initialize", map[string]any{"protocolVersion": 1, "clientCapabilities": map[string]any{}})
	if err != nil {
		return fmt.Errorf("could not initialize Grok ACP: %w", err)
	}
	if !c.isExistingSession {
		return nil
	}
	c.mu.Lock()
	c.seedingHistoricalUsage = true
	c.mu.Unlock()
	_, err = c.callAcpWithTimeout("session/load", map[string]any{"sessionId": c.harnessID, "cwd": s.RealPath, "mcpServers": []any{}})
	c.mu.Lock()
	c.seedingHistoricalUsage = false
	c.mu.Unlock()
	if err != nil {
		return fmt.Errorf("could not load Grok session: %w", err)
	}
	return nil
}

func (c *conn) callAcp(method string, params map[string]any) (int64, chan acpResult, error) {
	c.writeMu.Lock()
	c.pendingMu.Lock()
	c.nextAcpID++
	id := c.nextAcpID
	pending := make(chan acpResult, 1)
	c.pending[id] = pending
	c.pendingMu.Unlock()

	c.mu.Lock()
	stdin, done := c.stdin, c.cmdDone
	c.mu.Unlock()

	select {
	case <-done:
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
		c.writeMu.Unlock()
		return 0, nil, errors.New("Grok ACP process is closed")
	default:
	}
	if err := json.NewEncoder(stdin).Encode(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
		c.writeMu.Unlock()
		return 0, nil, fmt.Errorf("could not send Grok ACP request: %w", err)
	}
	c.writeMu.Unlock()
	return id, pending, nil
}

func (c *conn) callAcpWithTimeout(method string, params map[string]any) (map[string]any, error) {
	id, pending, err := c.callAcp(method, params)
	if err != nil {
		return nil, err
	}
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	select {
	case result := <-pending:
		if result.err != nil {
			return nil, result.err
		}
		if responseErr, _ := result.message["error"].(map[string]any); responseErr != nil {
			message := mapString(responseErr, "message")
			if message == "" {
				message = rawContent(responseErr)
			}
			return nil, errors.New(message)
		}
		response, _ := result.message["result"].(map[string]any)
		return response, nil
	case <-c.cmdDone:
		c.mu.Lock()
		err := c.procErr
		c.mu.Unlock()
		if err == nil {
			err = errors.New("Grok ACP process exited")
		}
		return nil, err
	case <-timer.C:
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
		return nil, fmt.Errorf("Grok ACP %s timed out", method)
	}
}

func (a *Adapter) Connect(s *harness.Session, _ bool) error {
	if err := a.Ready(); err != nil {
		return err
	}
	a.mu.Lock()
	if a.conns[s.RealPath] == nil {
		a.conns[s.RealPath] = make(map[string]*conn)
	}
	if a.harnessIDToSessID[s.RealPath] == nil {
		a.harnessIDToSessID[s.RealPath] = make(map[string]string)
	}
	if a.sessIDToHarnessID[s.RealPath] == nil {
		a.sessIDToHarnessID[s.RealPath] = make(map[string]string)
	}
	c := a.conns[s.RealPath][s.ID]
	if c != nil {
		if c.isChildSession {
			a.mu.Unlock()
			return a.refreshChild(c, s)
		}
		c.mu.Lock()
		done := c.cmdDone
		c.mu.Unlock()
		if done != nil {
			select {
			case <-done:
				c = nil
			default:
				a.mu.Unlock()
				return nil
			}
		}
	}
	if c == nil {
		harnessID := a.sessIDToHarnessID[s.RealPath][s.ID]
		if harnessID == "" && !s.NeedsFirstPrompt {
			harnessID = harnessSessionID(s.ID)
		}
		if harnessID != "" {
			a.sessIDToHarnessID[s.RealPath][s.ID] = harnessID
			a.harnessIDToSessID[s.RealPath][harnessID] = s.ID
		}
		_, isChild := a.childRefsByFolder[s.RealPath][harnessID]
		c = &conn{harnessID: harnessID, isExistingSession: !s.NeedsFirstPrompt, isChildSession: isChild}
		a.conns[s.RealPath][s.ID] = c
	}
	a.mu.Unlock()
	if c.isChildSession {
		return a.refreshChild(c, s)
	}
	if err := a.startACP(c, s); err != nil {
		_ = a.CleanUp(s)
		return err
	}
	return nil
}

func (a *Adapter) refreshChild(c *conn, s *harness.Session) error {
	cmd := exec.Command("grok", "export", c.harnessID)
	cmd.Dir = s.RealPath
	data, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("could not export Grok child history: %w", err)
	}
	var events []harness.Event
	var current *harness.Event
	_flush := func() {
		if current == nil {
			return
		}
		current.Content = strings.TrimSpace(current.Content)
		if current.Content != "" {
			current.TimestampMs = time.Now().UnixMilli()
			events = append(events, *current)
		}
		current = nil
	}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 64*1024), 10*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		switch strings.TrimSpace(line) {
		case "## User":
			_flush()
			current = &harness.Event{Type: harness.EventUser}
		case "## Assistant":
			_flush()
			current = &harness.Event{Type: harness.EventAssistant}
		default:
			if current != nil {
				current.Content += line + "\n"
			}
		}
	}
	_flush()
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("could not read Grok child export: %w", err)
	}
	if len(events) == 0 {
		return errors.New("Grok child export had no user or assistant messages")
	}
	c.mu.Lock()
	c.events = events
	c.mu.Unlock()
	return nil
}

func (a *Adapter) CleanUp(s *harness.Session) error {
	c, err := a.conn(s)
	if err != nil {
		return nil
	}
	c.mu.Lock()
	c.isClosing = true
	cmd, done := c.cmd, c.cmdDone
	c.mu.Unlock()
	if cmd != nil {
		if err := processgroup.Kill(cmd); err != nil {
			return err
		}
		if done != nil {
			<-done
		}
	}
	a.mu.Lock()
	if a.conns[s.RealPath][s.ID] == c {
		delete(a.conns[s.RealPath], s.ID)
		if len(a.conns[s.RealPath]) == 0 {
			delete(a.conns, s.RealPath)
		}
	}
	a.mu.Unlock()
	return nil
}

func (*Adapter) CanDelete() bool { return true }

func (a *Adapter) Delete(s *harness.Session) error {
	if s.GetIsBusy() {
		return errors.New("cannot delete a busy Grok session")
	}
	c, err := a.conn(s)
	if err == nil {
		c.mu.Lock()
		busy := c.isPromptActive || c.isClosing
		c.mu.Unlock()
		if busy {
			return errors.New("cannot delete a busy Grok session")
		}
		if err := a.CleanUp(s); err != nil {
			return err
		}
	}

	a.mu.Lock()
	harnessID := a.sessIDToHarnessID[s.RealPath][s.ID]
	if harnessID == "" {
		harnessID = harnessSessionID(s.ID)
	}
	a.mu.Unlock()

	cmd := exec.Command("grok", "sessions", "delete", harnessID)
	cmd.Dir = s.RealPath
	cmd.Stdin = strings.NewReader("y\n")
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("could not delete Grok session: %s", strings.TrimSpace(string(output)))
	}

	a.mu.Lock()
	delete(a.sessIDToHarnessID[s.RealPath], s.ID)
	delete(a.harnessIDToSessID[s.RealPath], harnessID)
	a.mu.Unlock()
	return nil
}

// === session fns

func (a *Adapter) SendPrompt(s *harness.Session) error {
	c, err := a.conn(s)
	if err != nil {
		return err
	}
	s.Mu.Lock()
	steer := s.GetNeedSteerLocked()
	prompt, images := s.SendingMsg, append([]string(nil), s.SendingImages...)
	s.Mu.Unlock()
	if steer && len(images) == 0 {
		c.mu.Lock()
		active, closing, sessionID := c.isPromptActive, c.isClosing, c.harnessID
		c.mu.Unlock()
		if active && !closing {
			if sessionID == "" {
				return errors.New("cannot steer Grok prompt without an ACP session ID")
			}
			result, err := c.callAcpWithTimeout("_x.ai/interject", map[string]any{"sessionId": sessionID, "text": prompt})
			if err != nil {
				return fmt.Errorf("could not steer Grok prompt: %w", err)
			}
			if mapString(result, "status") != "queued" {
				return fmt.Errorf("Grok did not accept prompt steering: %s", rawContent(result))
			}
			return nil
		}
	}
	if _, err := harness.StopForSteer(s, a.Stop, a.CleanUp); err != nil {
		return err
	}
	s.Mu.Lock()
	model, reasoning := s.PromptModel, s.PromptReasoning
	s.BusyCli = true
	s.Mu.Unlock()
	fail := func(err error) error {
		s.Mu.Lock()
		s.BusyCli = false
		s.Mu.Unlock()
		return err
	}
	parts := make([]any, 0, len(images)+1)
	if prompt != "" {
		parts = append(parts, map[string]string{"type": "text", "text": prompt})
	}
	for _, uri := range images {
		image, err := harness.ParseImage(uri)
		if err != nil {
			return fail(err)
		}
		parts = append(parts, map[string]string{"type": "image", "mimeType": image.MimeType, "data": image.Data})
	}
	c.mu.Lock()
	if c.isPromptActive || c.isClosing {
		c.mu.Unlock()
		return fail(errors.New("Grok session is busy"))
	}
	harnessID := c.harnessID
	c.mu.Unlock()
	if harnessID == "" {
		result, err := c.callAcpWithTimeout("session/new", map[string]any{"cwd": s.RealPath, "mcpServers": []any{}})
		if err != nil {
			return fail(fmt.Errorf("could not create Grok session: %w", err))
		}
		harnessID = mapString(result, "sessionId")
		if harnessID == "" {
			return fail(errors.New("Grok ACP returned no session ID"))
		}
		c.mu.Lock()
		c.harnessID, c.isExistingSession = harnessID, true
		c.mu.Unlock()
		a.mu.Lock()
		a.sessIDToHarnessID[s.RealPath][s.ID] = harnessID
		a.harnessIDToSessID[s.RealPath][harnessID] = s.ID
		a.mu.Unlock()
	}

	_setConfig := func(configID, value string) error {
		c.mu.Lock()
		current := c.activeModel
		if configID == "reasoning_effort" {
			current = c.activeReasoning
		}
		c.mu.Unlock()
		if value == current {
			return nil
		}
		_, err := c.callAcpWithTimeout("session/set_config_option", map[string]any{"sessionId": harnessID, "configId": configID, "value": value})
		if err != nil {
			return fmt.Errorf("could not set Grok %s: %w", configID, err)
		}

		c.mu.Lock()
		if configID == "model" {
			c.activeModel = value
		} else {
			c.activeReasoning = value
		}
		c.mu.Unlock()
		return nil
	}
	if err := _setConfig("model", model.ID); err != nil {
		return fail(err)
	}
	if reasoning != "" {
		if err := _setConfig("reasoning_effort", reasoning); err != nil {
			return fail(err)
		}
	}
	done := make(chan struct{})

	c.mu.Lock()
	c.isPromptActive, c.promptDone = true, done
	c.activeModel = model.ID
	if reasoning != "" {
		c.activeReasoning = reasoning
	}
	c.mu.Unlock()

	_, pending, err := c.callAcp("session/prompt", map[string]any{"sessionId": harnessID, "prompt": parts})
	if err != nil {
		c.mu.Lock()
		c.isPromptActive, c.promptDone = false, nil
		c.mu.Unlock()
		close(done)
		return fail(fmt.Errorf("could not send Grok prompt: %w", err))
	}

	go func() {
		result := <-pending
		var promptErr error
		if result.err != nil {
			promptErr = result.err
		} else if responseErr, _ := result.message["error"].(map[string]any); responseErr != nil {
			promptErr = errors.New(mapString(responseErr, "message"))
		}

		c.mu.Lock()
		c.isPromptActive = false
		c.promptDone = nil
		if promptErr != nil {
			c.pendingErr = append(c.pendingErr, harness.Event{Type: harness.EventError, Content: "Grok failed: " + promptErr.Error(), TimestampMs: time.Now().UnixMilli()})
		}
		c.mu.Unlock()
		s.Mu.Lock()
		s.BusyCli = false
		s.Mu.Unlock()
		close(done)
	}()
	return nil
}

// === util fns

func firstValue(values map[string]any, keys ...string) any {
	for _, key := range keys {
		if value := values[key]; value != nil {
			return value
		}
	}
	return nil
}

func (a *Adapter) Stop(s *harness.Session) error {
	c, err := a.conn(s)
	if err != nil {
		return nil
	}
	c.mu.Lock()
	active, sessionID, promptDone := c.isPromptActive, c.harnessID, c.promptDone
	cmd, done := c.cmd, c.cmdDone
	c.mu.Unlock()
	if !active {
		return nil
	}

	c.writeMu.Lock()
	c.mu.Lock()
	stdin, cmdDone := c.stdin, c.cmdDone
	c.mu.Unlock()
	select {
	case <-cmdDone:
		c.writeMu.Unlock()
		return errors.New("Grok ACP process is closed")
	default:
	}

	if err := json.NewEncoder(stdin).Encode(map[string]any{"jsonrpc": "2.0", "method": "session/cancel", "params": map[string]any{"sessionId": sessionID}}); err != nil {
		c.writeMu.Unlock()
		return fmt.Errorf("could not send Grok ACP notification: %w", err)
	}
	c.writeMu.Unlock()
	select {
	case <-promptDone:
		return nil
	case <-time.After(2 * time.Second):
		if err := processgroup.Kill(cmd); err != nil {
			return err
		}
		if done != nil {
			<-done
		}
		return nil
	}
}

func (a *Adapter) Poll(s *harness.Session) error {
	c, err := a.conn(s)
	if err != nil {
		return err
	}
	s.Mu.Lock()
	fullHistory := s.DoFullHistory
	s.Mu.Unlock()
	if fullHistory {
		c.mu.Lock()
		c.events = nil
		c.mu.Unlock()
		_, err := c.callAcpWithTimeout("session/load", map[string]any{"sessionId": c.harnessID, "cwd": s.RealPath, "mcpServers": []any{}})
		if err != nil {
			return fmt.Errorf("could not reload Grok session history: %w", err)
		}
	}
	_usageFrom := func(data map[string]any) usage {
		input := number(data["inputTokens"])
		cacheRead := number(data["cachedReadTokens"])
		return usage{
			input:      max(input-cacheRead, 0),
			output:     number(data["outputTokens"]),
			cacheRead:  cacheRead,
			cacheWrite: number(data["cacheCreationTokens"]),
			costTicks:  number(data["costUsdTicks"]),
		}
	}
	c.mu.Lock()
	sessionID, isChild := c.harnessID, c.isChildSession
	c.mu.Unlock()
	if !isChild {
		if result, err := c.callAcpWithTimeout("_x.ai/session/usage", map[string]any{"sessionId": sessionID}); err == nil {
			remote, _ := result["usage"].(map[string]any)
			c.mu.Lock()
			c.currentAcpUsage = _usageFrom(remote)
			c.mu.Unlock()
		}
	}
	c.mu.Lock()
	c.events = append(c.events, c.pendingErr...)
	c.pendingErr = nil
	busy := c.isPromptActive
	events := append([]harness.Event(nil), c.events...)
	input := c.historicalUsage.input + c.currentAcpUsage.input
	output := c.historicalUsage.output + c.currentAcpUsage.output
	cacheRead := c.historicalUsage.cacheRead + c.currentAcpUsage.cacheRead
	cacheWrite := c.historicalUsage.cacheWrite + c.currentAcpUsage.cacheWrite
	cost := float64(c.historicalUsage.costTicks+c.currentAcpUsage.costTicks) / 10_000_000_000
	contextTokens, model := c.modelContextSize, c.activeModel
	c.mu.Unlock()

	var contextWindow int64
	a.modelMu.RLock()
	contextWindow = a.contextSizes[model]
	a.modelMu.RUnlock()
	s.Mu.Lock()
	s.Events, s.BusyCli, s.DoFullHistory = events, busy, false
	s.FullInputToken, s.FullOutputToken = input, output
	s.CacheReadToken, s.CacheWriteToken = cacheRead, cacheWrite
	s.FullCost = cost
	s.ContextTokens, s.ContextWindow = contextTokens, contextWindow
	for _, event := range events {
		if event.TimestampMs > s.LastTimestampMs {
			s.LastTimestampMs = event.TimestampMs
		}
		if s.FirstUserMsg == "" && event.Type == harness.EventUser {
			s.FirstUserMsg = event.Content
		}
	}
	s.Mu.Unlock()
	return nil
}

func runACP(realFolder string, requests []any) ([]map[string]any, error) {
	cmd := exec.Command("grok", "agent", "--always-approve", "stdio")
	cmd.Dir = realFolder
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("could not open Grok ACP input: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("could not open Grok ACP output: %w", err)
	}
	if err := processgroup.Start(cmd); err != nil {
		return nil, fmt.Errorf("could not start Grok ACP: %w", err)
	}
	timer := time.AfterFunc(30*time.Second, func() { _ = processgroup.Kill(cmd) })
	defer timer.Stop()
	defer processgroup.Kill(cmd)
	encoder := json.NewEncoder(stdin)
	for _, request := range requests {
		if err := encoder.Encode(request); err != nil {
			_ = processgroup.Kill(cmd)
			_ = cmd.Wait()
			return nil, fmt.Errorf("could not request Grok session history: %w", err)
		}
	}
	if err := stdin.Close(); err != nil {
		_ = processgroup.Kill(cmd)
		_ = cmd.Wait()
		return nil, fmt.Errorf("could not close Grok ACP input: %w", err)
	}
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 10*1024*1024)
	var messages []map[string]any
	for scanner.Scan() {
		var message map[string]any
		decoder := json.NewDecoder(bytes.NewReader(scanner.Bytes()))
		decoder.UseNumber()
		if decoder.Decode(&message) == nil {
			messages = append(messages, message)
		}
	}
	if err := scanner.Err(); err != nil {
		_ = processgroup.Kill(cmd)
		_ = cmd.Wait()
		return nil, fmt.Errorf("could not read Grok ACP response: %w", err)
	}
	if err := cmd.Wait(); err != nil {
		return nil, fmt.Errorf("Grok ACP exited: %s", strings.TrimSpace(stderr.String()))
	}
	return messages, nil
}

func (a *Adapter) conn(s *harness.Session) (*conn, error) {
	a.mu.Lock()
	c := a.conns[s.RealPath][s.ID]
	a.mu.Unlock()
	if c == nil {
		return nil, errors.New("Grok session is not connected")
	}
	return c, nil
}

func harnessSessionID(id string) string {
	if strings.Contains(id, "-") {
		return id
	}
	decoded, err := hex.DecodeString(id)
	if err != nil || len(decoded) != 16 {
		return id
	}
	decoded[6] = decoded[6]&0x0f | 0x40
	decoded[8] = decoded[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", decoded[:4], decoded[4:6], decoded[6:8], decoded[8:10], decoded[10:])
}

func sessIDFromHarnessID(id string) string {
	decoded, err := hex.DecodeString(strings.ReplaceAll(id, "-", ""))
	if err != nil || len(decoded) != 16 {
		return id
	}
	return hex.EncodeToString(decoded)
}

func contentText(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case map[string]any:
		if text, _ := value["text"].(string); text != "" {
			return text
		}
		if text, _ := value["output_for_prompt"].(string); text != "" {
			return text
		}
		for _, key := range []string{"content", "Content", "output"} {
			if nested := contentText(value[key]); nested != "" {
				return nested
			}
		}
	case []any:
		binary := make([]byte, len(value))
		for i, item := range value {
			n, ok := item.(float64)
			if !ok || n < 0 || n > 255 || n != float64(byte(n)) {
				binary = nil
				break
			}
			binary[i] = byte(n)
		}
		if binary != nil {
			return string(binary)
		}
		var parts []string
		for _, part := range value {
			if text := contentText(part); text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "")
	}
	return ""
}

func rawContent(value any) string {
	if value == nil {
		return ""
	}
	if text := contentText(value); text != "" {
		return text
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(encoded)
}

func (u *usage) add(value any) {
	data, _ := value.(map[string]any)
	if data == nil {
		return
	}
	input := number(data["inputTokens"])
	output := number(data["outputTokens"])
	cacheRead := number(data["cachedReadTokens"])
	cacheWrite := number(data["cacheCreationTokens"])
	u.input += max(input-cacheRead, 0)
	u.output += output
	u.cacheRead += cacheRead
	u.cacheWrite += cacheWrite
	u.costTicks += number(data["costUsdTicks"])
}

func number(value any) int64 {
	switch value := value.(type) {
	case float64:
		return int64(value)
	case json.Number:
		parsed, _ := value.Int64()
		return parsed
	case int64:
		return value
	}
	return 0
}

func mapString(values map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := values[key].(string); ok && value != "" {
			return value
		}
	}
	return ""
}
