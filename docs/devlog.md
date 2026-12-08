# devlog
entries should roughly be along the lines of:
- explain why the change
- describe current situation, what should be the new change
- roughly wut the shape of the change look like in each of api/webui

okay to split multiline, one point one line. (look at past entry for eg)
states: TODO for new, DONE for completed, PARK for putting the entry on hold. REJECT for dun fix.
ORDER: older entries at the bottom

## 2026-12-05 DONE. api. move steering decisions into SendPrompt
instead of having the main loop go thru the logic of CanSteer

now that we want to do "fake steering"
im thinking of maybe just removing CanSteer()
then add a SendPrompt(*Session)
which will read the session.ShouldSteer

in the main lopo if session.ShouldSteer==true then we send it over, else we wait for until busyCli=false

this should open up more adapters to handling steering natively

verify. `go test ./...`, `go build ./...`, pre-commit, and `git diff --check` pass; httptest covers `/api/prompt` queue and steering; disposable Codex probe returned `CODEX_STEER_OK` with both prompts on same turn.
worktree: merged into main

## 2026-12-02 DONE. webui. wait for status before loading models
why. Initial `/api/status` and `/api/models` calls can race; status loads model data used by the model list.
fix. Load `/api/models` after startup status completes. Skip unsupported `PerformanceObserver` entry types.
verify. `go test ./...` retry pass (first run hit a transient event-handler timing failure); `go build ./...`, `node --check web/app_status.js`, `git diff --check`, and pre-commit pass.

## 2026-12-03 DONE. adapters. centralize initialization
why. Adapter initialization lives across Ready() and other methods, so it is hard to see what setup is safe and shared.
change. Add a review-api-adapter rule to put all possible initialization in Ready(), then scan every adapter and move initialization that does not need session or folder input.
verify. go test ./..., go build ./..., git diff --check, git diff --cached --check, and pre-commit run --files adapters/grok/adapter.go adapters/opencode/adapter.go docs/review-api-adapter.md web/index.html pass. Scanned Ready() setup across all 8 adapters.

## 2026-12-02 DONE. Codex. show command output
why. Command tool content shows item JSON, burying command output.
fix. adapters/codex/adapter.go uses aggregatedOutput for command tool content and skips other item fields.
verify. go build ./..., git diff --check, and port 18765 API prompt/events check pass; tool_start and tool_end content equal command output.

## 2026-12-02 DONE. adapter/grok. add Grok Build CLI
why. Grok Build CLI is installed (`grok 2.0.7`, public `1.0.98`), but ahweb did not expose its sessions.
shape.
- api: add `adapters/grok/adapter.go`; one headless CLI process per prompt, ACP initialize for model metadata, local `updates.jsonl` reads with `stream-json` fallback.
- api: register Grok in `main.go`; update README matrix. Keep mid-run prompts and rewind unsupported.
check. api check returned Grok models/reasoning, image, thinking, model/reasoning, tool start/end, token totals, and 256000 context window; `POST /cleanup` deleted a disposable session. Follow-up found Grok defaults missing from `/api/config`, which broke UI config loading; add both keys and verify GET/POST plus new prompt. Cost ticks and parent-child sessions remain best effort.

## 2026-12-02 DONE. webui/api. stage git changes
why. Git pane only showed diffs, so users could not stage changes.
api. POST /api/git?folder=...&file=...&stage=0|1 stages or unstages the full file while preserving working-tree content.
webui. Add checkbox per file. Checked means fully staged; unchecked means unstaged or partially staged.
verify. go test ./..., go build ./..., node --check web/app_git.js, git diff --cached --check, pre-commit hooks, and side-port API stage/unstage check pass. Unstage preserved newer working-tree content.

## 2026-12-01 DONE. status. list active CLI shells
why. Status tab should show active web terminal shells.
api. Add active_cli rows with folder and PID to GET /api/status, snapshot cliSessions safely.
webui. Show Active CLI section with folder and PID; show empty state when none run.
docs. Update README status API response.
verify. go test ./..., go build ./..., node --check web/app_status.js, git diff --check pass. Endpoint test returns live shell and filters closed shell.

migration means we use a clean devlog.md will all these frontmatter copied over
and save the old one as YYYYMMDD-devlog.md where YYYYMMDD is the most recent date of that file.
NOTE: when migrating, we move over the TODO and PARK notes (MOVE not COPY)

potential backlog:
- fork

## 2026-12-01 DONE. copilot. drop session-store.db, read session-state files only
why. Copilot CLI pauses indexing into `~/.copilot/session-store.db` -> stale/empty DB hid recent parent + child sessions from `/api/list` and missed usage.
now. drop SQLite/`go-sqlite3`; `ListSessions`, `Poll`, and `Delete` use `session-state/<id>/` (`workspace.yaml` + `events.jsonl`) only.
shape. `adapters/copilot/adapter.go` removes `copilotDB()`, reads `workspace.yaml` (needs `events.jsonl` to skip empty ACP probes) + `copilotChildren(id)`, computes cost from `session.usage_record` (`copilotUsage.totalNanoAiu`) with `session.usage_checkpoint` fallback, and deletes `session-state/<id>` directly. `README.md`, `go.mod`/`go.sum`, `main_session_test.go`.
verify. `go test -race -count=1 ./...`, `go build ./...`, `go vet ./...`, side-port `/api/list` + `/api/events?start_from=-1` returned parent `17ea7931-b68b-43fe-9f79-fb8f4190ecb1` (200 events, cost 0.84160215) + child `852d2f7a-7623-4f02-80c0-27fc962fce97` (135 events, cost 0.5531346).

## 2026-12-01 DONE. api/cmds. install over binary and restart on /api/update
why. POST /api/update ran "ahweb install" -> launchctl bootout killed running process mid-update, left launchd unloaded.
now. install over running binary via GOBIN, then restart service in-process (skip install)..

## 2026-12-02 DONE. webui/api. perf tab and budget panel
why. Tailscale/mobile feels slow, but localhost hides it. Perf panel and budgets show where time goes.
now. UI/API show no client vitals, endpoint times, or adapter latency.
shape.
- api: add small ring buffer; expose endpoint p50/p95/last ms and payload bytes at `GET /api/perf`. Track adapter calls (`ListSessions`, `Connect`, `Poll`, `SendPrompt`), poll queue wait, Go heap, and goroutine count.
- webui: add `Perf` tab or Status section. Sample Navigation/Resource timing, Long Tasks (>50ms), worst input delay (INP), and `#messages` count. Show Actual vs Budget table and copyable report.
constraint. Keep overhead near zero. No chart/telemetry libs. Sample on demand or use ring buffer.
check. `go test -race ./...`, `go build ./...`, `node --check web/app_status.js`, and `git diff --check` pass; live `GET /api/perf` returns 200.

## 2026-12-01 DONE. webui. lazy-load mermaid.min.js
why. `mermaid.min.js` is 2.7 MB (67% of `web/lib`) and loads on every page, even when no diagram appears.
now. `web/index.html` loads Mermaid up front. `web/app_harness.js` starts it on page load.
shape. Remove script and startup init. Add cached `_loadMermaid()` call in `_renderMermaid()`, used by Diagram toggle, open-in-new-tab, and theme changes on open diagrams. Clear promise on error so load can retry.

## 2026-12-01 DONE. api. static asset ETag, Cache-Control, and gzip
why. `embed.FS` has zero `ModTime`. `http.FileServer` sends no `ETag` or `Last-Modified`, so repeat loads resend ~4 MB over Tailscale/mobile.
now. `main.go` serves embedded `web/*` with no cache headers or compression.
shape. `main_static.go` hashes assets at startup. It sends strong `ETag` and `304 Not Modified` for matching `If-None-Match`, sets `/lib/*` to `Cache-Control: public, max-age=86400`, sets `/`, `index.html`, and `app*.js` to `no-cache`, and gzips `.html`, `.js`, `.css`, and `.svg` when client accepts gzip.

