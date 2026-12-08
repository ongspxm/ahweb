/*
 * naming conventions:
 * - fns that draw stuff are named renderXXX(), under the `=== rendering` header
 * - fns that makes api calls are named apiXXX(), under the `=== api calls` header
 * */

import { gfm, gfmHtml, micromark } from "/lib/markdown/markdown.js";

// mermaid utils
let mermaidID = 0,
	mermaidLoad = null;
function _loadMermaid() {
	if (window.mermaid) return Promise.resolve(window.mermaid);
	if (mermaidLoad) return mermaidLoad;
	mermaidLoad = new Promise((resolve, reject) => {
		const script = document.createElement("script");
		script.src = "/lib/mermaid/mermaid.min.js";
		script.onload = () =>
			window.mermaid
				? resolve(window.mermaid)
				: reject(new Error("mermaid failed to initialize"));
		script.onerror = () => reject(new Error("Could not load mermaid"));
		document.head.append(script);
	}).catch((err) => {
		mermaidLoad = null;
		throw err;
	});
	return mermaidLoad;
}
function _renderMermaid(source, diagram) {
	const theme =
			document.documentElement.dataset.theme === "dark" ? "dark" : "default",
		renderID = (diagram.renderID || 0) + 1,
		id = `ahweb-mermaid-${++mermaidID}`;
	diagram.renderID = renderID;
	const promise = _loadMermaid()
		.then((mermaid) => {
			mermaid.initialize({
				startOnLoad: false,
				securityLevel: "strict",
				suppressErrorRendering: true,
				theme,
			});
			return mermaid.render(id, source);
		})
		.then(({ svg }) => {
			if (diagram.renderID === renderID) diagram.innerHTML = svg;
			return svg;
		})
		.catch((err) => {
			document.getElementById(id)?.remove();
			document.getElementById(`d${id}`)?.remove();
			document.getElementById(`i${id}`)?.remove();
			if (!window.mermaid) diagram.renderPromise = null;
			if (diagram.renderID === renderID) {
				const pre = document.createElement("pre"),
					code = document.createElement("code");
				code.textContent = `Could not render diagram: ${err.message}`;
				pre.append(code);
				diagram.replaceChildren(pre);
			}
			return null;
		});
	diagram.renderPromise = promise;
	return promise;
}
function _openMermaidTab(source, diagram) {
	const tab = window.open("about:blank", "_blank");
	if (!tab) return;
	tab.document.title = "Mermaid diagram";
	tab.document.body.textContent = "Rendering diagram...";
	const promise = diagram.renderPromise || _renderMermaid(source, diagram);
	promise.then((svg) => {
		if (!svg || tab.closed) return tab.closed ? undefined : tab.close();
		const dark = document.documentElement.dataset.theme === "dark";
		const svgDoc = new DOMParser().parseFromString(svg, "text/html"),
			root = svgDoc.querySelector("svg");
		if (!root) return tab.close();
		root.removeAttribute("width");
		root.removeAttribute("height");
		root.style.removeProperty("max-width");
		root.style.removeProperty("min-width");
		root.style.removeProperty("height");
		root.style.width = "100%";
		root.style.height = "auto";
		const scalableSVG = root.outerHTML;
		const html = `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Mermaid diagram</title><style>*{box-sizing:border-box}html,body{margin:0;width:100%;height:100%;overflow:hidden}body{font-family:system-ui,sans-serif;background:${dark ? "#11191f" : "#fff"};color:${dark ? "#cfd9e2" : "#111"}}#toolbar{position:fixed;z-index:1;display:flex;align-items:center;gap:.35rem;height:2.75rem;padding:.35rem .5rem;border-bottom:1px solid ${dark ? "#2d3a42" : "#ddd"};background:${dark ? "#11191f" : "#fff"}}#toolbar button{height:2rem;margin:0;padding:.25rem .6rem;width:auto;font:inherit;cursor:pointer}#toolbar button:disabled{cursor-not-allowed;opacity:.5}#status{min-width:3.5rem;font-size:.75rem;text-align:center}#stage{width:100%;height:100%;padding:3.35rem 1rem 1rem;overflow:auto;background:${dark ? "#11191f" : "#fff"}}#diagram{width:100%;min-height:100%}#diagram svg{display:block;width:100%;max-width:none;height:auto;margin:auto}</style></head><body><div id="toolbar"><button id="out" type="button" aria-label="Zoom out" title="Zoom out">−</button><button id="in" type="button" aria-label="Zoom in" title="Zoom in">+</button><button id="reset" type="button" aria-label="Reset zoom" title="Reset zoom">Reset</button><span id="status">100%</span></div><div id="stage"><div id="diagram">${scalableSVG}</div></div>		<script>let zoom=100;const diagram=document.getElementById("diagram"),status=document.getElementById("status"),out=document.getElementById("out"),inBtn=document.getElementById("in");function setZoom(next){zoom=Math.max(10,Math.min(500,next));diagram.style.width=zoom+"%";status.textContent=zoom+"%";out.disabled=zoom===10;inBtn.disabled=zoom===500}inBtn.onclick=()=>setZoom(zoom+10);out.onclick=()=>setZoom(zoom-10);document.getElementById("reset").onclick=()=>setZoom(100);window.addEventListener("load",()=>{try{URL.revokeObjectURL(location.href)}catch{}});setZoom(100);</script></body></html>`;
		const url = URL.createObjectURL(new Blob([html], { type: "text/html" }));
		tab.location.replace(url);
	});
}
new MutationObserver(() => {
	document.querySelectorAll("#messages .mermaid-code").forEach((wrapper) => {
		const code = wrapper.querySelector("code.language-mermaid"),
			diagram = wrapper.querySelector(".mermaid-diagram");
		if (code && diagram && !diagram.hidden)
			_renderMermaid(code.textContent, diagram);
	});
}).observe(document.documentElement, {
	attributes: true,
	attributeFilter: ["data-theme"],
});

// actual utils
const $ = (s) => document.querySelector(s);
const CACHE = { chats: {} };
const enc = encodeURIComponent;
let folder = "",
	sessid = null,
	lastSeq = 0,
	nextStartFrom = null,
	seen = new Set();
let chatPinned = true;
let tools = new Map();
let eventsCard = null,
	eventsList = null,
	eventsLabel = null;
let models = {},
	config = {};
let modelReasoningDirty = false;

const eleDir = $("#directory"),
	eleNoticeArea = $("#notice-area"),
	eleNoticeList = $("#notice-list"),
	eleChatStatus = $("#chat-status"),
	eleUsage = $("#usage"),
	eleQueued = $("#queued-prompts"),
	eleQueuedWrap = $("#queued-wrap"),
	eleChat = $("#messages"),
	eleSess = $("#chats-list"),
	eleProjects = $("#projects-list"),
	eleWorktrees = $("#worktrees-list"),
	eleBreadcrumbProject = $('[data-breadcrumb="project"]'),
	eleBreadcrumbWorktree = $('[data-breadcrumb="worktree"]'),
	eleFolder = $("#session-folder"),
	eleCount = $("#session-count"),
	elePrompt = $("#prompt"),
	eleImageInput = $("#prompt-images"),
	eleImagePreview = $("#image-preview"),
	eleModel = $("#model"),
	eleModelDefaultStatus = $("#model-default-status"),
	eleModelList = $("#model-list"), // used to support auto complete
	eleReasoning = $("#reasoning"),
	eleHarness = $("#harness"),
	eleRefresh = $("#refresh");

eleChat.addEventListener("scroll", () => {
	chatPinned =
		eleChat.scrollHeight - eleChat.scrollTop - eleChat.clientHeight < 80;
});
const realFolder = {};
let promptImages = [];
let projectRoots = [],
	selectedProject = "",
	worktreePaths = [],
	selectedWorktree = "";
const initialLocationParams = new URL(location.href).searchParams;
let initialLocationPending = true;
let workspaceRefreshRunning = false;

// === utils + state actions
function writeLocation(project, worktree, sessid) {
	const url = new URL(location.href);
	if (project) url.searchParams.set("project", project);
	else url.searchParams.delete("project");
	if (worktree) url.searchParams.set("worktree", worktree);
	else url.searchParams.delete("worktree");
	if (sessid) url.searchParams.set("sessid", sessid);
	else url.searchParams.delete("sessid");
	history.replaceState(history.state, "", url);
}

function localISO(timestamp) {
	if (!Number.isFinite(timestamp) || timestamp <= 0) return "";
	function _pad(value) {
		return String(value).padStart(2, "0");
	}
	const date = new Date(timestamp);
	if (Number.isNaN(date.getTime())) return "";
	const offset = -date.getTimezoneOffset();
	const sign = offset < 0 ? "-" : "+";
	const minutes = Math.abs(offset);
	const zone = `${sign}${_pad(Math.floor(minutes / 60))}:${_pad(minutes % 60)}`;
	return `${date.getFullYear()}-${_pad(date.getMonth() + 1)}-${_pad(date.getDate())}T${_pad(date.getHours())}:${_pad(date.getMinutes())}:${_pad(date.getSeconds())}${zone}`;
}

