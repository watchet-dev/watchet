<script lang="ts">
	// What the issue's status means now: when it was resolved and for which release, how long an
	// ignore lasts (until a time, a number of events, whichever comes first), the last regression,
	// and every environment the issue was seen in.
	import type { Issue } from '#lib/api/types/errors.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { formatNumber } from '#lib/utils/format.js';
	import { formatDateTime, formatStamp } from '#lib/utils/time.js';
	import { issueNotes, type StateNote } from './issueState.js';

	type Props = { issue: Issue };
	let { issue }: Props = $props();

	const notes = $derived(issueNotes(issue));

	function ignored(n: Extract<StateNote, { kind: 'ignored' }>): string {
		const left =
			n.left == null ? '' : tn('errors.state.events_left', n.left, { n: formatNumber(n.left) });
		if (n.until && left)
			return t('errors.state.ignored_both', { at: formatDateTime(n.until), left });
		if (n.until) return t('errors.state.ignored_until', { at: formatDateTime(n.until) });
		if (left) return t('errors.state.ignored_count', { left });
		return t('errors.state.ignored_forever');
	}
	function text(n: StateNote): string {
		if (n.kind === 'ignored') return ignored(n);
		if (n.kind === 'regressed') return t('errors.state.regressed', { at: formatDateTime(n.at) });
		const at = n.at ? formatDateTime(n.at) : '—';
		return n.release
			? t('errors.state.resolved_next', { at, release: n.release })
			: t('errors.state.resolved', { at });
	}
	const stamp = (n: StateNote) => (n.kind === 'ignored' ? formatStamp(n.until) : formatStamp(n.at));
</script>

{#if notes.length || issue.environments.length}
	<div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-sm text-text-secondary">
		{#each notes as n (n.kind)}
			<span title={stamp(n) || undefined}>{text(n)}</span>
		{/each}
		{#if issue.environments.length}
			<span class="flex min-w-0 items-center gap-1.5">
				{t('errors.state.envs')}
				{#each issue.environments as e (e)}
					<span class="rounded-sm border border-border-default px-1.5 font-mono text-xs">{e}</span>
				{/each}
			</span>
		{/if}
	</div>
{/if}