## 2026-12-01 DONE. api/webui. deduplicate and parallelize status and model loading
why. Page load calls `/api/status` and `/api/models` twice. Each status call waits on 7 adapter `GetModels()` CLIs and a blocking 3s `proxy.golang.org` fetch.
now. `app_status.js` owns status loading; adapter model calls run concurrently, while model loading, `gitDirs()`, and update lookup overlap in `handleStatus`.
shape.
- webui: remove duplicate startup calls from `web/app_harness.js`.
- api: run `a.loadModels()` across adapters in parallel. Run `loadModels()`, `gitDirs()`, and `checkUpdateNotice()` together in `handleStatus`.
verify. `go test -race ./...`, `go build ./...`, `node --check web/app_harness.js`, `git diff --check` pass.

## 2026-12-01 DONE. webui. replace lucide.min.js with CSS mask icons
why. `lucide.min.js` is 613 KB for 24 icons. `window.lucide.createIcons()` replaces DOM nodes every poll.
now. `web/index.html` loads Lucide. `web/app_harness.js`, `web/app_files.js`, `web/app_status.js`, and `web/app.js` call `createIcons()` on `<i data-lucide="...">`.
shape. Delete `web/lib/lucide/lucide.min.js` and all `createIcons()` calls. Add `web/lib/lucide/icons.css` with 24 Lucide SVG `mask-image` rules. Add base `.icon` styles in `web/index.html`; use `background-color: currentColor`. Change icons and CSS selectors in `web/index.html` and `web/app*.js` to `<i class="icon icon-<name>">`. Keep `aria-label` and `aria-hidden`.
verify. `go build ./...`, `go test ./...`, JS syntax, pre-commit, 24/24 icon rule coverage, and headless Chrome computed masks passed. WebUI review passed.

## 2026-12-01 DONE. webui. skip unchanged 5s history wipe
why. 5s after busy ends, `start_from=-1` poll clears `#messages` and reruns `micromark`, even when events did not change.
fix. `web/app_harness.js` skips `renderReset()` and `renderEvents()` when fetched event count matches cached count. `updateChat()` still refreshes cache and stats.
verify. `go test ./...`, `go build ./...`, and `node --check web/app_harness.js` pass. Chrome check `/tmp/skip-history-check.log` shows same node on unchanged history, new node on changed history, updated stats, and updated cache.

## 2026-12-01 DONE. webui. sync CLI after worktree swap
why. project/worktree selection changes #directory.value in code, which does not emit change; CLI keeps old worktree active.
now. notify CLI when selected folder changes, including when selection clears.
shape. webui only. centralize folder updates and emit change only when folder differs; no API change.
verify. Headless Chrome swap changed folder to second worktree; CLI hosts 1 -> 2, with 1 visible. WebUI review pass.

## 2026-11-29 DONE. refresh project/worktree/chat lists
want: every 30s, refresh projects, worktrees, chats. Keep valid selections.
before: refresh only selected worktree chats. Projects/worktrees stale.
fix: pull projects. Missing project -> first project, stop. Else keep project. Pull worktrees. Missing worktree -> first worktree, stop. Else keep worktree. Changed project -> stop. Pull chats for all worktrees. Missing chat -> empty chat, stop. Else keep chat. Changed project/worktree/chat -> stop. Keep sibling chat status.
verify: go test ./... pass. node --check web/app_harness.js and git diff --check pass. Chrome loaded app and ran past refresh timer. Spong review pass.

## 2026-11-29 DONE. webui. restore project, worktree, sessid on load
why. URL only kept sessid. Reload dropped it. Project and worktree were not in URL. Reload opened first project, first worktree, no chat.
now. URL keeps project, worktree, sessid. One writeLocation() helper. Startup restores valid values and falls back when values are stale. Chat only restores when listed for selected worktree.
shape. webui only. no api change. old sessid-only URL still works (first project, first worktree).
verify. go build ./... pass. node --check web/app_harness.js pass. git diff --check pass. Browser reload check not run.

## 2026-11-29 PARK. adapters. headless rewind for Cursor, Claude, Copilot
why. CLIs now offer interactive rewind, but ahweb adapters use headless streams or ACP.
dig. Cursor /rewind has no documented ACP rollback method. Claude /rewind opens an interactive picker; -p has no rewind option. Copilot /undo opens a picker and ACP does not support it.
plan. Resume when vendor exposes headless rollback targeting a user turn. Set Event.RewindID from source turn ID; Adapter.Rewind calls and verifies native rollback; existing poll path reloads full history and restores prompt/images.
constraint. Do not automate terminal pickers, invent CLI calls, or edit transcripts. README says Prime rewind=0, but adapter implements Rewind and sets RewindID; correct table to 1.

## 2026-11-28 DONE. Claude and Cursor child sessions
why. Both CLIs can spawn child agents, but ahweb lists and polls only parent transcripts.
probe. Cursor Agent 2026.11.22-e9042b2 and Claude Code 2.1.332 each spawned a child and returned CHILD_PROBE_OK. Cursor stores child transcripts under `~/.cursor/projects/<project>/agent-transcripts/<parent-id>/subagents/<agent-id>.jsonl`. Claude stores them under `~/.claude/projects/<project>/<parent-id>/subagents/agent-<agent-id>.jsonl`, with a matching `.meta.json`. Parent output provides child ID.
api. List children as read-only sessions with ParentSessID. Read child events from nested transcripts; keep parent start/end events.
verify. `go test ./...`, `go build ./...`; side-port API check: both children listed with correct parent IDs, `/api/events` returned child history, and listing/events persisted after restart.

## 2026-11-27 DONE. adapters populate event model and reasoning
why. assistant and thinking events often lacked model and reasoning metadata, hiding which model and reasoning level produced each entry.
change. adapters populate source model IDs and available reasoning metadata on assistant/thinking events in live output and saved history. Model IDs match GetModels(); Copilot carries model/reasoning selection changes into events. Event field is `reasoning`, not `effort`; webui reads `event.reasoning`.
verify. `go test ./...` passes. Side-port API check for new and historical sessions remains unrun.

## 2026-11-28 DONE. webui save model defaults
why. Empty or stale model default makes user pick same working model again.
change. Warn when saved model or reasoning is missing. Save picked model+reasoning as defaults after prompt succeeds. Keep sent choices shown while chat is busy.
verify. `go test ./...`, `go build ./...`, `node --check`; mocked Chrome flow green. `git diff --check` green.

## 2026-11-28 DONE. route mid-run steering through SendPrompt
why. One input path for normal prompts and active-run steering.
change. `/api/prompt` queues all input. Poll sends queued input while `BusyCli=true` only when `Adapter.CanSteer(haveImg)` allows it; otherwise, input waits until `BusyCli=false`. Capable adapters steer inside `SendPrompt()` based on `Session.BusyCli`.
limit. Prime steers text while busy; image prompts wait until idle, then send normally. Copilot waits until current task ends. Claude and Cursor do not advertise steering.
verify. `go test ./...` and `go build ./...` pass.

## 2026-11-27 DONE. copilot stop leaves native process running
obs: POST /api/stop returns busy=false, but immediate GET /api/events?start_from=-1 can return busy=true; Copilot can finish one tool call and start another after stop.
dig: adapters/copilot/adapter.go Stop() kills cmd.Process, the Node launcher; its native Copilot child survives, keeps stdout open, and emits more events. Poll then restores busy=true.
fix: stop launcher and child as one process tree, then wait for stdout reader to finish before clearing busy state.

## 2026-11-27 DONE. copilot usage and cost go missing
obs: Copilot chats sometimes show 0 tokens and $0, while transcript has usage records.
dig: Poll() reads totals from SQLite only. It skips session.usage_record and session.usage_checkpoint in events.jsonl. Repro: 3 chats had log usage but no DB rows; Poll() gave 0s.
fix: Read tokens from usage_record and cost from usage_checkpoint. Use SQLite if log has no usage.
verify: A ~3.5-minute Copilot review task returned 465482 input tokens, 15448 output tokens, and $0.80692 from GET /api/events?start_from=-1.