function clearQueuedPrompts() {
	eleQueued.textContent = "";
	eleQueuedWrap.hidden = true;
}

const notices = new Map();
const noticeTimers = new Map();
function setNotice(id, message) {
	clearTimeout(noticeTimers.get(id));
	if (message) notices.set(id, message);
	else notices.delete(id);
	if (message)
		noticeTimers.set(
			id,
			setTimeout(() => setNotice(id, ""), 8000),
		);
	else noticeTimers.delete(id);
	eleNoticeList.replaceChildren();
	for (const [key, text] of notices) {
		const item = document.createElement("article"),
			content = document.createElement("span"),
			dismiss = document.createElement("button");
		item.className = key === "error" ? "notice-item error" : "notice-item";
		item.setAttribute("role", key === "error" ? "alert" : "status");
		content.textContent = text;
		dismiss.type = "button";
		dismiss.className = "outline secondary btn-cleanup";
		dismiss.setAttribute("aria-label", "Dismiss notice");
		dismiss.innerHTML = '<i class="icon icon-x"></i>';
		dismiss.addEventListener("click", () => setNotice(key, ""));
		item.append(content, dismiss);
		eleNoticeList.append(item);
	}
	eleNoticeArea.hidden = notices.size === 0;
}

window.setNotice = setNotice;

function setError(message) {
	setNotice("error", message || "");
}

function cachePath(folder) {
	return realFolder[folder] || folder;
}

function updateSessionCache(listedFolder, body) {
	const realpath = body.folder || listedFolder,
		oldChats = CACHE.chats[listedFolder];
	realFolder[listedFolder] = realpath;
	let chats = CACHE.chats[realpath];
	if (!chats) chats = CACHE.chats[realpath] = {};
	if (oldChats && oldChats !== chats) {
		Object.assign(chats, oldChats);
		delete CACHE.chats[listedFolder];
	}
	const sessions = body.sessions || [],
		listed = new Set(sessions.map((session) => session.sessid));
	for (const id of Object.keys(chats))
		if (!listed.has(id)) {
			const chat = chats[id];
			if (chat.busy || chat.queued) continue;
			stopPollSess(realpath, id);
			delete chats[id];
		}
	for (const session of sessions) {
		const { last_timestamp, ...fields } = session;
		let chat = chats[session.sessid];
		if (!chat)
			chat = chats[session.sessid] = {
				sessid: session.sessid,
				events: [],
				stats: null,
				queued: "",
				busy: false,
				tstamp: null,
			};
		Object.assign(chat, fields, { tstamp: last_timestamp });
		if (session.busy) startPollSess(realpath, session.sessid);
	}
	return sessions;
}

function chatInfo(f, id) {
	return CACHE.chats[cachePath(f)]?.[id];
}

function currentHarness() {
	return (
		(sessid && chatInfo(folder, sessid)?.harness) || eleHarness.value || "pi"
	);
}

function updateChat(realpath, updatedChat) {
	const { sessid: id, events, resetEvents, ...fields } = updatedChat;
	if (!id) return null;
	realpath = cachePath(realpath);
	let chats = CACHE.chats[realpath];
	if (!chats) {
		chats = {};
		CACHE.chats[realpath] = chats;
	}
	let chat = chats[id];
	if (!chat) {
		chat = chats[id] = {
			sessid: id,
			events: [],
			stats: null,
			queued: "",
			busy: false,
			tstamp: null,
		};
	}
	if (Array.isArray(events)) {
		if (resetEvents || events[0]?.seq === 0) chat.events = [];
		for (const event of events)
			if (Number.isInteger(event?.seq) && event.seq >= 0)
				chat.events[event.seq] = event;
	}

	Object.assign(chat, fields);
	if (realpath === cachePath(folder)) renderSessCard(chat);
	renderProjectLists();
	return chat;
}

function nextEventSeq(events) {
	let max = -1;
	for (const event of events)
		if (Number.isInteger(event?.seq) && event.seq > max) max = event.seq;
	return max + 1;
}

function reconcileChildren(parent, desired) {
	for (let i = 0; i < desired.length; i++) {
		const current = parent.childNodes[i];
		if (current !== desired[i])
			parent.insertBefore(desired[i], current || null);
	}
	while (parent.childNodes.length > desired.length) parent.lastChild.remove();
}

function emptyText(parent, text) {
	return (
		[...parent.childNodes].find((node) => node.nodeType === Node.TEXT_NODE) ||
		document.createTextNode(text)
	);
}

// === polling stuff
const polling = {};
function stopPollSess(f, id) {
	f = cachePath(f);
	const sessions = polling[f];
	if (!sessions || !Object.hasOwn(sessions, id)) return;
	clearTimeout(sessions[id]);
	delete sessions[id];
	if (!Object.keys(sessions).length) delete polling[f];
}

function startPollSess(f, id) {
	f = cachePath(f);
	let sessions = polling[f];
	if (!sessions) {
		sessions = {};
		polling[f] = sessions;
	}
	if (Object.hasOwn(sessions, id)) return;

	const _doPoll = async () => {
		if (!Object.hasOwn(sessions, id)) return;
		const wasBusy = chatInfo(f, id)?.busy === true;
		try {
			const chat = chatInfo(f, id);
			const start = nextEventSeq(chat?.events || []);
			const harness = chat?.harness || "pi";
			const response = await fetch(
				`/api/events?folder=${enc(f)}&sessid=${enc(id)}&harness=${enc(harness)}&start_from=${start}&opened=${f === cachePath(folder) && id === sessid ? 1 : 0}`,
			);
			if (!response.ok)
				throw new Error(`events request failed: ${response.status}`);
			const body = await response.json();
			if (!Object.hasOwn(sessions, id)) return;
			const updated = updateChat(f, { ...body, sessid: id });
			if (wasBusy && !updated.busy) {
				setTimeout(async () => {
					const harness = chatInfo(f, id)?.harness || "pi";
					const response = await fetch(
						`/api/events?folder=${enc(f)}&sessid=${enc(id)}&harness=${enc(harness)}&start_from=-1&opened=${f === cachePath(folder) && id === sessid ? 1 : 0}`,
					);
					if (!response.ok) return;
					const body = await response.json();
					const oldEvents = chatInfo(f, id)?.events || [],
						newEvents = body.events || [];
					const eventsUnchanged = oldEvents.length === newEvents.length;
					const updated = updateChat(f, {
						...body,
						sessid: id,
						resetEvents: true,
					});
					if (f === cachePath(folder) && id === sessid) {
						if (!eventsUnchanged) {
							renderReset();
							renderEvents(newEvents);
						}
						renderBusy(updated.busy);
						renderQueuedPrompts(updated.queued, updated.queued_images || []);
						renderStats(updated.stats);
					}
					if (updated.busy || updated.queued) startPollSess(f, id);
				}, 5000);
			}
			if (f === cachePath(folder) && id === sessid) {
				renderBusy(updated.busy);
				renderEvents(body.events || []);
				renderQueuedPrompts(updated.queued, updated.queued_images || []);
				renderStats(updated.stats);
			}
			if (f === cachePath(folder)) renderSessCard(updated);
		} catch {
			// Keep polling after transient errors if the session is still active.
		}
		if (!Object.hasOwn(sessions, id)) return;
		const chat = chatInfo(f, id);
		if (chat?.busy || chat?.queued) sessions[id] = setTimeout(_doPoll, 1000);
		else {
			delete sessions[id];
			if (!Object.keys(sessions).length) delete polling[f];
		}
	};
	sessions[id] = setTimeout(_doPoll, 0);
}

// === rendering
function renderStats(stats) {
	function _formatTokens(n) {
		if (!Number.isFinite(n)) return "?";
		if (n < 1000) return String(n);
		if (n < 10000) return `${(n / 1000).toFixed(1)}k`;
		if (n < 1e6) return `${Math.round(n / 1000)}k`;
		return `${(n / 1e6).toFixed(1)}M`;
	}
	const parts = [""];
	const inputTokens =
		Number(stats?.full_input_tokens || 0) +
		Number(stats?.cache_read_tokens || 0);
	if (inputTokens) parts.push(`in ${_formatTokens(inputTokens)}`);
	if (stats?.full_output_tokens)
		parts.push(`out ${_formatTokens(Number(stats.full_output_tokens))}`);
	const window = Number(stats?.context_window),
		tokens = Number(stats?.context_tokens);
	if (window)
		parts.push(
			`${Number.isFinite(tokens) ? ((tokens / window) * 100).toFixed(1) : "?"}%/${_formatTokens(window)}`,
		);
	if (typeof stats?.full_cost === "number")
		parts.push(`$${stats.full_cost.toFixed(4)}`);
	eleUsage.textContent = parts.join("\u00a0\u00a0\u00a0");
}

