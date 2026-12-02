const statusView = document.querySelector("#server-status");
const statusUpdate = document.querySelector("#status-update");
const STATUS_REFRESH_INTERVAL = 600_000;
let statusRefreshTimer = null;

function renderStatus(status) {
	statusView.replaceChildren();
	const version = document.createElement("p");
	version.textContent = `Version: ${status.version || "unknown"}`;
	version.append(
		document.createElement("br"),
		`Latest: ${status.latest || "(error)"}`,
	);
	const update = document.createElement("p"),
		updateError =
			status.version === "(devel)"
				? "Update availability cannot be determined for development builds."
				: "Could not check for updates.";
	update.textContent =
		status.update ||
		(status.update_check_failed
			? updateError
			: `You’re up to date: version ${status.version || "unknown"}.`);
	statusUpdate.hidden = !status.update;
	statusView.append(version, update);
	if (status.update_command) {
		const updateAction = document.createElement("div"),
			command = document.createElement("pre"),
			button = document.createElement("button");
		command.className = "status-update-command";
		command.textContent = status.update_command;
		button.type = "button";
		button.textContent = "Upgrade ahweb";
		button.addEventListener("click", async () => {
			button.disabled = true;
			try {
				const response = await fetch("/api/update", { method: "POST" });
				if (!response.ok) throw new Error("Could not start update");
				window.setNotice(
					"update",
					"Update started. Ahweb may restart shortly.",
				);
			} catch (err) {
				window.setNotice("error", err.message);
				button.disabled = false;
			}
		});
		updateAction.append(button);
		statusView.append(command, updateAction);
	}

	const pollStatus = document.createElement("p");
	pollStatus.textContent = status.poll_status || "poll.session 0";
	statusView.append(pollStatus);

	const harnesses = document.createElement("section"),
		harnessTitle = document.createElement("h3"),
		harnessRows = document.createElement("div");
	harnessTitle.textContent = "Harnesses";
	harnessRows.className = "status-harnesses";
	for (const harness of status.harnesses || []) {
		const row = document.createElement("div"),
			icon = document.createElement("i"),
			name = document.createElement("strong"),
			state = document.createElement("span");
		row.className = "status-harness-row";
		icon.className = `icon icon-${harness.available ? "check" : "x"}`;
		icon.setAttribute("role", "img");
		icon.setAttribute(
			"aria-label",
			harness.available ? "Available" : "Unavailable",
		);
		icon.classList.add(harness.available ? "status-ok" : "status-error");
		name.textContent = harness.name;
		state.textContent = harness.available
			? "available"
			: `unavailable${harness.reason ? ` — ${harness.reason}` : ""}`;
		row.append(icon, name, state);
		harnessRows.append(row);
	}
	if (!(status.harnesses || []).length) {
		const empty = document.createElement("p");
		empty.className = "status-empty";
		empty.textContent = "No harnesses configured";
		harnessRows.append(empty);
	}
	harnesses.append(harnessTitle, harnessRows);
	statusView.append(harnesses);

	const activeCLI = document.createElement("section"),
		activeCLITitle = document.createElement("h3"),
		activeCLIRows = document.createElement("div"),
		cliSessions = status.active_cli || [];
	activeCLITitle.textContent = `Active CLI (${cliSessions.length})`;
	activeCLIRows.className = "status-harnesses";
	for (const cli of cliSessions) {
		const row = document.createElement("div"),
			folder = document.createElement("strong"),
			pid = document.createElement("span");
		row.className = "status-harness-row";
		folder.textContent = cli.folder;
		pid.textContent = `PID ${cli.pid}`;
		row.append(folder, pid);
		activeCLIRows.append(row);
	}
	if (!cliSessions.length) {
		const empty = document.createElement("p");
		empty.className = "status-empty";
		empty.textContent = "No active CLI sessions";
		activeCLIRows.append(empty);
	}
	activeCLI.append(activeCLITitle, activeCLIRows);
	statusView.append(activeCLI);

	const projects = document.createElement("section"),
		projectsTitle = document.createElement("h3"),
		projectList = status.projects || [],
		worktreeCount = projectList.reduce(
			(total, project) => total + (project.worktrees || []).length,
			0,
		);
	projectsTitle.textContent = `Projects (${projectList.length} roots, ${worktreeCount} worktrees)`;
	projects.append(projectsTitle);
	if (projectList.length) {
		const table = document.createElement("table"),
			head = table.createTHead().insertRow();
		table.className = "status-projects";
		for (const label of ["Root", "Worktrees", "Sessions"]) {
			const cell = document.createElement("th");
			cell.scope = "col";
			cell.textContent = label;
			head.append(cell);
		}
		const body = table.createTBody();
		for (const project of projectList) {
			const worktrees = project.worktrees || [],
				sessions = worktrees.reduce(
					(total, worktree) => total + worktree.sessions,
					0,
				),
				row = body.insertRow(),
				cell = row.insertCell();
			cell.colSpan = 3;
			cell.className = "status-project-root";
			const details = document.createElement("details"),
				summary = document.createElement("summary");
			summary.className = "status-project-summary";
			for (const value of [project.root, worktrees.length, sessions]) {
				const item = document.createElement("span");
				item.textContent = value;
				summary.append(item);
			}
			details.append(summary);
			if (project.error) {
				const error = document.createElement("p");
				error.className = "status-project-error";
				error.textContent = project.error;
				details.append(error);
			}
			if (worktrees.length) {
				const nested = document.createElement("table"),
					nestedHead = nested.createTHead().insertRow(),
					nestedBody = nested.createTBody();
				nested.className = "status-worktrees";
				for (const label of ["Path", "Branch", "Sessions"]) {
					const heading = document.createElement("th");
					heading.scope = "col";
					heading.textContent = label;
					nestedHead.append(heading);
				}
				for (const worktree of worktrees) {
					const worktreeRow = nestedBody.insertRow(),
						path = worktreeRow.insertCell(),
						branch = worktreeRow.insertCell(),
						count = worktreeRow.insertCell();
					path.textContent = worktree.path;
					branch.textContent = worktree.branch || "";
					count.textContent = worktree.sessions;
				}
				details.append(nested);
			}
			cell.append(details);
		}
		projects.append(table);
	} else {
		const empty = document.createElement("p");
		empty.className = "status-empty";
		empty.textContent = "No projects configured";
		projects.append(empty);
	}
	statusView.append(projects);
}