## 2026-11-26 DONE. Codex detailed reasoning summaries
why. Codex rollout reasoning items default to empty summary -> ahweb shows blank thinking events.
change. adapters/codex/adapter.go sets config.model_reasoning_summary=detailed on thread/start -> existing parser maps summary text to EventThinking. Uses shared daemon; no per-session CLI process.
verify. go test ./... pass. Ran ahweb on branch feat-codex-reasoning-summary (.wt-featcodexreasoningsummary), sent POST /api/prompt harness=codex, polled GET /api/events -> got thinking event "**Parsing the color clues**".

## 2026-12-01 DONE. Codex thinking content appears missing
why. Codex thinking blocks could stay empty in partial poll or on resumed threads.
dig. Live item/started emitted empty reasoning at seq N before item/completed filled summary; partial poll froze empty seq N. Resumed threads omitted detailed summary config on thread/resume and turn/start, and blank reasoning items were still emitted.
fix. adapters/codex/adapter.go skips active/started reasoning until item/completed, sets detailed summary on thread/resume and turn/start, skips empty reasoning items, and joins multi-part summaries with newline.
verify. Live custom-port API checks returned matching populated thinking events in partial poll and start_from=-1 historical poll on both fresh and resumed turns.

## 2026-11-26 DONE. ADAPTER-005 Claude thinking, tool results, and Prime errors
why. real transcripts hold supported data -> adapters drop it silently.
1. Claude thinking DONE: adapters/claude/adapter.go reads thinking on transcript blocks and keeps it as EventThinking content.
2. DONE. Claude tool results: saved-history tool_result mapping now maps result text and images into EventToolEnd.
3. DONE. Prime errors: adapters/prime/adapter.go maps errorMessage to error events when assistant content is empty.
api. fix adapter event mapping only; no endpoint or webui changes.
checks. compare mapped events against real transcript samples; confirm thinking, tool results, errors survive full-history reload. Run go test ./....

## 2026-11-30 DONE. Darwin startup file access permissions
why. harness file access can trigger macOS permission prompts later -> probe protected access at startup and guide user to Full Disk Access when blocked.
shape. Darwin only; run once at server startup after CLI command handling and before adapters start. No adapter, API, or webui changes; no saved done flag.
probe. resolve home dir, then read a protected directory such as ~/Desktop with os.ReadDir. Do this at startup so access prompt appears upfront.
errors. on os.ErrPermission, run `open "x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles"`. Log other errors and continue; probe failure must not kill server.
signing. sign ./ahweb after each rebuild with the same certificate so macOS remembers permission: `codesign --force --deep --sign "Cert" ./ahweb`.
checks. on macOS verify prompt, allow/deny behavior, Full Disk Access settings open on denial, repeated startup, and permission persistence after rebuild with same certificate. Run go test ./... and go build ./...; Linux must remain a no-op.
verify. go test -count=1 ./..., go build ./..., GOOS=darwin go build ./..., GOOS=darwin GOARCH=arm64 go build ./..., go vet ./..., GOOS=darwin go vet ./..., git diff --check pass. macOS runtime check not run on Linux host.

## 2026-11-26 DONE. webui sync model and thinking on chat open
why. reopening existing chat should restore last session model and thinking effort instead of resetting to global defaults.
webui. use latest assistant or thinking event model + effort on chat open and after initial events load; fall back to configured defaults when event fields are absent.
defaults. add explicit Save defaults button for current model + reasoning; persist both settings only on click.

## 2026-11-26 DONE. copilot adapter thinking entries
now. copilot chats miss thinking blocks in webui.
dig. events.jsonl stores reasoning in assistant.message data.reasoningText; live stdout emits assistant.message with reasoningText before assistant.reasoning. parseJsonToEvent ignored reasoningText and returned single event.
api. change parseJsonToEvent in adapters/copilot/adapter.go -> return []harness.Event, emit harness.EventThinking from assistant.message data.reasoningText before EventAssistant.

## 2026-11-26 DONE. prime adapter assistant errors
Prime assistant error messages were missing from session events.
api. Parse errorMessage from saved assistant messages and emit EventError before assistant content.

## 2026-11-26 DONE. Status tab upgrade command
why. upgrade command should be runnable from Status even when ahweb up to date.
webui. always show command and Upgrade ahweb button; POST /api/update runs fixed command in background.

## 2026-11-26 DONE. webui copy assistant and tool content
assistant messages and tool output should be copyable, like user messages
webui. add copy buttons to assistant cards and tool details, using same button style as user messages

## 2026-11-26 DONE. webui auto-close notices
notice-area entries currently stay open until replaced or dismissed by hand
webui. auto-close every notice after 10 seconds, including errors

## 2026-11-25 DONE. webui Mermaid popup parser
mermaid SVG has HTML inside foreignObject, like br tags, so strict XML parsing breaks the popup.
webui. parse mermaid output as text/html instead of text/svg

## 2026-11-28 DONE. copilot adapter child sessions
Copilot subagents now list under parent sessions. `agentId` scopes live and historical events and usage; child sessions are read-only and share the parent's event log.

verify: `go test ./...`, `go build ./...`, and side-port API check. Parent and child sessions listed with the right parent ID; each returned its own event history. Compact-ID prompt created and cleaned up test session.

## 2026-11-28 DONE. adapter child sessions
Codex subagents should appear as separate child sessions under the parent.
But now all the messages and tool calls lump under the parent session

Codex child threads now appear as separate read-only sessions with their own events. Parent session keeps subagent start and end events. Verified through API with two child sessions.

Adapter needs to take child harnessID and init a session from that
Live events and historical poll should pipe the msgs to child session, not parent

Parent session should show subagent start and end too calls

Repro: run ahweb on a temporary port and use folder /tmp/ahweb-child-session-repro.
POST /api/prompt with harness=codex and this prompt: Use subagents to do this task: have one subagent inspect the files in this directory and report their names, and another subagent independently report the current date. Return both reports and clearly identify each subagent. Do not do the work yourself.
GET /api/list?folder=<folder> until it returns parent and child sessions. Verify each child has its own sessid and parent_sessid equal to the parent sessid.
GET /api/events?folder=<folder>&sessid=<child-sessid>&harness=codex for each child; verify child events are returned.

## 2026-11-24 PARK. copilot adapter rewind
copilot CLI exposes resume/continue/session-id, but no rewind/revert/fork operation.
do not invent a CLI invocation or delete/replay history to fake rewind.
park this until a native Copilot session protocol is available.

## 2026-11-23 DONE. webui close delete dialog
the delete dialogue should close anyways
regardless whether cleanup completed or not
since err will be shown in the notice area anyways

## 2026-11-24 DONE. better update cmd
api status returns the full cmd: `go install github.com/ongspxm/ahweb@latest && ahweb install && ahweb restart`
webui status tab shows it in a copyable pre block and a status dot when an update is available
no update notification is displayed in the notice area

## 2026-11-23 DONE. webui should refresh status regularly
we want to make sure that update notifcation is automated.
webui. the refresh status should run in a setTimeout every 10mins

## 2026-11-23 DONE. webui do full history refresh when busy=false
webui, sometimes the return from the api is wonky
and the msgs is out of order / not complete

as a hacky fix: in the webui session poll loop
after we have busy=false, wait 5s
then run a msg_from=-1 to force the full history reload

this should do full history refresh after the harness is done
and cleanup any wonky states.

## 2026-11-23 DONE. webui show Mermaid render errors in a code block

## 2026-11-22 DONE. webui make only the side content scrollable
webui the .side-section shouldnt be scrollable
the .section-content should be scrollable
(the final goal is such that only the content is scrollable, but the summary is always shown)

## 2026-11-22 DONE. webui reflect cleanup complete
after webui finish /cleanup?confirm=1
then close the cleanup dialog (to hint to user that the cleanup is done)

## 2026-11-22 DONE. notice for copy
webui. add notif for after copying stuff.
after i click the "copy btn" for a particular msg
add a notif of the form: "copied: (... 140chars from msg ...)"

## 2026-11-22 DONE. webui open in new tab for mermaid
webui. add feature to open mermaid diagram in new tab
prob: i wanna be able to view mermaid rendered diagram
in big view and can zoom in and out.