function renderSessCard(chat, button) {
	button ||= [...eleSess.querySelectorAll("button[data-sessid]")].find(
		(button) => button.dataset.sessid === chat.sessid,
	);
	if (!button) return false;
	button.querySelector(".session-name").textContent =
		`${chat.harness ? `${chat.harness}. ` : ""}${chat.name || chat.sessid.slice(0, 8)}`;
	let status = button.parentElement.querySelector(".status");
	const pending = Number(chat.tstamp) > Number(chat.last_opened);
	if (!chat.busy && !pending) {
		status?.remove();
		return true;
	}
	if (!status) {
		status = document.createElement("span");
		status.setAttribute("role", "img");
		button.parentElement.append(status);
	}
	status.className = `status${chat.busy ? " busy" : ""}`;
	status.setAttribute("aria-label", chat.busy ? "Busy" : "Pending message");
	return true;
}

function renderSessList(f) {
	const path = cachePath(f),
		list = Object.values(CACHE.chats[path] || {});
	eleFolder.textContent = path;
	eleFolder.title = path;
	eleCount.textContent = `${list.length} chat${list.length === 1 ? "" : "s"}`;
	let fresh = eleSess.querySelector(":scope > [data-new-chat]");
	if (!fresh) {
		fresh = document.createElement("button");
		fresh.dataset.newChat = "";
		fresh.className = "outline secondary";
		fresh.textContent = "+ New chat";
		fresh.addEventListener("click", () => {
			location.hash = "#chat";
			apiLoadSess(folder, null);
			elePrompt.focus();
		});
	}
	const _sort = (a, b) => {
		const at = Number(a.tstamp) || 0,
			bt = Number(b.tstamp) || 0;
		if (!at) return bt ? -1 : 0;
		if (!bt) return 1;
		return bt - at;
	};
	const byID = new Map(list.map((s) => [s.sessid, s]));
	const _root = (s) => {
		let root = s;
		const seen = new Set([s.sessid]);
		while (byID.has(root.parent_sessid)) {
			if (seen.has(root.parent_sessid)) return s;
			seen.add(root.parent_sessid);
			root = byID.get(root.parent_sessid);
		}
		return root;
	};
	const groups = new Map();
	for (const s of list) {
		const root = _root(s);
		if (!groups.has(root.sessid)) groups.set(root.sessid, []);
		if (root.sessid !== s.sessid) groups.get(root.sessid).push(s);
	}
	const cards = new Map(
		[...eleSess.querySelectorAll(".session-row")].map((row) => [
			row.querySelector("button[data-sessid]")?.dataset.sessid,
			row,
		]),
	);
	const _card = (s) => {
		let row = cards.get(s.sessid);
		if (!row) {
			row = document.createElement("div");
			row.className = "session-row";
			const b = document.createElement("button"),
				remove = document.createElement("button"),
				name = document.createElement("span");
			b.dataset.sessid = s.sessid;
			name.className = "session-name";
			b.append(name);
			b.addEventListener("click", () => {
				location.hash = "#chat";
				apiLoadSess(folder, b.dataset.sessid);
				elePrompt.focus();
			});
			remove.className = "outline secondary btn-cleanup";
			remove.type = "button";
			remove.innerHTML = '<i class="icon icon-x"></i>';
			remove.addEventListener("click", async () => {
				if (!confirm(`Permanently delete this chat?\n\n${s.sessid}`)) return;
				try {
					const r = await fetch(
							`/cleanup?folder=${enc(folder)}&sessid=${enc(s.sessid)}`,
							{ method: "POST" },
						),
						body = await r.json();
					if (!r.ok) throw new Error(body.error || "Could not delete chat");
					stopPollSess(folder, s.sessid);
					delete CACHE.chats[path][s.sessid];
					if (sessid === s.sessid) apiLoadSess(folder, null);
					renderSessList(folder);
				} catch (err) {
					setError(err.message);
				}
			});
			row.append(b, remove);
			cards.set(s.sessid, row);
		}
		const b = row.querySelector("button");
		b.className = `btn-item${s.sessid === sessid ? "" : " outline"}`;
		b.title = s.sessid;
		renderSessCard(s, b);
		return row;
	};
	const desired = [fresh];
	for (const s of list
		.filter((item) => _root(item).sessid === item.sessid)
		.sort(_sort)) {
		desired.push(_card(s));
		const children = (groups.get(s.sessid) || []).sort(_sort);
		if (!children.length) continue;
		let details = [...eleSess.querySelectorAll("details[data-parent]")].find(
			(details) => details.dataset.parent === s.sessid,
		);
		if (!details) {
			details = document.createElement("details");
			details.dataset.parent = s.sessid;
			details.append(document.createElement("summary"));
		}
		const summary = details.querySelector("summary");
		summary.textContent = `${children.length} child chat${children.length === 1 ? "" : "s"}`;
		const childRows = [];
		for (const child of children) {
			let row = [...details.children].find(
				(row) => row.dataset.sessid === child.sessid,
			);
			if (!row) row = document.createElement("div");
			row.className = "session-child";
			row.dataset.sessid = child.sessid;
			reconcileChildren(row, [_card(child)]);
			childRows.push(row);
		}
		reconcileChildren(details, [summary, ...childRows]);
		desired.push(details);
	}
	if (!list.length) {
		desired.push(emptyText(eleSess, "No chats in this worktree"));
	}
	reconcileChildren(eleSess, desired);
}

function renderModelList() {
	const q = eleModel.value.trim().toLowerCase();
	eleModelList.replaceChildren(new Option("Default model", ""));
	for (const m of Object.keys(models[currentHarness()] || {}))
		if (m.toLowerCase().includes(q)) eleModelList.append(new Option(m, m));
}

function renderReasoningList(useSaved = false) {
	const levels = models[currentHarness()]?.[eleModel.value.trim()] || [];
	const saved = config[`${currentHarness()}_default_reasoning`] || "";
	const preferred = useSaved ? saved : eleReasoning.value;
	const selected = levels.includes(preferred)
		? preferred
		: levels.includes(saved)
			? saved
			: levels[0] || "";
	eleReasoning.replaceChildren();
	for (const level of levels) eleReasoning.append(new Option(level, level));
	eleReasoning.value = selected;
	eleReasoning.disabled = levels.length === 0;
}

function renderModelDefaultStatus() {
	const harness = currentHarness();
	const model = config[`${harness}_default_model`] || "";
	const levels = models[harness]?.[eleModel.value.trim() || model] || [];
	const savedReasoning = config[`${harness}_default_reasoning`] || "";
	const message =
		!model ||
		!Object.hasOwn(models[harness] || {}, model) ||
		(levels.length && !levels.includes(savedReasoning))
			? "Pick model+reasoning, these will be saved as default."
			: "";
	eleModelDefaultStatus.hidden = !message;
	eleModelDefaultStatus.textContent = message;
}

function needsDefaultSave(harness, model) {
	const saved = config[`${harness}_default_model`] || "";
	const levels = models[harness]?.[model] || [];
	const reasoning = config[`${harness}_default_reasoning`] || "";
	return (
		!saved ||
		!Object.hasOwn(models[harness] || {}, saved) ||
		(levels.length > 0 && !levels.includes(reasoning))
	);
}

function renderQueuedPrompts(queue, images = []) {
	const text = typeof queue === "string" ? queue : "";
	eleQueued.textContent = text;
	eleQueuedWrap.hidden = !text && !images.length;
}

