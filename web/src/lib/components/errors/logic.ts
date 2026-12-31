// Pure logic of the Errors screens: list merging, stack frame grouping, setup snippets, diffs.
import type {
	EventItem,
	Frame,
	Issue,
	Platform,
	Project,
	ProjectDetail,
	ProjectInput
} from '#lib/api/types/errors.js';

export type IssueFilters = {
	project?: string;
	status: 'unresolved' | 'resolved' | 'ignored' | 'all';
	level?: string;
	environment?: string;
	release?: string;
	q?: string;
};

/** Query of GET errors/issues (S4-API-8); empty values are left out, as the hub rejects them. */
export const issueQuery = (f: IssueFilters) => ({
	project: f.project || undefined,
	status: f.status,
	level: f.level || undefined,
	environment: f.environment || undefined,
	release: f.release || undefined,
	q: f.q?.trim() ? f.q.trim().slice(0, 100) : undefined
});

/**
 * A poll of the issue list updates the rows on screen in place and only counts the issues that are
 * not shown yet, so rows never jump under the pointer ("N new issues — show").
 */
export function mergeIssues(shown: Issue[], fresh: Issue[]) {
	const byId = new Map(fresh.map((i) => [i.id, i]));
	const ids = new Set(shown.map((i) => i.id));
	return {
		rows: shown.map((i) => byId.get(i.id) ?? i),
		newCount: fresh.filter((i) => !ids.has(i.id)).length
	};
}

/** Environments to offer in the filter: those seen on loaded issues plus the selected one. */
export function knownEnvs(issues: Issue[], selected?: string): string[] {
	const s = new Set<string>();
	for (const i of issues) for (const e of i.environments) s.add(e);
	if (selected) s.add(selected);
	return [...s].sort();
}

export type FrameRow =
	{ kind: 'frame'; frame: Frame; key: string } | { kind: 'library'; frames: Frame[]; key: string };

/**
 * Frames come oldest first (Sentry order); the trace shows the innermost first. In "app" mode runs of
 * library frames fold into one row; in "full" mode every frame has its own row. A trace without any
 * in-app frame is shown in full, so it never reads as empty.
 */
export function frameRows(frames: Frame[], appOnly: boolean): FrameRow[] {
	const list = [...frames].reverse();
	const fold = appOnly && list.some((f) => f.in_app);
	const out: FrameRow[] = [];
	list.forEach((frame, i) => {
		const key = `${i}`;
		if (!fold || frame.in_app) return out.push({ kind: 'frame', frame, key });
		const last = out.at(-1);
		if (last?.kind === 'library') last.frames.push(frame);
		else out.push({ kind: 'library', frames: [frame], key });
	});
	return out;
}

export const frameFile = (f: Frame) => f.filename || f.abs_path || f.module || '?';

/** Context lines with their numbers; the context line is marked. */
export function frameLines(f: Frame) {
	if (!f.context_line && !f.pre_context?.length) return [];
	const pre = f.pre_context ?? [];
	const post = f.post_context ?? [];
	const start = (f.lineno ?? pre.length + 1) - pre.length;
	return [...pre, f.context_line ?? '', ...post].map((text, i) => ({
		n: start + i,
		text,
		hit: i === pre.length
	}));
}

/** Share of each value of a field among the loaded events, most frequent first. */
export function distribution(events: EventItem[], pick: (e: EventItem) => string | undefined) {
	const counts = new Map<string, number>();
	for (const e of events) {
		const v = pick(e);
		if (v) counts.set(v, (counts.get(v) ?? 0) + 1);
	}
	const total = events.length || 1;
	return [...counts]
		.sort((a, b) => b[1] - a[1])
		.slice(0, 5)
		.map(([value, n]) => ({ value, n, pct: Math.round((n / total) * 100) }));
}

export type SnippetTab = 'laravel' | 'javascript' | 'node' | 'python' | 'go';
export const SNIPPET_TABS: SnippetTab[] = ['laravel', 'javascript', 'node', 'python', 'go'];
/** Python, Go and Node are untested in v0.3 (spec 4.11, "later"). */
export const UNTESTED: SnippetTab[] = ['node', 'python', 'go'];

export const tabFor = (p: Platform): SnippetTab => (p === 'php' || p === 'other' ? 'laravel' : p);

type Snippet = {
	install: string;
	config: string;
	/** How to name the running release (S24-UI-3); not in `config`, or a copy would send the example forever. */
	release: string;
};