suggest a ui for this use case.

## 2026-11-22 DONE. add webui delete specific chat sess
add a x btn next to the each of the chat btn
(should look like the "delete btn" in projects panel)
it should trigger a session specific delete
ponytail design a plan for api changes.

POST /cleanup?folder=<folder>&sessid=<id> deletes only that session.

## 2026-11-21 DONE. webui add btn to copy user message
sometimes we wan to copy user msg, so that we can skip typing it all the time
but copying it by hand is shed
so add webui btn to copy user msg (near rewind btn)

## 2026-11-19 DONE. webui update notice
update checks used to fail silently, as `(devel)` builds could not be compared as semver.
make api return version chk status flag and put into notice area if have updates

## 2026-11-18 DONE. codex daemon parse only stdout
codex daemon starts with json parsing err
dig: seems to be result of merging the stdout and stderr into CombinedOuptut()
fix: only parse stdout, put stderr to errors.

## 2026-11-14 DONE. webui file tab, upload file
webui file tab has an upload bar with file picker and destination path.
POST /api/file uploads within the worktree, creates missing folders, and confirms before replacing an existing file.

## 2026-11-14 DONE. webui git tab, dload full patch
webui in git tab, add a btn to dload the entire patch

api changes: /git with file=. should return all the files patches
webui. add btn at the top of the top part of git tab.
0.75rem text. it should open a link to the /git with file=.
open in new tab.

## 2026-11-14 DONE. cursor adpater missing live evts
webui. seems like we missing some msgs
api returns busy=false before we return the full list of events

dig: stdout go func sets busy=false when cursor-agent exits.

if we set busy=false only in Poll()
this should be safe (since Poll() guarantees that session.Events is populated)

## 2026-11-12 DONE. unqueue msgs from session
i want to remove queued msg, but dun wan stop.
add a /unqueue api that basically clears the queuedMsg and queuedImages
similar to /stop it should return them

webui. for the queued msg, on the right, should have a cross
(kinda like the one at the right of each project)
when click, it will send the unqueue
then populate back the prompt and the images

## 2026-11-12 DONE. avoid calling GetModels all the time
api /models shouldnt call the GetModels() all the time
because the adapters often are slow to GetModels() and /models is called everytime we refresh

fix: GetModels() only called once on init, and everytime we refresh status
other than that, we should only read the cached models list

## 2026-11-12 DONE. webui svg use 16 background colors
svg logo have only 4 colors, many clashes
make 16 colors instead. left 4 choices, right 4 choices.

## 2026-11-12 DONE. expose chat sessid in webui url
we want the sessid so that we can use it to open session on native tui

impl: When opening a chat in the webui, include ?sessid= into the url
Clear the query parameter when starting a new chat.

## 2026-11-12 DONE. claude permission mode
if dangerously-skip-permission is disabled, edit cant even go thru
so we have both permission flags on for claude instead
dangerously-skip-permission if disabled, will rely on mode=auto

## 2026-11-12 DONE. claude tool input details
webui. when i load claude history, we only see tool name, no tool details.
update adapter to read it for both live events and transcript reading

## 2026-11-12 DONE. claude duplicate sessions
sessions started on ahweb for claude adapter seems to be duplicated
dig: claudeID and sessID differ, some have dashes, some doesnt.
on the webui, we see duplicated session on the list.
fix: we dedup transcript with the canonical ID, to skip IDs that we seen

## 2026-11-12 DONE. run macOS service in user login session
macOS LaunchDaemon lacked the login/keychain context used by agent credentials.
Install ahweb as a user LaunchAgent to use login-session credentials.

## 2026-11-12 DONE. show poll status in webui
Status tab should show the same per-harness poll summary line as the server log.
Return the cached poll.session line in /api/status and display it in the Status tab.

## 2026-11-12 DONE. set TERM for macOS launchd
on daemon darwin, we cant run alot of stuff cos TERM not set
fix: set TERM=xterm in the launchd service environment

## 2026-11-11 DONE. render webui mermaid diagram
we want to render mermaid diagrams on webui
for all code rendered as mermaid text from "assistant msg"
add a btn that swaps between "text" and "diagram"

this should be a webui side only change.
use mermaid-js (official package is lightweight enough for use)
it should work alongside the existing markdown rendering for "assistant msg"

## 2026-11-11 DONE. save completed tours on server
we want to be able to skip the tours for this server if we did it already
even if on another device.

fix: completed driverjs tours now saved to /config

## 2026-11-11 DONE. refresh models from workspace button
webui the refresh btn should also call /models
to refresh the nodel and harness dict with the latest copy.

## 2026-11-11 DONE. mobile project/worktree breadcrumb
on mobile. add a breadcrumb bar above the tabs.
it should show "(proj dir basename) > (worktree branch)"
display "(empty)" for anything not selected

when i click on the project dir basename, it should open sess panel, projects part
similar for worktree branch name

## 2026-11-11 DONE. webui worktree status should skip child pending
we can have many child sessions, we dun always read it
we dun wan the worktree to keep showing pending, we are ok for subsessions to be unread.
but any session that's busy should mark worktree busy

## 2026-11-13 DONE. show Codex context compaction
codex got auto compact but we dun see it, just see the token usage drop
now adapter will render those as assistant msgs

## 2026-11-11 DONE. use first user msg as title
we dun want to use session title anymore
pi and opencode dun retitle their session title
after a rewind, so the title will be off.

make add adapters just use first user msg as title
remove the session title, clean it up

## 2026-11-11 DONE. opencode session wrong token usage
webui. opencode session showed 0% token usage in webui
dig: context tokens needs to be updated using last completed assistant message,
refactor: model limits also loaded once at server init via loadModels()

## 2026-11-10 DONE. populate opencode tool name
opencode adapter shows the toolname as generic "tool" in webui
dig: should have read "name" from the sse_event stream

## 2026-11-10 DONE. update PATH during ahweb install
we want to have the "closest experience" to terminal use for ahweb

update ahweb install so that in both linux and mac
it will update the PATH for launchd / systemd

install of running a which on the executables, we will instead
just use the PATH of the active running session
and have some sort of log line like "copying over PATH"

## 2026-11-09 DONE. some ui fixes on file tab
the file tab, the bottom part
on the left of the title, add a file icon
this file icon should link to the raw file
(actual link so that i can right click open in new tab)

also: is there a way for the /file so that
when i download it, it gives the original filename?

## 2026-11-09 DONE. keep CLI sockets alive in background
webui keeps each worktree's CLI WebSocket open when switching tabs or worktrees.
Output continues into that worktree's xterm; reconnect after a dropped socket.
Refresh clears the xterm and reconnects from the server buffer; shell and buffer stay alive.

## 2026-11-09 DONE. resizable file and git tab
webui. i want to file and git tab
the view to be adjustable, can drag up and down to resize

currently the panels have similar features.
okay to use the same mechanism

## 2026-11-09 DONE. rewind feature
most harness should support the rewind feature
(aka jump history back to a particular msg)
to simplify implementation, on ahweb we only rewind back to "any past user msg"

webui side. on each of the user msgs, will now have a small btn at the top
rewind is per message; hide the button when an event has no rewindID.
when clicked it will send a /rewind api call
the api call should return the "text prompt" and "full event history"
if busy or rewind fails, return an API error and show it with setError()
"full event history" will be everything from up to the event right before rewindID

the text prompt will be used to populate the prompt textbox
(similar to the stop btn, also restore imgs)
and the event will be full rendered too
(kinda similar to refresh btn)

api side, to enable this feature, now Event can have a "rewindID"
and its up to adapter to populate as it deems fit.
Adapter.Rewind(Session, rewindID) will only return when adpater is confident that rewind is done

/rewind will basically call Rewind(), wait for it to be done
then call something like /events?start_from=-1 ish
best if actually called directly (so dun have duplicated code)
but let's see if we can pipe something simple tgt, else okay to duplicate code.