function renderEvents(list) {
	function _images(parent, e) {
		for (const src of e.images || []) {
			if (typeof src !== "string" || !src.startsWith("data:image/")) continue;
			const img = document.createElement("img");
			img.src = src;
			img.alt = "Chat image";
			img.loading = "lazy";
			img.className = "chat-image";
			parent.append(img);
		}
	}
	function _messageMeta(e) {
		return [localISO(Number(e.timestamp)), e.model || "", e.reasoning || ""]
			.filter(Boolean)
			.join(" · ");
	}
	function _copyButton(getText, title = "Copy message") {
		const button = document.createElement("button");
		button.className = "outline";
		button.type = "button";
		button.title = title;
		button.setAttribute("aria-label", title);
		button.innerHTML = '<i class="icon icon-copy"></i>';
		button.addEventListener("click", async () => {
			const text = getText();
			try {
				await navigator.clipboard.writeText(text);
				setNotice(
					"copied",
					`copied: ${Array.from(text).slice(0, 140).join("")}…`,
				);
			} catch {
				setError("Could not copy message");
			}
		});
		return button;
	}

	function _card(role, meta, rewindID = "", copyText = "") {
		const a = document.createElement("article");
		a.classList.add(
			role === "YOU"
				? "you"
				: role === "SYSTEM"
					? "system"
					: role === "ERROR"
						? "error"
						: "assistant",
		);
		if (role === "THINKING") a.classList.add("thinking");
		const h = document.createElement(
			role === "THINKING" ? "summary" : "header",
		);
		h.className = "row";
		const label = document.createElement("div");
		const strong = document.createElement("strong");
		strong.textContent = role;
		const small = document.createElement("small");
		small.textContent = meta || "";
		label.append(strong, document.createTextNode(" "), small);
		h.append(label);
		if (role === "YOU" || role === "ASSISTANT") {
			const actions = document.createElement("div");
			actions.className = "message-actions";
			actions.append(_copyButton(() => copyText));
			if (rewindID) {
				const rewind = document.createElement("button");
				rewind.className = "outline";
				rewind.type = "button";
				rewind.title = "Rewind to this message";
				rewind.setAttribute("aria-label", rewind.title);
				rewind.innerHTML = '<i class="icon icon-rotate-ccw"></i>';
				rewind.addEventListener("click", () => apiRewind(rewindID, rewind));
				actions.append(rewind);
			}
			h.append(actions);
		}
		const body = document.createElement("div");
		if (role === "THINKING") {
			const details = document.createElement("details");
			details.append(h, body);
			a.append(details);
		} else a.append(h, body);
		eleChat.append(a);
		return body;
	}

	function _toolKey(e) {
		return e.tool_call_id || `seq:${e.seq}`;
	}

	function _toolStart(e) {
		const k = _toolKey(e),
			detail = (e.content || "").trim(),
			name = e.tool_name || "tool";
		const old = tools.get(k);
		if (old) {
			if (detail) {
				old.pre.textContent = detail;
				if (!old.hasTitleDetail) {
					old.titleDetail.textContent = `  ${detail}`;
					old.title.title = detail;
					old.hasTitleDetail = true;
				}
			}
			return;
		}
		_ensureEvents();
		const li = document.createElement("div");
		li.className = "tool";
		const row = document.createElement("summary");
		row.className = "tool-row";
		const title = document.createElement("span");
		title.className = "t";
		const mark = document.createElement("span");
		mark.textContent = "? ";
		const strong = document.createElement("strong");
		strong.textContent = name;
		title.append(mark, strong);
		const titleDetail = document.createElement("span");
		titleDetail.className = "tool-detail";
		titleDetail.textContent = detail ? `  ${detail}` : "";
		title.append(titleDetail);
		title.title = detail || name;
		row.append(title);
		const det = document.createElement("details");
		const pre = document.createElement("pre");
		pre.textContent = detail;
		const actions = document.createElement("span");
		actions.className = "message-actions tool-actions";
		actions.append(_copyButton(() => pre.textContent, "Copy tool content"));
		row.append(actions);
		det.append(row, pre);
		li.append(det);
		eventsList.append(li);
		tools.set(k, {
			li,
			mark,
			pre,
			title,
			titleDetail,
			hasTitleDetail: !!detail,
		});
		_updateEventsLabel();
	}

	function _toolUpdate(e, state = "") {
		const k = _toolKey(e);
		if (!tools.has(k)) _toolStart({ ...e, content: "" });
		const item = tools.get(k),
			detail = (e.content || "").trim();
		if (detail) item.pre.textContent = detail;
		_images(item.li, e);
		if (state) {
			item.mark.textContent = state === "FAILED" ? "✕ " : "✓ ";
			item.title.classList.toggle("failed", state === "FAILED");
			item.title.classList.toggle("success", state !== "FAILED");
		}
	}

	function _ensureEvents() {
		if (eventsCard) return;
		eventsCard = document.createElement("article");
		eventsCard.className = "events";
		const wrap = document.createElement("details");
		const head = document.createElement("summary");
		head.className = "events-head";
		eventsLabel = document.createElement("small");
		eventsLabel.textContent = "ACTIVITY";
		head.append(eventsLabel);
		eventsList = document.createElement("div");
		eventsList.className = "tools";
		wrap.append(head, eventsList);
		eventsCard.append(wrap);
		eleChat.append(eventsCard);
		_updateEventsLabel();
	}

	function _updateEventsLabel() {
		if (!eventsLabel || !eventsList) return;
		const n = eventsList.querySelectorAll(
			":scope > .tool:not(.thinking)",
		).length;
		const thinking = eventsList.querySelectorAll(":scope > .thinking").length;
		eventsLabel.textContent =
			[
				thinking && `${thinking} thinking`,
				n && `${n} tool${n === 1 ? "" : "s"}`,
			]
				.filter(Boolean)
				.join(" · ") || "ACTIVITY";
	}

	function _closeEvents() {
		eventsCard = eventsList = eventsLabel = null;
	}

	function _thinking(e) {
		_ensureEvents();
		const item = document.createElement("div");
		item.className = "tool thinking";
		const det = document.createElement("details");
		const head = document.createElement("summary");
		head.className = "tool-row";
		const title = document.createElement("strong");
		title.textContent = "Thinking";
		const meta = document.createElement("small");
		meta.textContent = ` . ${_messageMeta(e)}`;
		head.append(title, meta);
		const body = document.createElement("div");
		body.textContent = e.content || "";
		det.append(head, body);
		item.append(det);
		eventsList.append(item);
		_updateEventsLabel();
	}

	function _renderEvent(e) {
		if (typeof e.seq === "number") {
			if (seen.has(e.seq)) return;
			seen.add(e.seq);
			if (e.seq > lastSeq) lastSeq = e.seq;
		}
		if (e.type === "user") {
			setError("");
			clearQueuedPrompts();
			const b = _card("YOU", _messageMeta(e), e.rewind_id, e.content || "");
			b.textContent = e.content || "";
			_images(b, e);
			_closeEvents();
		} else if (e.type === "thinking") {
			_thinking(e);
		} else if (e.type === "assistant") {
			_closeEvents();
			const b = _card("ASSISTANT", _messageMeta(e), "", e.content || "");
			b.innerHTML = micromark(e.content || "", {
				extensions: [gfm()],
				htmlExtensions: [gfmHtml()],
			});

			// rendering mermaid only for assistant msg
			b.querySelectorAll("pre > code.language-mermaid").forEach((code) => {
				const pre = code.parentElement,
					wrapper = document.createElement("div"),
					actions = document.createElement("div"),
					toggle = document.createElement("button"),
					open = document.createElement("button"),
					diagram = document.createElement("div");
				wrapper.className = "mermaid-code";
				actions.className = "mermaid-actions";
				toggle.className = "outline secondary mermaid-toggle";
				toggle.type = "button";
				toggle.textContent = "Diagram";
				open.className = "outline secondary mermaid-open";
				open.type = "button";
				open.title = "Open in new tab";
				open.setAttribute("aria-label", open.title);
				open.innerHTML = '<i class="icon icon-external-link"></i>';
				diagram.className = "mermaid-diagram";
				diagram.hidden = true;
				toggle.addEventListener("click", () => {
					if (!pre.hidden) {
						pre.hidden = true;
						diagram.hidden = false;
						toggle.textContent = "Text";
						if (!diagram.renderPromise)
							_renderMermaid(code.textContent, diagram);
					} else {
						pre.hidden = false;
						diagram.hidden = true;
						toggle.textContent = "Diagram";
					}
				});
				open.addEventListener("click", () =>
					_openMermaidTab(code.textContent, diagram),
				);
				pre.replaceWith(wrapper);
				actions.append(open, toggle);
				wrapper.append(actions, pre, diagram);
			});
			_images(b, e);
		} else if (e.type === "tool_start") _toolStart(e);
		else if (e.type === "tool_end")
			_toolUpdate(e, e.tool_failed ? "FAILED" : "DONE");
		else if (e.type === "error") {
			const b = _card("ERROR", "");
			b.textContent = e.content;
			setError(e.content);
		}
	}

	for (const e of list) _renderEvent(e);
	if (chatPinned) eleChat.scrollTop = eleChat.scrollHeight;
}

function renderBusy(busy) {
	eleChatStatus.className = `status${busy ? " busy" : ""}`;
	eleChatStatus.hidden = !busy;
}