window.addEventListener("server-status", (event) => renderStatus(event.detail));
window.addEventListener("server-status-error", (event) => {
	statusUpdate.hidden = true;
	statusView.textContent = event.detail || "Could not load server status";
});
async function apiLoadStatus() {
	if (statusRefreshTimer !== null) {
		window.clearTimeout(statusRefreshTimer);
		statusRefreshTimer = null;
	}
	try {
		const response = await fetch("/api/status");
		if (!response.ok) throw new Error("Could not load server status");
		const body = await response.json();
		window.dispatchEvent(new CustomEvent("server-status", { detail: body }));
		return body;
	} catch (err) {
		window.dispatchEvent(
			new CustomEvent("server-status-error", { detail: err.message }),
		);
	} finally {
		if (statusRefreshTimer !== null) {
			window.clearTimeout(statusRefreshTimer);
		}
		statusRefreshTimer = window.setTimeout(() => {
			statusRefreshTimer = null;
			apiLoadStatus();
		}, STATUS_REFRESH_INTERVAL);
	}
}
window.apiLoadStatus = apiLoadStatus;

document.querySelector("#status-refresh").addEventListener("click", () => {
	window.apiLoadStatus()?.then?.(() => window.apiLoadModels?.());
});

apiLoadStatus().then(() => window.apiLoadModels?.());