research notes (installed versions; online docs):
Pi 1.4.0: UI tree navigation by entry ID; no documented RPC rewind. https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/rpc-commands.md
Prime 0.10.0: daemon navigate_tree by entry ID; best fit. https://github.com/PrimeIntellect-ai/prime-agent/blob/main/crates/pa-daemon/src/branch_navigation.rs
Claude Code 2.1.319: UI /rewind only; no documented headless rewind API. https://code.claude.com/docs/en/checkpointing
Codex 0.166.0: rollback uses turn count, so mapping a user message is unreliable. https://github.com/openai/codex/tree/main/codex-rs/app-server
OpenCode 2.2.0: API revert by message ID; returns 409 when busy; best fit. https://opencode.ai/docs/api
Cursor: UI /rewind, but no documented API or target message ID. https://prod.cursor.com/docs/cli/reference/slash-commands

## 2026-11-09 DONE. provide more status on running server
rethinking the events update
currently the updates only show a one-liner on webui.
was thinking of maybe showing more?

/status seems useful.
like wut's the current version running, how to update, etc etc
which harness is ok? which harness is not?
and how many root folders and how many folders
and each folder how many sessions etc

running text logs? maybe dunnid?
if we have a featureful enough ahweb binary, we might not need?
we can just tell people to "ahweb logs" instead?

on the ui, it should be another "status" tab
(prob dunnid hotkey its fine)
but include it in the action, alongside the "tab btns"

## 2026-11-08 DONE. webui cli tab status
i wanna know the status of the cli tab.
when the ws is connected and running, vs its disconnected
if the ws for the cli is active, then add a solid dot state (the pending message status dot) on "cli tab"

if the ws is disconnected, then the dot should dissapear.

## 2026-11-08 PARK. webui seems abit slow
EDIT: prob not work doing for now, it complicates state handling on server side
only really do when we actually measure that its slow.

i think its becos it keeps calling the same /events all the time.
(which most times return the same state ish? and when busy=True, it will keep calling... much overhead?)
what can i do instead to make it faster?

websocket? but the mechanism for that seems to have a lot of overhead.

let's use long polling instead? /events will keep returning items, broken by newline.
every line is a jsonl, whatever that's returned now.
it will only close the conn when finally busy=false

else it will only update when there is any new event or when session state changes.
api side, maybe: on each session add a notification channel
it will keep pushing out new events/updates and be closed on busy=false
/events can loop on that channel instead.

webui update instead of having a loop that keep polling
just keep one connection then loop to parse the returns instead.

## 2026-11-08 DONE. delete old sessions
we want to delete old sessions to keep the api cache light
Adapters expose CanDelete() and Delete(*Session).
Delete() must be run thru the poll worker.

split the api into 2 steps, first step gets the preview using confirm=0
Returns {"planid":"...","data":{"foldername":{"delete":N}}}.
expires in 2mins.

after getting the preview, we can then execute the plan using confirm=1
recheck session before actually performing deletion

Web UI: Delete old sessions button, will open up dialog with days= input (default 8),
preview table, and confirmation with a permanent-deletion warning.

## 2026-11-07 DONE. fix CLI predictive echo
the CLI uses a local PredictiveEchoAddon bundled in web/lib/xterm/xterm.js
to show printable input before the server echoes it.
app_cli.js calls the addon directly and reconciles predictions against terminal output.
allowProposedApi is enabled so the addon can use terminal.unicode for cell widths.

## 2026-11-07 DONE. auto reconn when webui cli drop.
now cli tab keeps showing "cli disconnected" randomly
the reason is because websocket is being dropped

let's implement some sort of reconnect and redraw for cli tab
it should retry with exponential backoff.
note: use offset= so that we can replay from the correct chars.

## 2026-11-07 DONE. use server side for svg instead
we want the same svg for all webui connected to the same api.
use server identity, not the webui hostname and port.

add a /host, it should return normalized hostname+user+port+uname
lowercase and underscores only. same logic for rendering svg

## 2026-11-07 DONE. handle when harness is not ready
we need some sort of way to know if the harness is ready for use

Add `Ready() error` to `harness.Adapter`; nil means ready.
Startup logs errors and leaves unavailable adapters disabled until restart.

this means we have to look thru the adapter and decide
the best readiness check for each adapter.

## 2026-11-07 PARK. integration test for adapters
kinda like "full on" simulated integration test
with the gocode as blackbox, and match api calls and resp

but that means we need to replay stuff from adapter to harness
means we need to build some "hub" to capture all the rpc/html/cmd
but the hub nid to be designed to capture all required states

might be a big piece of work.
not that valuable if we are not gonna make that much changes
but will be good to have, if this project is arnd in the long run.

## 2026-11-07 DONE. table overview of adapter and features
look at all the adpaters.
add a markdown table to the readme
each row is one feature, each col one adapter

feature will include things like "have cost" or like "have % of context window"
look at all the adapter. come up with a list of features.
they should be marked with Y/N/?

Y means fully supported, N means no support, ? means partial?
make sure its consistent, if there is a N/?
then check that there is a note for that adapter in the README section

## 2026-11-06 DONE. consistent texting behavior with other ui
webui. prompt textbox, current shift+enter submits then enter add new lines.
other UI have this swapped. let's swap this behavior as well.
but on mobile, "enter" doesnt submit.

## 2026-11-06 DONE. installation and updates
install and update with `go install github.com/ongspxm/ahweb@latest`; requires Go 1.24 or newer.
no CI-built binaries or release needed.
still check for updates and announce when one is available, with the install command.

## 2026-11-06 DONE. auto-start
start ahweb at boot, without requiring login.
(ahweb install will add it to the system)
the rest of the cmds should ideally pipe to some cmd call directly (think: fork)

add `ahweb install`, `status`, `logs`, `restart`, and `uninstall` commands.
Linux: use a systemd user service with lingering.
macOS: use a launchd daemon that runs as the user; install needs admin permission.
note: maybe can go:build to handle different os

write me e2e tests, it should be integration style, running thru all the cmds
goal: if i run the test, i should be confident that the cmds run on the particular machine

## 2026-11-06 DONE. locally hosted lib files for webui
there is a lot of js files and css files being loaded
for libs and stuff. pull those down into web/libs/
then serve them from there.

we want to be standalone and not die due to random errs
like unpkg going down and stuff..

## 2026-11-06 DONE. driverjs walk through
basically get ready to launch webui. make 2 tours
first tour covers typical flow to "get first msg"
second tour should cover other webui features, wut the btns do, hotkeys etc

look at webui code and devlog and figure out what should make it into these 2 tours
i want the tour to be future proof
(aka future feature addition shouldnt easily spoil these tour)
tours now also adapt to mobile panels and skip desktop-only steps.

and also we shouldnt be adding alot of code to "complicate our curr codebase"
keep the tour implementation as clean and separated as possible.

## 2026-11-06 DONE. add hotkey hints to the ui
show a small label at the top of the btn as hints for hotkeys
triggered with a new btn with ? icon
press esc to close hints.

for those that are leader + X just show X in the hint
for those that are full hotkeys, put them in brackets, like "(ctrl+space)"

add it to the action list, but this "toggle hints" has no hotkeys by itself

## 2026-11-06 DONE. webui fixes
keyboard shortcuts dun work on mac (ctrl+shift+4 is screenshot wft)
change the tab to use JKL; instead, we prob dun have >4 tabs.

make the refresh btn also redraw the cli
when "cli disconnect" the stale text will stay on screen
the refresh btn should clean that up
(kinda like a tmux ctrl+b r, but ui)

add btns to cli tab so that i can use on mobile
keys like esc, tab, ctrl etc etc (copy design from termux)
also add 2 btns: one to increase cli font size one to reduce.
F+ and F- should trigger a xterm resize and init

when i click on the chat, the prompt textbox should be in focus

obs: when i sometimes send user msg, the chat panel doesnt scroll up
i suspect my msg might be too long and spoils the
"close to bottom" check.

DONE: add a loop to webui: every 30s, go and pull the latest list of chats
this is so that i can see new child chats or new chats not started
by this particular session.