function renderHarnessDetails(events = []) {
	const harness = currentHarness();
	const chat = chatInfo(folder, sessid);
	if (modelReasoningDirty) {
		renderModelList();
		renderReasoningList();
		renderModelDefaultStatus();
		return;
	}
	let model = config[`${harness}_default_model`] || "";
	let reasoning = config[`${harness}_default_reasoning`] || "";
	for (let i = events.length - 1; i >= 0; i--) {
		const event = events[i];
		if (event?.type !== "assistant" && event?.type !== "thinking") continue;
		model = event.model || model;
		reasoning = event.reasoning || reasoning;
		break;
	}
	if (chat?.busy) {
		model = chat.promptModel ?? model;
		reasoning = chat.promptReasoning ?? reasoning;
	}
	eleModel.value = model;
	renderModelList();
	renderReasoningList(true);
	renderModelDefaultStatus();
	if ([...eleReasoning.options].some((option) => option.value === reasoning))
		eleReasoning.value = reasoning;
}

function renderReset() {
	renderBusy(false);
	chatPinned = true;
	eleChat.replaceChildren();
	tools = new Map();
	lastSeq = 0;
	nextStartFrom = null;
	seen = new Set();
	clearQueuedPrompts();
	eventsCard = eventsList = eventsLabel = null;
	eleUsage.textContent = "";
}

function renderProjectLists() {
	const projects = new Map(
		[...eleProjects.querySelectorAll(":scope > .project-row")].map((row) => [
			row.dataset.path,
			row,
		]),
	);
	const projectRows = [];
	for (const root of projectRoots) {
		let row = projects.get(root);
		if (!row) {
			row = document.createElement("div");
			row.className = "project-row";
			row.dataset.path = root;
			const b = document.createElement("button"),
				remove = document.createElement("button");
			b.addEventListener("click", () => apiSelectProject(b.dataset.path));
			remove.className = "outline secondary btn-cleanup";
			remove.type = "button";
			remove.innerHTML = '<i class="icon icon-x"></i>';
			remove.addEventListener("click", async () => {
				const path = row.dataset.path;
				if (
					!confirm(
						`Remove this project from ahweb? This won’t delete its files.\n\n${path}`,
					)
				)
					return;
				try {
					const r = await fetch(`/api/delproject?folder=${enc(path)}`, {
							method: "POST",
						}),
						body = await r.json();
					if (!r.ok) throw new Error(body.error || "Could not remove project");
					setError("");
					await apiLoadProjects();
				} catch (err) {
					setError(err.message);
				}
			});
			row.append(b, remove);
		}
		const b = row.querySelector("button:first-child"),
			remove = row.querySelector("button:last-child");
		b.className = `btn-item${root === selectedProject ? "" : " outline"}`;
		b.dataset.path = root;
		b.textContent = root;
		b.title = root;
		remove.title = `Remove ${root}`;
		remove.setAttribute("aria-label", `Remove project ${root}`);
		projectRows.push(row);
	}
	if (!projectRoots.length) {
		projectRows.push(emptyText(eleProjects, "No projects yet"));
	}
	reconcileChildren(eleProjects, projectRows);
	const worktrees = new Map(
		[...eleWorktrees.querySelectorAll(":scope > .worktree-row")].map((row) => [
			row.dataset.path,
			row,
		]),
	);
	const _basename = (path) =>
		path.split(/[\\/]/).filter(Boolean).at(-1) || path;
	const worktreeRows = [];
	for (const worktree of worktreePaths) {
		const path = worktree.dirname;
		let row = worktrees.get(path);
		if (!row) {
			row = document.createElement("div");
			row.className = "worktree-row";
			row.dataset.path = path;
			const b = document.createElement("button");
			b.addEventListener("click", () => apiSelectWorktree(b.dataset.path));
			row.append(b);
		}
		const b = row.querySelector("button");
		b.className = `btn-item${worktree.dirname === selectedWorktree ? "" : " outline"}`;
		b.dataset.path = path;
		const label = document.createElement("span");
		label.textContent = worktree.branch
			? worktree.branch.replace(/^\(([^)]+)\)\s*/, "$1 ")
			: path;
		const basename = document.createElement("small");
		basename.textContent = _basename(path);
		b.replaceChildren(label, basename);
		b.title = worktree.dirname;
		const chats = Object.values(CACHE.chats[cachePath(worktree.dirname)] || {});
		const busy = chats.some((chat) => chat.busy),
			pending = chats.some(
				(chat) =>
					!chat.parent_sessid && Number(chat.tstamp) > Number(chat.last_opened),
			);
		if (busy || pending) {
			let status = row.querySelector(":scope > .status");
			if (!status) {
				status = document.createElement("span");
				row.append(status);
			}
			status.className = `status${busy ? " busy" : ""}`;
			status.setAttribute("role", "img");
			status.setAttribute("aria-label", busy ? "Busy" : "Pending message");
		} else row.querySelector(":scope > .status")?.remove();
		worktreeRows.push(row);
	}
	if (selectedProject && !worktreePaths.length) {
		worktreeRows.push(emptyText(eleWorktrees, "No worktrees"));
	}
	reconcileChildren(eleWorktrees, worktreeRows);
	eleBreadcrumbProject.textContent = selectedProject
		? _basename(selectedProject)
		: "(empty)";
	const selected = worktreePaths.find(
		(worktree) => worktree.dirname === selectedWorktree,
	);
	eleBreadcrumbWorktree.textContent = selectedWorktree
		? selected?.branch || _basename(selectedWorktree)
		: "(empty)";
}

// === api calls
async function apiRewind(rewindID, button) {
	if (!sessid || button.disabled) return;
	const f = folder,
		id = sessid,
		harness = currentHarness(),
		icon = button.innerHTML;
	stopPollSess(f, id);
	button.disabled = true;
	button.innerHTML =
		'<i class="icon icon-loader-circle" aria-label="Rewinding"></i>';
	try {
		const params = new URLSearchParams({
			folder: f,
			sessid: id,
			harness,
			rewind_id: rewindID,
		});
		const r = await fetch(`/api/rewind?${params}`, { method: "POST" });
		const b = await r.json();
		if (!r.ok) throw new Error(b.error || "Could not rewind");
		const chat = updateChat(f, { ...b, sessid: id, resetEvents: true });
		if (f === folder && id === sessid) {
			setError("");
			renderReset();
			renderEvents(b.events || []);
			renderBusy(chat.busy);
			renderQueuedPrompts(chat.queued);
			renderStats(chat.stats);
			elePrompt.value = b.prompt || "";
			promptImages = (b.prompt_images || [])
				.filter(
					(uri) => typeof uri === "string" && uri.startsWith("data:image/"),
				)
				.map((uri, i) => ({ file: { name: `Image ${i + 1}` }, uri }));
			renderPromptImages();
			growPrompt();
		}
		apiLoadSessList(f);
	} catch (err) {
		startPollSess(f, id);
		setError(err.message);
	} finally {
		button.disabled = false;
		button.innerHTML = icon;
	}
}
function apiLoadConfig(harnesses) {
	const keys = harnesses.flatMap((h) => [
		`${h}_default_model`,
		`${h}_default_reasoning`,
	]);
	Promise.all(
		keys.map((key) =>
			fetch(`/api/config?key=${key}`).then((r) => {
				if (!r.ok) throw new Error("Could not load config");
				return r.json();
			}),
		),
	)
		.then((values) => {
			keys.forEach((key, i) => {
				config[key] = values[i] || "";
			});
			renderHarnessDetails();
		})
		.catch((err) => setError(err.message));
}

async function apiWriteDefaults(harness, model, reasoning) {
	const settings = {
		[`${harness}_default_model`]: model,
		[`${harness}_default_reasoning`]: reasoning,
	};
	const saved = await Promise.all(
		Object.entries(settings).map(async ([key, value]) => {
			const params = new URLSearchParams({ key, value });
			const r = await fetch(`/api/config?${params}`, { method: "POST" });
			const body = await r.json();
			if (!r.ok) throw new Error(body.error || "Could not save config");
			return [key, typeof body === "string" ? body : value];
		}),
	);
	for (const [key, value] of saved) config[key] = value;
	renderModelDefaultStatus();
}

async function apiSaveDefaults() {
	try {
		await apiWriteDefaults(
			currentHarness(),
			eleModel.value.trim(),
			eleReasoning.value,
		);
		setError("");
	} catch (err) {
		setError(err.message);
	}
}