(() => {
	const view = document.querySelector("#perf-view"),
		summary = document.querySelector("#perf-summary"),
		report = document.querySelector("#perf-report");
	let longTaskCount = 0,
		longTaskMax = 0,
		inputMax = 0,
		latestReport = "";

	for (const [type, update] of [
		[
			"longtask",
			(entry) => {
				longTaskCount++;
				longTaskMax = Math.max(longTaskMax, entry.duration);
			},
		],
		[
			"event",
			(entry) => {
				inputMax = Math.max(inputMax, entry.duration);
			},
		],
	]) {
		if (
			typeof PerformanceObserver === "undefined" ||
			!PerformanceObserver.supportedEntryTypes?.includes(type)
		)
			continue;
		try {
			const observer = new PerformanceObserver((list) =>
				list.getEntries().forEach(update),
			);
			observer.observe(
				type === "event"
					? { type, buffered: true, durationThreshold: 16 }
					: { type, buffered: true },
			);
		} catch {}
	}

	function browserPerf() {
		const nav = performance.getEntriesByType("navigation")[0],
			resources = performance.getEntriesByType("resource");
		return {
			navigation_ms: nav
				? Math.round(nav.loadEventEnd || performance.now())
				: 0,
			resource_count: resources.length,
			resource_transfer_bytes: resources.reduce(
				(sum, item) => sum + item.transferSize,
				0,
			),
			resource_max_ms: Math.round(
				resources.reduce((max, item) => Math.max(max, item.duration), 0),
			),
			long_task_count: longTaskCount,
			long_task_max_ms: Math.round(longTaskMax),
			input_event_max_ms: Math.round(inputMax),
			messages: document.querySelectorAll("#messages > article").length,
		};
	}

	function render(server, browser) {
		const metrics = [];
		for (const item of server.endpoints || []) {
			metrics.push([`${item.name} p95`, item.p95_ms, 500, "ms"]);
			metrics.push([
				`${item.name} payload`,
				item.last_bytes || 0,
				524288,
				"bytes",
			]);
		}
		for (const item of server.adapters || []) {
			metrics.push([`${item.name} p95`, item.p95_ms, 1000, "ms"]);
		}
		metrics.push(
			["Poll queue p95", server.poll_queue_wait?.p95_ms || 0, 500, "ms"],
			["Go heap", Math.round(server.heap_alloc_bytes / 1048576), 512, "MiB"],
			["Go goroutines", server.goroutines, 1000, "count"],
			["Page load", browser.navigation_ms, 3000, "ms"],
			["Resources", browser.resource_transfer_bytes, 4194304, "bytes"],
			["Slowest resource", browser.resource_max_ms, 1000, "ms"],
			["Long tasks", browser.long_task_count, 0, "count"],
			["Long task max", browser.long_task_max_ms, 50, "ms"],
			["Slowest input event", browser.input_event_max_ms, 200, "ms"],
			["Messages", browser.messages, 1000, "count"],
		);
		const table = document.createElement("table"),
			head = table.createTHead().insertRow(),
			body = table.createTBody();
		table.id = "perf-table";
		for (const label of ["Metric", "Actual", "Budget"]) {
			const cell = document.createElement("th");
			cell.scope = "col";
			cell.textContent = label;
			head.append(cell);
		}
		for (const [name, actual, budget, unit] of metrics) {
			const row = body.insertRow();
			row.insertCell().textContent = name;
			const value = row.insertCell(),
				limit = row.insertCell();
			value.textContent = `${Math.round(actual)} ${unit}`;
			value.dataset.overBudget = actual > budget;
			limit.textContent = `${budget} ${unit}`;
		}
		view.replaceChildren(table);
		latestReport = JSON.stringify({ server, browser }, null, 2);
		report.textContent = latestReport;
		report.hidden = false;
		summary.textContent = `Server samples: ${server.samples} across ${server.window}-sample windows. Browser long tasks: ${browser.long_task_count}.`;
	}

	async function refresh() {
		summary.textContent = "Sampling…";
		try {
			const response = await fetch("/api/perf");
			if (!response.ok) throw new Error("Could not load performance metrics");
			render(await response.json(), browserPerf());
		} catch (err) {
			summary.textContent = "Could not load performance metrics";
			window.setNotice("error", err.message);
		}
	}

	document.querySelector("#perf-refresh").addEventListener("click", refresh);
	document.querySelector("#perf-copy").addEventListener("click", async () => {
		if (!latestReport) await refresh();
		if (!latestReport) return;
		try {
			await navigator.clipboard.writeText(latestReport);
			window.setNotice("perf", "Performance report copied.");
		} catch {
			window.setNotice("error", "Could not copy performance report");
		}
	});
})();