## 2026-11-05 DONE. git view
i want to be able see git status changes.

api side. i want to add a endpoint that return git status
/git?folder=xxx will return the output of `git status -sb`
(basically each line will be 2 char + file name)

then /git?folder=xxx&file=xxx will return the output of git diff
if that file got no diff, or any error, we just return ""

on the webui side, we will add a new tab. called git
it will look like files tab with top and bottom.
the top will have a list (colored output of /git?folder=xxx output)
each line is a file, clickable

then the bottom will show the rendered diff
of the file that's open.

## 2026-11-05 DONE. webui hotkey support
i wan to be able to support hotkeys.

There are a few kinds of control
Set these for navigation.

ctrl+enter = "new chat".click()
ctrl+space = "stop chat".click()
ctrl+shift+1 = focus on the "send prompt"
ctrl+shift+2 = "files tab".click()
ctrl+shift+3 = "cli tab".click() + "xterm cli".click()

I wan to do tiered kind of controls
Aka, these will start with a leader (like in vim)
Leader defaults to Ctrl+' (ctrl + single quote)


Leader + p = focus on the curr project btn
Leader + w = focus on the curr worktree btn
Leader + c = focus on the curr chat btn

Then there is a set that is used for the btns in the top bar
The top bar currently have 3 btns, "add project", "switch" and "theme"
They should be in ordered from left to right

Leader + 1 = first btn (I think is add project)
Leader + 2 = second btn (...)
Leader + 3 = ...

Also: add a 4 btn there with a action icon that will pop up the actions dialog

(More about the actions dialog)
The top section will show the hotkeys
Basically a list of btns with with actions aligned left and muted "next key on the left"

Eg.
"Go to Project            p"
"Go to Chat            (Ctrl + Shift + 1)"
...

Brackets are for hot keys that are "from scratch" and doesn't use the leader.

At the bottom (scrollable) add a section that allows user to change the leader.

Mechanism: when leader is pressed the actions dialog will pop up, then if we follow up with another key, the dialog will close and the action will be performed.
Eg: I press leader, the action dialog pops up, I press p and then the dialog closes and the the first project btn is selected.

Future extension: actions in the action dialog that doesn't have a hotkey

This should be a pure webui side change. Put it in a app_hotkey.
All changes should be stored in localhost, never synced to server

## 2025-11-05 DONE. mosh like prediction for cli
on slow network, the cli is laggy and hard to use
add lightweight lib so taht we have predictive echo in cli tab

## 2026-11-05 DONE. new endpoint to remove projects
the api bit:
we have /addproject endpoint. add a /delproject endpoint
it should remove the project from the list of root folders.

instead of re-writing code to do the cleanup of the folders again
set the timestmap=0 so that it will rerun again on the next cleanup loop run.

on the webui, the project btn should have some way to show delete. suggest a ui

## 2026-11-05 DONE. cleanup old folders from time to time in api
i wan to reduce cache on api server.
run a loop (configurable, default every 5mins)

when this loop run, log out the final number of "active folders"
skip log if no change.

loop should go thru the git root folders
relist the active folders. those folders that are not active anymore
we go in and Cleanup() all the chats
then remove the folder from the main_xxx cache

this should help to remove folders (which are outdated old worktrees)
note: and also clean up the cli session (for webui cli tab)

## 2026-11-05 DONE. helper hint for redrawing CLI
add a small line that says soemthing along the lines of
if cli disconnect, use F+ and F- to redraw the cli
the desktop it should appear on the left of the 2 btn: (text) (F+) (F-)
then on mobile it should appear at the top of the 2 btn rows
compact small font maybe

## 2026-11-03 DONE. CLI tab
i want cli access

API side. I want each worktree to have their own terminal. The cache will be per realfolder, and points to a CLISession
Each CLISession holds a PTY session (creak/pty), and a 256kb rolling ring buffer to store pty output.

New API endpoint /cli?real_folder=xxx
This returns a websocket connection (coder/websocket)
If no CLISession, will init one
If already have one, will pipe pty ring buffer to output

All ws inbound msgs will be piped to CLISession verbose. Output will be streamed to websocket as output verbose as well.

Add a config for default shell to run, defaults to bash.
All the cli relevant code should be in main_cli.go, new file.

Terminal side. Add a new tab called CLI, it should show a terminal pane (xterm.js) it should capture all keystrokes then pipe it over the websocket to the API. Note: we also want to handle resize and all.

Check the new dependencies listed here evaluate if they are the most modern lightweight variant of whatever they are supposed to do.

## 2026-011-02 DONE. webui add files tab
The API is already done and should be sufficient.
The files UI should be one of the tabs in webui.
The files tab should be split into 2 parts, top and bottom.

Top part display directory listing.
Dirs appear first, then files
Then click dirs to open, and reveal files inside
Nested should work.
(Note: double check the API shows hidden dotfiles as well)

Bottom is file view.
If it's text file then display with overflow-y=scroll.
If it's img/video/any format browser can embed file then html native display.
Else it binary or anything else, then say binary can't display

Text file display have a margin on the left side, to show line numbers.

## 2026-10-28 DONE. adding folders + worktress + chats split
changes on both the api and the webui

(for api: first stage just raw folder, second stage is worktrees)
in api, now i want to store a list of "gitRootRealDirs"
this list will be saved in config, newline separated list
on startup will go and populate the stuff for all these folders (main and worktrees)
when i "open a new folder", i will run cli git, the config will only save the git root tree
but will the git worktrees will be processed as well

ui side:
now the session panel is one big vertical panel
split into 3. the top (called "projects") is to list all the git root real dirs
then the middle panel is call "worktrees", this will list all the worktrees for that project
then last one is called chats, this will list the chat of the "specific worktree" (like wut we have now)

im thinking we have 3 part, each part is top title, below content
clicking on the title folds the content.
the effect i wan is: all opened parts should try to take up most of the remaining space
best if pure css (see if doable)

add a btn beside the curr webui light/dark btn
it be used to add projects to the api
is the files endpoint so that i can add dirs to the project list

on mobile. only one part can be opened at one time, the rest will be folded.

## 2026-10-29 DONE. parent and child sessions
we wan to display sub sessions.
this means api need to expose some kind of parent_sessid
but most of the render logic will be on webui

note: webui should only show max one depth
all those with no parents will be level0
then evetything else level1

on sess panel, we will use the same sorting metrics at both levels
tstamp=0 first. else, desc tstamp

## 2026-10-28 DONE. add svg favicon
we want to be able to recognize which server is running.
we can do that thru favicon from svg
make it 3char, that the host name
then the first letter upper-cased, that will be the first char
the second and third char is obtained by adding all the ord(c) of every char in hostname
then mod 99, zero padded 2 chars
forming the 3char svg favicon

## 2026-10-28 DONE. Make mobile version of webui
we want to make mobile version of webui

Current: there is a panel on the left for listing the chats, then a panel on the right for rendering the chat messages.

Non-mobile layout
Current panel for listing sessions, rename it #panel-sessions
Current panel for rendering chat, rename it #panel-chats
Add a new panel name it #panel-workspace, we will later add tabs to this for other features.

It should have non mobile default layout of left is panel-session (default 20rem), right is #panel-chat (default 30rem), the center is panel-workspace (rest of the space), but empty for now.

Panel-workspace will have a horizontally scrollable tab bar at the top
which will show all the tabs. For now, put in tabs1 and tabs2. Then create #tab-1 and #tab-2 in panel-workspace below the tab bar.

On mobile view. There is one tab bar at the top, first tab is sess, second is chat, then the rest of the tabs from panel-workspace.
Then at the bottom will display whatever tab is active.

## 2026-10-26 DONE. move last_opened to server side
I want to know which messages are new when I open a new webui session. To do this, we shift the logic for "last_opened" onto API side

Currently. Last_opened is only tracked on webui. (How it's used for computation and display won't change)
New. On main.go, we will init a new map[real folder][sessid]timestampMs called session LastOpened
If reading from map and key doesn't exist, init to serverStartTimestampMs