function apiLoadModels() {
	eleModel.disabled = true;
	fetch("/api/models")
		.then((r) => {
			if (!r.ok) throw new Error("Could not load models");
			return r.json();
		})
		.then((body) => {
			models = body;
			const harnesses = Object.keys(body),
				selected = eleHarness.value;
			eleHarness.replaceChildren(...harnesses.map((h) => new Option(h, h)));
			eleHarness.value = harnesses.includes(selected)
				? selected
				: harnesses[0] || "";
			apiLoadConfig(harnesses);
			renderHarnessDetails();
		})
		.catch((err) => {
			models = {};
			renderHarnessDetails();
			setError(err.message);
		})
		.finally(() => {
			eleModel.disabled = false;
		});
}
window.apiLoadModels = apiLoadModels;
{
	const dialog = $("#cleanup-dialog"),
		daysInput = $("#cleanup-days"),
		results = $("#cleanup-results"),
		previewButton = $("#cleanup-preview"),
		runButton = $("#cleanup-run");
	let preview = null;
	const _reset = (clear = false) => {
		preview = null;
		if (clear) results.replaceChildren();
		runButton.disabled = true;
	};
	const _render = (counts) => {
		results.replaceChildren();
		const rows = Object.entries(counts || {});
		if (!rows.length) {
			results.textContent = "No managed project folders";
			return;
		}
		const table = document.createElement("table");
		table.innerHTML =
			"<thead><tr><th>Folder</th><th>Delete</th></tr></thead><tbody></tbody>";
		const body = table.tBodies[0];
		for (const [folder, count] of rows) {
			const row = body.insertRow();
			row.insertCell().textContent = folder;
			row.insertCell().textContent = String(count);
		}
		results.append(table);
	};
	const _request = async (params, confirm, plan = "") => {
		const query = new URLSearchParams({
			...params,
			confirm: confirm ? "1" : "0",
		});
		if (plan) query.set("plan", plan);
		const r = await fetch(`/cleanup?${query}`, { method: "POST" });
		const body = await r.json();
		if (!r.ok || r.status === 207) {
			const err = new Error(body.error || "Could not delete old sessions");
			err.counts = r.status === 207 ? body.data || null : null;
			throw err;
		}
		return { body: body.data, plan: body.planid };
	};
	const _preview = async () => {
		const days = daysInput.valueAsNumber;
		if (!Number.isInteger(days) || days < 0)
			return setError("Days must be a nonnegative integer");
		previewButton.disabled = runButton.disabled = true;
		try {
			const params = { days: String(days) };
			const res = await _request(params, false);
			preview = { params, plan: res.plan };
			_render(res.body);
			setError("");
			runButton.disabled = !res.plan;
		} catch (err) {
			setError(err.message);
		} finally {
			previewButton.disabled = false;
		}
	};
	const _run = async () => {
		if (!preview) return;
		previewButton.disabled = runButton.disabled = true;
		try {
			const res = await _request({}, true, preview.plan);
			preview = null;
			dialog.close();
			setError("");
			setNotice("cleanup", "Old sessions deleted");
			_render(res.body);
			await apiLoadProjects();
			previewButton.disabled = false;
			runButton.disabled = true;
		} catch (err) {
			preview = null;
			if (err.counts) _render(err.counts);
			setNotice("cleanup", "");
			setError(err.message);
			dialog.close();
			previewButton.disabled = false;
			runButton.disabled = true;
		}
	};
	$("#cleanup-sessions").addEventListener("click", () => {
		_reset(true);
		dialog.showModal();
	});
	$("#cleanup-close").addEventListener("click", () => dialog.close());
	previewButton.addEventListener("click", _preview);
	runButton.addEventListener("click", _run);
	daysInput.addEventListener("input", () => _reset());
	dialog.addEventListener("close", () => _reset());
}
function setWorkspaceFolder(path) {
	const next = path.trim();
	if (folder === next && eleDir.value === next) return;
	folder = eleDir.value = next;
	eleDir.dispatchEvent(new Event("change"));
}

function resetWorkspace() {
	selectedProject = selectedWorktree = "";
	worktreePaths = [];
	initialLocationPending = false;
	setWorkspaceFolder("");
	eleSess.replaceChildren();
	eleSess.removeAttribute("hx-get");
	eleCount.textContent = eleFolder.textContent = "";
	apiLoadSess("", "");
	renderProjectLists();
}

async function apiLoadProjects() {
	try {
		const r = await fetch("/api/config"),
			body = await r.json();
		if (!r.ok) throw new Error(body.error || "Could not load projects");
		projectRoots = (body.git_root_real_dirs || "")
			.split(/[\r\n]+/)
			.filter(Boolean);
		if (projectRoots.length) {
			let project = projectRoots.includes(selectedProject)
				? selectedProject
				: projectRoots[0];
			if (initialLocationPending) {
				const projectParam = initialLocationParams.get("project");
				project = projectRoots.includes(projectParam)
					? projectParam
					: projectRoots[0];
			}
			await apiSelectProject(project);
		} else {
			resetWorkspace();
			window.apiLoadFiles("");
			window.apiLoadGit("");
		}
	} catch (err) {
		initialLocationPending = false;
		setError(err.message);
	}
}

async function apiRefreshWorkspace() {
	if (workspaceRefreshRunning || initialLocationPending) return;
	workspaceRefreshRunning = true;
	const currProject = selectedProject,
		currWorktree = selectedWorktree,
		currChat = sessid,
		currFolder = folder;
	async function _get(path) {
		const r = await fetch(path),
			body = await r.json();
		if (!r.ok) throw new Error(body.error || `Could not load ${path}`);
		return body;
	}
	try {
		// === pull projects
		const config = await _get("/api/config");
		const nextProjectRoots = (config.git_root_real_dirs || "")
			.split(/[\r\n]+/)
			.filter(Boolean);
		if (
			selectedProject !== currProject ||
			selectedWorktree !== currWorktree ||
			sessid !== currChat
		)
			return;
		projectRoots = nextProjectRoots;
		const project = projectRoots.includes(selectedProject)
			? selectedProject
			: projectRoots[0] || "";
		if (!project) {
			resetWorkspace();
			if (currFolder) {
				window.apiLoadFiles("");
				window.apiLoadGit("");
			}
			return;
		}
		if (project !== currProject) {
			selectedProject = project;
			selectedWorktree = "";
			worktreePaths = [];
			await apiSelectProject(project);
			return;
		}
		renderProjectLists();

		// === pull worktrees
		const treeBody = await _get(`/api/worktrees?folder=${enc(project)}`);
		if (
			project !== selectedProject ||
			currWorktree !== selectedWorktree ||
			currChat !== sessid
		)
			return;
		const worktrees = treeBody.worktrees || [];
		worktreePaths = worktrees;
		const worktree = worktrees.some((item) => item.dirname === currWorktree)
			? currWorktree
			: worktrees[0]?.dirname || "";
		if (!worktree) {
			selectedWorktree = "";
			setWorkspaceFolder(project);
			eleSess.replaceChildren();
			eleSess.removeAttribute("hx-get");
			eleCount.textContent = eleFolder.textContent = "";
			apiLoadSess(project, "");
			renderProjectLists();
			return;
		}
		if (worktree !== currWorktree) {
			selectedWorktree = worktree;
			apiLoadSess(worktree, "");
			apiLoadSessList(worktree);
			renderProjectLists();
			return;
		}
		selectedWorktree = worktree;
		setWorkspaceFolder(worktree);
		renderProjectLists();

		// === pull chats
		const listResults = await Promise.allSettled(
			worktrees.map(async ({ dirname }) => ({
				dirname,
				body: await _get(`/api/list?folder=${enc(dirname)}`),
			})),
		);
		if (
			project !== selectedProject ||
			worktree !== selectedWorktree ||
			currChat !== sessid
		)
			return;
		const lists = [],
			listError = listResults.find((result) => result.status === "rejected")
				?.reason?.message;
		for (const result of listResults)
			if (result.status === "fulfilled") lists.push(result.value);

		for (const { dirname, body } of lists) updateSessionCache(dirname, body);
		renderProjectLists();
		renderSessList(worktree);
		const activeList = lists.find((item) => item.dirname === worktree);
		const activeResult =
			listResults[worktrees.findIndex((item) => item.dirname === worktree)];
		if (activeResult?.status === "rejected") {
			setError(activeResult.reason.message);
			return;
		}
		if (sessid === currChat && sessid) {
			if (
				activeList &&
				!activeList.body.sessions?.some((session) => session.sessid === sessid)
			)
				apiLoadSess(worktree, "");
			else htmx.trigger(eleChat, "refresh");
		}
		if (listError) setError(listError);
	} catch (err) {
		setError(err.message);
	} finally {
		workspaceRefreshRunning = false;
	}
}

