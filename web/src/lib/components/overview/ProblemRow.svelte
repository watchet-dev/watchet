<script lang="ts">
	import type { Problem } from '#lib/api/types/overview.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { cn } from '#lib/utils.js';
	import { kindLabel } from '../notifications/kinds.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { formatDurationShort } from '#lib/utils/format.js';
	import { reasonText } from '../sites/conditions.js';
	import { sourceIcon } from './source.js';
	import { toneTile } from '#lib/components/common/styles.js';
	import { severityTone } from './summary.js';

	type Props = { problem: Problem; now: number };
	let { problem: p, now }: Props = $props();

	const tone = $derived(severityTone(p.severity));
	const Icon = $derived(sourceIcon(p.source_type));
	const edge = $derived(
		tone === 'danger'
			? 'before:bg-danger'
			: tone === 'warning'
				? 'before:bg-warning'
				: 'before:bg-info'
	);
	// Only same-origin SPA paths become links.
	const href = $derived(p.url.startsWith('/') && !p.url.startsWith('//') ? p.url : undefined);
</script>

<li
	class={cn(
		'relative flex items-start gap-4 border-t border-border-subtle px-6 py-4 before:absolute before:inset-y-0 before:left-0 before:w-[3px]',
		edge
	)}
>
	<div class={cn('flex size-10 shrink-0 items-center justify-center rounded-lg', toneTile(tone))}>
		<Icon class="size-[1.125rem]" />
	</div>
	<div class="min-w-0 flex-1">
		<p class="truncate text-[0.9375rem] leading-6 font-medium">
			{p.name}<span class="font-normal text-text-tertiary"> · {kindLabel(p.kind)}</span>
		</p>
		{#if p.reason}
			<p class="text-[0.8125rem] leading-5 text-text-secondary">{reasonText(p.reason)}</p>
		{/if}
	</div>
	<span
		class="mt-1.5 font-mono text-[0.8125rem] whitespace-nowrap text-text-secondary tabular-nums"
		title={t('overview.problem.since', { d: formatDurationShort(now - p.started_ms) })}
	>
		{formatDurationShort(now - p.started_ms)}
	</span>
	{#if href}
		<Button variant="outline" size="sm" {href} class="mt-0.5">{t('overview.problem.open')}</Button>
	{/if}
</li>