LastOpened stays outside Session; its map reads and writes use app.mu. Session event access keeps its existing Session.Mu protection.

Everytime /prompt is called, the current timestamp will be written to it. This last opened timestamp will be return on /list
/events will now take in a param called opened, a bool. Webui will send opened=1 if the chat is the currently opened one, else opened=0.
When opened=1, we will update the last_opened to curr timestamp.

Webui will no longer set last opened, /events will return it and the update new done in UpdateChat()

## 2026-10-20 DONE. support sending imgs to chat.
we want to be able to send imgs thru the webui.

these will happen in 4 stages, 2 for reading, 2 for writing, each major chunk, split into api and web ui.

1. api reading of imgs: /events should somehow be able to return imgs, maybe a link
    - DONE: let's build a /file and /files endpoint first
    - DONE: then we make /events return imgs as inline data URIs
2. DONE: webui render of imgs from prev chats.
3. DONE: api receiving imgs from /prompt. implemented as PromptMsg vs SendingMsg and PromptImages and SendingImages
4. DONE: webui form to send imgs

## 2023-10-24 REVIEW. ui fixes
x sess list need to update busy status
x sess list needs to stop re-ordering the session
x remove ugly loading bar for chat
x pi adpater needs to read error msgs
x coloring the activity for succ vs error

## 2023-10-23 DONE. double check connection on Connct() for prime adapter
we want to fix the case where prime session sometimes expire
convention: after Connect() is called, the connection should be live and ready to use.

## 2023-10-23 DONE. webui make thinking part of the activity block
we want a more compact view.
instead of closing the activity block when there is a thinking block
treat the thinking block as an activity so that the final chat look more compact.

## 2023-10-23 DONE. webui stop scrolling down all the time
when i reading past chats, and new msgs come in
leave it, dunnid to scroll to the bottom

## 2023-10-23 DONE. webui only load chats it needs, so that we reduce mem usage on browser.
webui should only load the chats it needs
because now full chat can be very heavy, with imgs and all.
server continue having everything loaded, ready to reply

## 2026-10-23 REJECTED. use pi in the daemon pattern.
pi doesnt native have a daemon, if we want to do that, we will have to ship some sort of
pi-daemon then connect using unix sockets, but then we will have to replicate all the "state taking care" logic
so let's leave that aside for now

## 2026-10-23 DONE. handle "display of name" for new sessions
when we start new sessions, we want the webui to display its name, instead of just the sessid

prev implementation was messy, it oni did the 140char population of the name in listSesions
now we added a explicit FirstUserMsg, and that will be used in main.go when we need the sesion name
then all the adapters can cleanly populate the fields and we do the 140chars hacky oni in one place.

## 2026-10-23 DONE. fix harness for new session is wrong err
bug: when i start new session from webui, i start in prime, but the harness displayed is pi
reason: we dun return harness as part of /prompt so have no info and it fallback to "pi"

## 2026-10-21 DONE. add prime-agent adapter
prime agent should always communicate using daemon. send to one instant to reduce load on the system.

some notes: listSession do pure file reading, just like in pi
also updated webui to support multiple harness
when daemon is down on Connect(), we will have logic to start it up (dial loop)
CleanUp() might actually kill the session (if we are the only one using it -- aka stop the prime ipynb)

## 2026-10-21 DONE. move handleFile to main_file

we want to have cleaner split of code.
esp later when main will have different features, like git and terminal
so we are moving "feature specific stuff" to different main_xxx files
most of the harness stuff will move into main_harness (later)
and main.go will be strictly used for plumping only

## 2026-10-21 DONE. update settings to return full set of settings
we want to be able to pull all settings without having to do it one-by-one in multiple queries
when key=xxx param not set for /settings, it will return the full dict.

## 2026-10-21 DONE. support /file and /files endpoint
we want this so that we can support generic loading of files from the webui, which enables img loading and sending

we just need to have a /file endpoint, one single endpoint
if its a dir, it will return json of the dir listing
else it will serve the raw file
if not found, then it will err

original design:
/file endpoint that can return raw files from the system
and a /files endpoint that do file listing.
both should work relatively to realpath folder

## 2026-10-20 DONE. webui to show "pending msg" + "busy"

we want to be able to reflect chat session status in the webui.

current: its a progress bar at the top of the session card on the sess list.
new: pulsing circle (use a pico css color) for busy. solid circle for pending messages.

logic for "pending msgs":
- when page loads, init var tstamp0 as the current time
- in webui chat, add a last_opened=tstamp0 to the chat in CACHE
- when poll rets and i happen to be on that chat, update that last_opened to the last tstamp received on the sess

logic for rendering:
- pending = last_tstamp > last_opened
- if busy, render busy, else if pending render pending, else nothing
- pulsing circle should be at the right most of the second line of the session card.

## 2026-10-20 DONE. webui suporrt reasoning levels

## 2026-10-19 DONE. app.js and gocode is in acceptable shape, we will use this as a base to build upon.

## 2026-10-12 DONE. Syncing webui and API endpoint chat cache

We want to standardize chat state syncing between webui and API.

On webui, CacheChat[realpath][sessid] = {events=[...], stats0, stats1, stats2..., queued=, busy=, tstamp=} the statsXXX refers to those token stats for the specific chat. (Hint: tstamp is last_timestamp in API)

On the webui, there should be a fn, updateChat(realpath, updatedChat) where chat is a dict with keys defined above (plus an additional sessid).

all the fields should just be replaced if the field exist in updatedChat but not in cache, except events.

For every message in updatedChat.events, it should have a int seq. We then set SpecificCacheChat.events[seq] = msg. Special case: if updatedChat.events[0].seq=0 then we will do a SpecificCacheChat.events=[] to reset first.

All the API endpoints should be this format output. Every endpoint call for specific chat should return something of this json (only included updated fields). That result should be directly passed into updateChat fn.

IMPT: no changes to the way the API internally represents data. Just the API formatting and webui.

## 2026-10-09 DONE. refactoring Model
we want to be able to "parse id back" into Model for prompt sending.

i wan to modify harness.Model
to only have Harness, ID, Reasoning, DefaultReasoning
instead of having provider and id for pi
it will have just one ID, which is "provider/id"

then GetModels will now return map[modelid]Model instead
that can be cached in main under map[harness][modelid]Model
that i can use later in handlePrompt (dunnid do now)

also: note the change from ReasoningIdx to Reasoning
we store string now. empty string means nil

## 2026-10-09 DONE. sendPrompt draft
logic for `sendPrompt(*Session)`. if s.PromptModel and s.promptReasoningIdx not set

then after that we will work on piAdapter.SendPrompt()
it will set the model and reasoning level, then push s.QueuedMsg into the rpc session as a fn call
then set busyCli=true

ui expectation: when i click the "send btn", it will first show some sort of loading (maybe replace the send button with sending?)
then when the api returns back the full queuedMsg, the btn will turn back to send, and the queuedMsg as returned by the api will be displayed.

extension of ui expectation: when i click stop (the stop btn will have its icon replaced?)
when the api return back, it will give the queuedMsg, and then we will populate the prompt text box with this queuedMsg.
and HandleStop() should also clear the s.QueuedMsg.


## 2026-10-08 DONE. Update Adapter interface to have `CleanUp(*Session)` fn
we want to not hog resource, cmd, stdin and stdout is exp
Cleanup() will unset all these. should be trigger by main loop only
after some X secs have passed of no activity

## 2026-10-07 DONE. update app.sessions to always hold pointers
we want to have a ez way to make sure everything is by reference and not by object.
this means that we store pointers on app.sessions instead of the actual obj
actual obj is implicitly stored and created when we "init" the session.
we choose to do it implicitly because it makes the pointer pattern easier to use, no need for copying

## 2026-10-07 DONE. never send adapter fn call directly. it can only be done in the main poll loop
we want to make sure there is only 1 place that a session is actually touched. this means we dunnid to deal with pesky mu in the connections
this means that by design, we should never call the adapter fn directly, but store enough states on the Session obj such that
in the loop, we have all the data we need to call the fn (like Msg for SendPrompt)
maybe we will have exceptions? like stop?
updated README.md