async function apiSelectProject(root) {
	const chatAtStart = sessid;
	selectedProject = root;
	selectedWorktree = "";
	writeLocation(root, "", "");
	window.apiLoadFiles("");
	window.apiLoadGit("");
	worktreePaths = [];
	renderProjectLists();
	try {
		const r = await fetch(`/api/worktrees?folder=${enc(root)}`),
			body = await r.json();
		if (!r.ok) throw new Error(body.error || "Could not load worktrees");
		if (
			selectedProject !== root ||
			selectedWorktree !== "" ||
			sessid !== chatAtStart
		)
			return;
		worktreePaths = body.worktrees || [];
		if (initialLocationPending) {
			const worktreeParam = initialLocationParams.get("worktree"),
				worktreePathsList = worktreePaths.map((worktree) => worktree.dirname);
			selectedWorktree = worktreePathsList.includes(worktreeParam)
				? worktreeParam
				: worktreePathsList[0] || "";
			let sessions = [];
			if (selectedWorktree) {
				const sessionsResponse = await fetch(
					`/api/list?folder=${enc(selectedWorktree)}`,
				);
				const sessionsBody = await sessionsResponse.json();
				if (!sessionsResponse.ok)
					throw new Error(
						sessionsBody.error ||
							`Could not load chats for ${selectedWorktree}`,
					);
				sessions = sessionsBody.sessions || [];
			}
			const sessidParam = initialLocationParams.get("sessid");
			const session = sessions.find(
				(session) => session.sessid === sessidParam,
			);
			initialLocationPending = false;
			apiLoadSess(
				selectedWorktree || root,
				session?.sessid || "",
				session?.harness,
			);
		} else {
			selectedWorktree = worktreePaths.some(
				(worktree) => worktree.dirname === folder,
			)
				? folder
				: worktreePaths[0]?.dirname || "";
			apiLoadSess(selectedWorktree || root, "");
		}
		const currWorktree = selectedWorktree,
			currChat = sessid;

		// here i want to load chats from all worktrees so that i can
		// show correct status for that worktree. also keep listening to busy chats
		await Promise.allSettled(
			worktreePaths
				.filter((worktree) => worktree.dirname !== selectedWorktree)
				.map(async ({ dirname }) => {
					const r = await fetch(`/api/list?folder=${enc(dirname)}`),
						body = await r.json();
					if (!r.ok)
						throw new Error(
							body.error || `Could not load chats for ${dirname}`,
						);
					if (selectedProject !== root) return;
					updateSessionCache(dirname, body);
				}),
		);
		if (
			selectedProject !== root ||
			selectedWorktree !== currWorktree ||
			sessid !== currChat
		)
			return;
		renderProjectLists();
		if (matchMedia("(max-width: 600px)").matches)
			sideSections.forEach((section, i) => {
				section.open = i === 1;
			});
		if (selectedWorktree) apiLoadSessList(selectedWorktree);
	} catch (err) {
		if (selectedProject === root) {
			initialLocationPending = false;
			setError(err.message);
		}
	}
}

function apiSelectWorktree(path) {
	selectedWorktree = path;
	apiLoadSess(path, "");
	apiLoadSessList(path);
	if (matchMedia("(max-width: 600px)").matches)
		sideSections.forEach((section, i) => {
			section.open = i === 2;
		});
}

function apiLoadSessList(f) {
	setWorkspaceFolder(f || selectedWorktree || eleDir.value);
	selectedWorktree = folder;
	writeLocation(
		selectedProject,
		worktreePaths.some((worktree) => worktree.dirname === folder) ? folder : "",
		sessid,
	);
	renderProjectLists();
	eleSess.setAttribute("hx-get", `/api/list?folder=${enc(folder)}`);
	htmx.process(eleSess);
	if (CACHE.chats[cachePath(folder)]) renderSessList(folder);
	setError("");
	htmx.trigger(eleSess, "refresh");
	window.apiLoadFiles(folder);
	window.apiLoadGit(folder);
}

function apiLoadSess(f, id, initialHarness) {
	// Render cached events, then refresh from the cache tail.
	f = (f || eleDir.value).trim();
	modelReasoningDirty = false;
	setWorkspaceFolder(f);
	sessid = id;
	writeLocation(
		selectedProject,
		worktreePaths.some((worktree) => worktree.dirname === f)
			? f
			: selectedWorktree || "",
		id,
	);
	renderReset();
	if (id) {
		const harness = chatInfo(folder, id)?.harness || initialHarness || "pi";
		eleHarness.value = harness;
		eleHarness.disabled = true;
		eleChat.setAttribute(
			"hx-get",
			`/api/events?folder=${enc(folder)}&sessid=${enc(id)}&harness=${enc(harness)}`,
		);
	} else {
		eleHarness.disabled = false;
		eleChat.removeAttribute("hx-get");
	}
	renderHarnessDetails(chatInfo(folder, id)?.events || []);
	htmx.process(eleChat);
	for (const button of eleSess.querySelectorAll("button[data-sessid]"))
		button.classList.toggle("outline", button.dataset.sessid !== id);
	if (!id) {
		setError("");
		return;
	}
	const chat = chatInfo(folder, id),
		hit = chat?.events;
	nextStartFrom = hit?.length ? Math.max(0, nextEventSeq(hit) - 2) : 0;
	if (hit?.length) {
		renderEvents(hit.filter(Boolean));
		eleChat.scrollTop = eleChat.scrollHeight;
	}
	renderBusy(chatInfo(folder, id)?.busy);
	setError("");
	htmx.trigger(eleChat, "refresh");
}

document.body.addEventListener("htmx:configRequest", (e) => {
	if (e.target === eleChat) {
		const start = nextStartFrom ?? lastSeq;
		e.detail.parameters.start_from = start;
		e.detail.parameters.opened = sessid ? 1 : 0;
		nextStartFrom = null;
	}
});

document.body.addEventListener("htmx:afterRequest", (e) => {
	const q = e.detail.requestConfig?.parameters || {};
	if (e.target === eleSess) {
		const listedFolder = q.folder || folder;
		const xhr = e.detail.xhr;
		if (!xhr || !xhr.response) return;
		let body;
		try {
			body = JSON.parse(xhr.response);
		} catch {
			return;
		}
		updateSessionCache(listedFolder, body);
		renderProjectLists();
		if (listedFolder !== folder) return;
		renderSessList(listedFolder);
	} else if (e.target === eleChat) {
		const responseFolder = q.folder || folder;
		const responseSession = q.sessid || sessid;
		const xhr = e.detail.xhr;
		if (!xhr || !xhr.response) return;
		let body;
		try {
			body = JSON.parse(xhr.response);
		} catch {
			return;
		}
		if (!responseSession) return;
		const chat = updateChat(responseFolder, {
			...body,
			sessid: responseSession,
			resetEvents: Number(q.start_from) === -1,
		});
		if (responseFolder === folder && responseSession === sessid)
			renderHarnessDetails(chat.events);
		if (responseFolder === folder && responseSession === sessid)
			startPollSess(responseFolder, responseSession);
		if (responseFolder !== folder || responseSession !== sessid) return;
		if (Number(q.start_from) === -1) renderReset();
		renderEvents(body.events || []);
		renderBusy(chat.busy);
		renderQueuedPrompts(chat.queued, chat.queued_images || []);
		renderStats(chat.stats);
	}
});

const projectDialog = $("#project-dialog"),
	projectPath = $("#project-path"),
	projectBrowser = $("#project-browser");
$("#add-project").addEventListener("click", () => {
	projectPath.value = folder || ".";
	projectDialog.showModal();
});
$("#close-project").addEventListener("click", () => projectDialog.close());
$("#browse-project").addEventListener("click", async () => {
	try {
		const params = new URLSearchParams({
			folder: projectPath.value.trim(),
			path: ".",
		});
		const r = await fetch(`/api/file?${params}`);
		const body = await r.json();
		if (!r.ok) throw new Error(body.error || "Could not list folders");
		projectBrowser.replaceChildren();
		for (const rel of body.dirs || []) {
			const b = document.createElement("button");
			b.className = "outline";
			b.textContent = `${rel.split("/").at(-1)}/`;
			b.addEventListener("click", () => {
				const base = projectPath.value.replace(/\/+$/, "");
				projectPath.value = `${base}/${rel.split("/").at(-1)}`;
				$("#browse-project").click();
			});
			projectBrowser.append(b);
		}
		if (!(body.dirs || []).length)
			projectBrowser.textContent = "No folders here";
	} catch (err) {
		setError(err.message);
	}
});
$("#save-project").addEventListener("click", async () => {
	try {
		const r = await fetch(
			`/api/addproject?folder=${enc(projectPath.value.trim())}`,
			{ method: "POST" },
		);
		const body = await r.json();
		if (!r.ok) throw new Error(body.error || "Could not add project");
		projectDialog.close();
		setError("");
		await apiLoadProjects();
		await apiSelectProject(body.folder);
	} catch (err) {
		setError(err.message);
	}
});
const sideSections = [...document.querySelectorAll(".side-section")];
if (matchMedia("(max-width: 600px)").matches)
	sideSections.forEach((section, i) => {
		section.open = i === 0;
	});
for (const section of sideSections)
	section.addEventListener("toggle", () => {
		if (matchMedia("(max-width: 600px)").matches && section.open)
			for (const other of sideSections)
				if (other !== section) other.open = false;
	});