/** SDK setup per platform, spec 4.11 "Add project form". */
export function snippet(tab: SnippetTab, dsn: string): Snippet {
	switch (tab) {
		case 'laravel':
			return {
				install: 'composer require sentry/sentry-laravel',
				config: `# .env\nSENTRY_LARAVEL_DSN=${dsn}`,
				release: '# .env\nSENTRY_RELEASE="shop@1.4.0"'
			};
		case 'javascript':
			return {
				install: 'npm i @sentry/browser',
				config: `import * as Sentry from '@sentry/browser';\n\nSentry.init({ dsn: "${dsn}" });`,
				release: 'Sentry.init({ …, release: "shop@1.4.0" });'
			};
		case 'node':
			return {
				install: 'npm i @sentry/node',
				config: `const Sentry = require('@sentry/node');\n\nSentry.init({ dsn: "${dsn}" });`,
				release: 'Sentry.init({ …, release: "shop@1.4.0" });'
			};
		case 'python':
			return {
				install: 'pip install sentry-sdk',
				// With the brotli package installed the SDK sends Brotli, which the hub refuses (S4-ING-8).
				config: `import sentry_sdk\n\nsentry_sdk.init(\n    dsn="${dsn}",\n    _experiments={"transport_compression_algo": "gzip"},\n)`,
				release: 'sentry_sdk.init(…, release="shop@1.4.0")'
			};
		case 'go':
			return {
				install: 'go get github.com/getsentry/sentry-go',
				config: `sentry.Init(sentry.ClientOptions{Dsn: "${dsn}"})`,
				release: 'sentry.Init(sentry.ClientOptions{…, Release: "shop@1.4.0"})'
			};
	}
}

/** One origin or environment per line → a clean list. */
export const lines = (s: string): string[] => [
	...new Set(
		s
			.split('\n')
			.flatMap((l) => l.split(','))
			.map((x) => x.trim())
			.filter(Boolean)
	)
];

const KEYS: (keyof ProjectInput)[] = [
	'name',
	'platform',
	'allowed_origins',
	'rate_limit_per_min',
	'retention_d',
	'storage_budget_mb',
	'max_issues',
	'paused',
	'scrub_enabled',
	'ip_mode',
	'keep_email',
	'keep_extra',
	'alert_include_message',
	'min_alert_level',
	'alert_envs'
];

/** Only the fields the user changed, so PATCH audits exactly those (S4-API-6). */
export function projectChanges(before: Project, draft: ProjectInput): ProjectInput {
	const out: Record<string, unknown> = {};
	for (const k of KEYS) {
		const a = before[k];
		const b = draft[k];
		if (b !== undefined && JSON.stringify(a) !== JSON.stringify(b)) out[k] = b;
	}
	return out;
}

/**
 * The settings draft over a newer project: fields changed since `base` keep their input, all others take the new
 * values. A line just begun is input too, so spaces and line breaks count.
 */
export function rebaseDraft<T extends object>(base: T, draft: T, next: T): T {
	const out = { ...next };
	for (const k in next) if (JSON.stringify(base[k]) !== JSON.stringify(draft[k])) out[k] = draft[k];
	return out;
}

export const IGNORE_OPTIONS = [
	{ key: 'forever', body: {} },
	{ key: '1h', body: { ignore_for_s: 3600 } },
	{ key: '24h', body: { ignore_for_s: 86400 } },
	{ key: '100', body: { ignore_count: 100 } }
] as const;

/** Totals of the Errors page's stat tiles over every project. */
export function projectTotals(projects: ProjectDetail[]) {
	let unresolved = 0;
	let withOpen = 0;
	let events = 0;
	let bytes = 0;
	let paused = 0;
	for (const p of projects) {
		unresolved += p.usage.unresolved;
		if (p.usage.unresolved > 0) withOpen++;
		events += p.usage.events;
		bytes += p.stored_bytes;
		if (p.paused) paused++;
	}
	return { unresolved, withOpen, events, bytes, paused };
}

/**
 * "Illuminate\Database\QueryException: SQLSTATE[HY000]…" → type "QueryException" and the message,
 * for the issue table's two lines. A title that does not start with an exception name stays whole.
 */
export function splitTitle(title: string): { type: string; message: string } {
	const at = title.indexOf(': ');
	const head = at > 0 ? title.slice(0, at) : '';
	if (!head || head.includes(' ')) return { type: title, message: '' };
	const short = head.slice(Math.max(head.lastIndexOf('\\'), head.lastIndexOf('.')) + 1);
	return { type: short || head, message: title.slice(at + 2) };
}

/** The row tag: regressed wins over new; only unresolved issues carry one. */
export function issueTag(issue: Issue, now = Date.now()): 'regressed' | 'new' | null {
	if (issue.status !== 'unresolved') return null;
	if (issue.regressed_ms) return 'regressed';
	return issue.first_seen_ms >= now - 24 * 3600_000 ? 'new' : null;
}