## 2026-10-07 DONE. introduction of SessionLite vs Session
we want to have the actual session object stored in main, but need the adapter.ListSessions() to be the one that pull data out
so we have the SessionLite that oni stores metadata, then upgrade it to a full session when it reaches "main space"

## 2026-10-05 DONE. all params should be in settings json
we want to have one standard place for all the configuration to sit. not some in the cli args, some in settings file.
Here, we choose to store everything in setings file. It is storage backed by default, so has consistency across sessions.

## 2026-10-01 DONE. clean design for busy state.
We want to have consistent busy state. here is design draft
Sess polling. Logic for restart.

change such that each sess now just have 2 busy flags.
- busyMsg is the busy flag based on event history. Curr logic is when (last is assistant and last_timestamp >10s) or (last_timestamp >60s). Implementation is no adapter specific
- busyCli is the busy flag based on CLI state, this will be set to true if the CLI session is in pending, compacting, etc etc basically if the session is running something. Implementation is adapter specific.

the session struct should be cross-adapter
there should be a `pollSession(s *session)` in main.go and a adapter specific one in `LoadEvents(s *session, doFullHistory bool)`

in the loop, the pollSession will be called for each session
which will trigger the adapter specific LoadEvents.
the loadEvents will populate the session.history and busyCli flag of the session.

- busyMsg should only be updated at the end of pollSession. it should oni use the information stored into the session struct
- busyCli should only ever be updated at end of loadEvents
- session.emptyCnt store the number of polls in which the len(events) doesnt change, and should be updated at end of pollSession

also updated api endpoints:
- /events dun process -N now.
- it stills process -1, when that is sent, set s.doFullHistory=true and s.busyCli=true
- events returned from /events will now have seq, which is idx of events and very first event has seq=0

rough shape
```
func pollSession(s *session) {
    cnt0 := len(s.events)

    doFullHistory = s.doFullHistory || s.emptyCnt > conf.NumEmptyPollBeforeCLIReset
    if session.harness == "pi" { loadEvents(s, doFullHistory) }
    if cnt0==len(s.events) { s.emptyCnt++ }

    if doFullHistory { s.sendFullHistory = false; s.emptyCnt = 0; }
    ... set s.busyMsg from s.events ...
}
func webHandlerEvents(startFrom int, ...) {
    s = ... get correct session ...
    if startFrom == -1 {
        s.doFullHistory = true
        s.busyCli = true
        startFrom = 0
    }

    return { events: s.events[startFrom:], busy: s.busyMsg || s.busyCli, ... }
}

// adapter specific
func piLoadEvents(s *session, doFullHistory) {
    s.busyCli = false
    if s.cli && ... some pi specific checks ... { s.busyCli = true; }
    if !s.busyCli && doFullHistory { ... code to restart cli session ... }

    if (doFullHistory) { s.events = ... full history ... }
    else {
        newEvents = ... partial poll from len(s.events)-2 ...
        ... update the s.events ...
    }
    ... update other s.vars ...

    if s.cli && ... some pi specific checks ... { s.busyCli = true; }
}

// on the ui
handleEvents(...) {
    ... if empty then skip ...
    if evts[0]["seq"]==0: CACHE[session]["events"] = []
    for evt in evts:
        CACHE[session]["events"][idx] = evt
}
```


## 2026-10-01 DONE. making gocode poll sessions parallelly
We want to speed up the wall time spent on getting the state ready on startup. At the cost of having lower level orchaestration code, we want to have control over them amt of resources we use. Therefore we will have poll loop populate the work queue, which is picked up but the list of workers. Instead of "event based style", where one session is one goroutine.

some design notes: we dunnid to have too many additional mutex, just use existing one if possible.
we only allow one big loop at one time, so no need to dedup poll attempts.
BUT /events still sometimes trigger the poll, we will fix that later.

## 2026-09-28 DONE. reduce actual calls to harnesses. make /events always return cached only. except <0 ones
we want to reduce the number of calls made to the harness. we do that by moving the "poll loop" into the gocode, (and therefore all /events calls will just read from gocode cache). We will only have 1 "actor" that calls the harness, but will pay in slight complexity in gocode.

## 2026-09-24 DONE. queue msgs
we want to be able to queue msgs. behavior: when prompt come in, we should do /events, with startFrom, if its not busy, then we send. if its busy, we add into queue. /events will know return a new val, called queue. new msgs are added on with /n/n in between.

## 2026-09-24 DONE. /events allow force with actual msg cnt
we want to force restart the viewer but dun want the full history. so change in convention. <0 means that want to forceRestart. and we will always use the "partial history" mode. except -1 which will read full history.

## 2026-09-24 storing settings in the api
we want to be able to store settings for across refreshes, like model used. therefore building generic set / get key-value datastore that can fit that fn. endpoint will be like /settings?key= if GET will be like returning it, then POST will be setting it. always return string, empty string means nothing.

save across restarts by saving to file.

## 2026-09-24 DONE. ui. add lucide for icons
we want to make site more compact, using icon pack, lucide is light choice, svg, with js helper, high level of control for syling with css

## 2026-09-24 DONE. make /events start_from=-1 means force the go code to pull full history
we want to be able to force pull history. this is useful when the state of the session get stuck in a weird state.

## 2026-09-23 DONE. /list returns harness instead of event count
we want to speed up /list. remove the per-session get_messages RPC call and return the static harness name `pi` plus the latest event timestamp, falling back to the file modification timestamp.

## 2026-09-23 DONE. functionality to swap model
we want to control the model we use. this needs changes to the api, we need to add a /models endpoint that returns list of available model, and the ability to pass that into /prompt.

## 2026-09-23 DONE. rendering markdown in ui for assistance text msg only
we want to improve scanability of replies. but we dun wan markdown to be applied acrossed. so we selectively apply it in the UI only for assistant text msgs. it should be a pure frontend behavior, with as light a markdown renderer library as possible.

we choose micromark (small + keep raw HTML disabled by default) + micromark-extension-gfm (for tables, task lists, strikethrough, and GFM links)

## 2026-09-23 DONE. /events to have a new busy flag
this is to indicate the "harness is working". best if the source is from rpc, else can infer busy=false if "last msg is assistant out" + "last msg is >10s ago". this is to be used in ui to show state, and control api flow.

## 2026-09-22 DONE. using standardized styling
we choose pico.css over other options because of its "default style" (so we dun nid to include much styling ourselves) + small size + have sufficient features for layout + styling (all that we need)

## 2026-09-22 DONE. API design + rough shape of frontend code
All endpoints should have the folder param, those that target specific session should have sessid param

/list should return the full list of sessions
/events return list of events. If not yet loaded, should go poll all previous messages. Optionally should have a "start_from" param so we dun need to always pull from history start.
/prompt to send prompt to session
/stop to stop the session

Expected ui: if I click on existing chat, the events will be called with 0, then all history will be pulled and displayed

Expected code shape on ui.
There will be a loadSessions(folder) that will populate the metadata portion + list of sessions
loadSession(folder, sessid) will pull and populate the chat.
Best use htmx for clean interaction

Always cache results locally (some design to do here - can be either indexdb or local var CACHE, but let's start with local var for simplicity) when pulled
so the load fns will follow the flow of "render from cache, then go pull and update data source, the do render after updated data"
Best if those ui components have some .cached class on the respective container that show visual hint that is cached info, like diff color or border or etcetc
Then after the full load the class can be removed

as far as possible, use rpc-ish mode, so that we dunnid to parse raw info ourselves

## 2026-12-04 DONE. webui. send prompt mid turn
why. Waiting for a busy session to finish makes steering slower; adapters differ in native mid-turn support.
fix. Add a “Send prompt mid turn” checkbox above send buttons. When checked, steer if adapter supports it; otherwise stop active operation, then send prompt instead of queueing. Keep normal send behavior as queueing while busy.
shape. Route choice through main poll loop and adapter capability; retain stop-then-send fallback so every harness can accept input. Update webui and API only as needed.
worktree: merged into main