for (const [crumb, section] of [
	[eleBreadcrumbProject, sideSections[0]],
	[eleBreadcrumbWorktree, sideSections[1]],
])
	crumb.addEventListener("click", () => {
		location.hash = "#sess";
		for (const item of sideSections) item.open = item === section;
	});
eleRefresh.addEventListener("click", () => {
	if (!sessid) return;
	nextStartFrom = -1;
	setError("");
	htmx.trigger(eleChat, "refresh");
});
document.querySelector("#workspace-refresh").addEventListener("click", () => {
	window.dispatchEvent(new Event("redraw-cli"));
	window.apiLoadFiles(folder);
	window.apiLoadGit(folder);
	window.apiLoadStatus();
	apiLoadModels();
});
function growPrompt() {
	elePrompt.style.height = "auto";
	elePrompt.style.height = `${elePrompt.scrollHeight}px`;
}
elePrompt.addEventListener("input", growPrompt);
growPrompt();
elePrompt.addEventListener("keydown", (e) => {
	if (
		e.key === "Enter" &&
		!e.shiftKey &&
		!e.ctrlKey &&
		!matchMedia("(max-width: 600px)").matches
	) {
		e.preventDefault();
		e.target.form.requestSubmit();
	}
});
eleModel.addEventListener("input", () => {
	modelReasoningDirty = true;
	renderModelList();
	renderReasoningList();
	renderModelDefaultStatus();
});
eleReasoning.addEventListener("change", () => {
	modelReasoningDirty = true;
});
$("#add-image").addEventListener("click", () => eleImageInput.click());
$("#save-defaults").addEventListener("click", apiSaveDefaults);
eleHarness.addEventListener("change", () => {
	modelReasoningDirty = false;
	renderHarnessDetails();
});

// chunk for UI for image for prompts
async function addPromptImages(files) {
	for (const file of files) {
		if (typeof file === "string" && file.startsWith("data:image/")) {
			promptImages.push({
				file: { name: `Image ${promptImages.length + 1}` },
				uri: file,
			});
			continue;
		}
		if (!file?.type.startsWith("image/")) continue;
		try {
			const uri = await new Promise((resolve, reject) => {
				const reader = new FileReader();
				reader.onload = () => resolve(reader.result);
				reader.onerror = () => reject(new Error("Could not read image"));
				reader.readAsDataURL(file);
			});
			promptImages.push({ file, uri });
		} catch (err) {
			setError(err.message);
		}
	}
	renderPromptImages();
	if (promptImages.length) setError("");
}

function renderPromptImages() {
	eleImagePreview.replaceChildren();
	promptImages.forEach(({ file, uri }, index) => {
		const item = document.createElement("span");
		item.className = "image-preview-item";
		const image = document.createElement("img");
		image.src = uri;
		image.alt = file.name;
		const remove = document.createElement("button");
		remove.className = "secondary outline";
		remove.textContent = "×";
		remove.setAttribute("aria-label", `Remove ${file.name}`);
		remove.addEventListener("click", () => {
			promptImages.splice(index, 1);
			renderPromptImages();
		});
		item.append(image, remove);
		eleImagePreview.append(item);
	});
	eleImagePreview.hidden = promptImages.length === 0;
}

eleImageInput.addEventListener("change", async () => {
	await addPromptImages(eleImageInput.files || []);
	eleImageInput.value = "";
});
elePrompt.addEventListener("paste", (e) => {
	const files = [...(e.clipboardData?.items || [])]
		.filter((item) => item.kind === "file" && item.type.startsWith("image/"))
		.map((item) => item.getAsFile())
		.filter(Boolean);
	if (!files.length) return;
	e.preventDefault();
	addPromptImages(files);
});

$("#prompt-form").addEventListener("submit", async (e) => {
	e.preventDefault();
	const msg = elePrompt.value.trim();
	folder = eleDir.value.trim();
	if (!msg || !folder) return;
	const model = eleModel.value.trim();
	const reasoning = eleReasoning.value;
	if (model && !Object.hasOwn(models[currentHarness()] || {}, model)) {
		setError("Unknown model \u2013 pick from list or clear for Default");
		return;
	}
	const harness = sessid
		? chatInfo(folder, sessid)?.harness || "pi"
		: currentHarness();
	setError("");
	const send = $("#send"),
		sendIcon = send.innerHTML;
	send.disabled = true;
	send.innerHTML =
		'<i class="icon icon-loader-circle" aria-label="Sending"></i>';
	elePrompt.value = "";
	growPrompt();
	const isNew = !sessid;
	try {
		const r = await fetch("/api/prompt", {
			method: "POST",
			headers: { "Content-Type": "application/json" },
			body: JSON.stringify({
				folder,
				sessid: sessid || "",
				prompt: msg,
				images: promptImages.map(({ uri }) => uri),
				model,
				reasoning,
				steer: $("#steer").checked,
				harness,
			}),
		});
		const b = await r.json();
		if (!r.ok) throw new Error(b.error || "Request failed");
		if (model && needsDefaultSave(harness, model)) {
			try {
				await apiWriteDefaults(harness, model, reasoning);
			} catch (err) {
				setError(`Prompt sent, but could not save defaults: ${err.message}`);
			}
		}
		promptImages = [];
		eleImagePreview.replaceChildren();
		eleImagePreview.hidden = true;
		const chat = updateChat(folder, {
			...b,
			busy: true,
			promptModel: model,
			promptReasoning: reasoning,
		});
		renderBusy(chat.busy);
		renderQueuedPrompts(chat.queued, chat.queued_images || []);
		if (isNew) {
			apiLoadSess(folder, b.sessid);
			apiLoadSessList(folder);
		} else {
			htmx.trigger(eleChat, "refresh");
		}
	} catch (err) {
		elePrompt.value = msg;
		growPrompt();
		setError(err.message);
	} finally {
		send.disabled = false;
		send.innerHTML = sendIcon;
	}
});

$("#stop").addEventListener("click", async (e) => {
	if (!sessid) return;
	const f = folder,
		id = sessid,
		harness = chatInfo(folder, sessid)?.harness || "",
		button = e.currentTarget;
	stopPollSess(f, id);
	button.disabled = true;
	const stopIcon = button.innerHTML;
	button.innerHTML =
		'<i class="icon icon-loader-circle" aria-label="Stopping"></i>';
	try {
		const r = await fetch(
			`/api/stop?folder=${enc(f)}&sessid=${enc(id)}&harness=${enc(harness)}`,
			{
				method: "POST",
			},
		);
		const b = await r.json();
		if (!r.ok) throw new Error(b.error || "Request failed");
		const chat = updateChat(f, { ...b, sessid: id });
		if (f === folder && id === sessid) {
			if (chat.queued) elePrompt.value = chat.queued;
			growPrompt();
			renderQueuedPrompts("");
			htmx.trigger(eleChat, "refresh");
		}
		apiLoadSessList(f);
	} catch (err) {
		startPollSess(f, id);
		setError(err.message);
	} finally {
		button.disabled = false;
		button.innerHTML = stopIcon;
	}
});

$("#unqueue").addEventListener("click", async (e) => {
	if (!sessid) return;
	const f = folder,
		id = sessid,
		harness = chatInfo(folder, sessid)?.harness || "",
		button = e.currentTarget;
	button.disabled = true;
	try {
		const r = await fetch(
			`/api/unqueue?folder=${enc(f)}&sessid=${enc(id)}&harness=${enc(harness)}`,
			{ method: "POST" },
		);
		const b = await r.json();
		if (!r.ok) throw new Error(b.error || "Request failed");
		updateChat(f, { ...b, sessid: id, queued: "", queued_images: [] });
		if (f === folder && id === sessid) {
			if (b.queued) elePrompt.value = b.queued;
			await addPromptImages(b.queued_images || []);
			growPrompt();
			renderQueuedPrompts("", []);
		}
		apiLoadSessList(f);
	} catch (err) {
		setError(err.message);
	} finally {
		button.disabled = false;
	}
});

const collapseBtn = $("#collapse-all");
collapseBtn.addEventListener("click", () => {
	const blocks = [
		...eleChat.querySelectorAll(
			"article.thinking details, article.events > details",
		),
	];
	const open = blocks.some((block) => block.open);
	for (const block of blocks) block.open = !open;
	const label = open ? "Expand all" : "Collapse all";
	collapseBtn.title = label;
	collapseBtn.setAttribute("aria-label", label);
	const icon = collapseBtn.querySelector("i");
	icon.className = `icon icon-${open ? "maximize-2" : "minimize-2"}`;
});

setInterval(() => {
	apiRefreshWorkspace();
}, 30_000);
apiLoadProjects();
