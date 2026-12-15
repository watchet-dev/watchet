<script lang="ts">
	// One command of the commands tab: name, state and age; opened, its delivery times, error and
	// result.
	import type { Command } from '#lib/api/types/servers.js';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatDateTime, formatStamp } from '#lib/utils/time.js';
	import { ago, duration } from './format.js';

	type Props = { command: Command };
	let { command: c }: Props = $props();

	const tone = (s: Command['state']) =>
		s === 'done' ? 'ok' : s === 'failed' || s === 'outcome_unknown' ? 'danger' : 'neutral';
	const pretty = (v: unknown) => JSON.stringify(v, null, 2);
	const stamp = (ms: number | null) => (ms == null ? '—' : formatDateTime(ms));
	const times = $derived([
		{ k: 'created', v: stamp(c.created), title: formatStamp(c.created) },
		{ k: 'sent', v: stamp(c.sent_ms), title: formatStamp(c.sent_ms) },
		{ k: 'acked', v: stamp(c.acked_ms), title: formatStamp(c.acked_ms) },
		{ k: 'progress', v: stamp(c.last_progress_ms), title: formatStamp(c.last_progress_ms) },
		{ k: 'finished', v: stamp(c.finished_ms), title: formatStamp(c.finished_ms) },
		{ k: 'timeout', v: duration(c.timeout_s), title: '' },
		...(c.redeliver && c.until_ms != null
			? [{ k: 'until', v: stamp(c.until_ms), title: formatStamp(c.until_ms) }]
			: [])
	]);
</script>

<details>
	<summary class="flex cursor-pointer items-center gap-3">
		<span class="font-mono text-[0.8125rem]">{c.name}</span>
		<StatusBadge tone={tone(c.state)}>{t(`servers.commands.state.${c.state}`)}</StatusBadge>
		<span class="ml-auto text-xs text-text-tertiary" title={formatStamp(c.created)}>
			{ago(c.created)}
		</span>
	</summary>
	<dl class="mt-3 grid grid-cols-4 gap-x-6 gap-y-2">
		{#each times as x (x.k)}
			<div class="min-w-0">
				<dt class="text-xs text-text-tertiary">{t(`servers.commands.time.${x.k}`)}</dt>
				<dd class="mt-0.5 truncate text-[0.8125rem] tabular-nums" title={x.title}>{x.v}</dd>
			</div>
		{/each}
	</dl>
	{#if c.error}<p class="mt-2 text-[0.8125rem] text-danger">{c.error}</p>{/if}
	{#if c.result != null}
		<pre
			class="mt-2 max-h-96 overflow-auto rounded-md bg-surface-raised p-3 font-mono text-xs">{pretty(
				c.result
			)}</pre>
	{/if}
</details>
