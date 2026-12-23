<script lang="ts">
	// Page header of a heartbeat: name, status badge and a meta line (schedule, grace, last ping, next
	// ping, mute), with the page's `badge` after the status and its actions on the right.
	import type { Snippet } from 'svelte';
	import type { Heartbeat } from '#lib/api/types/heartbeats.js';
	import BackLink from '#lib/components/common/BackLink.svelte';
	import { isMuted } from '#lib/components/common/mute.js';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import { duration } from '#lib/components/sites/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatStamp, timeAgo } from '#lib/utils/time.js';
	import { heartbeatTone, scheduleText, span } from './format.js';

	type Props = { heartbeat: Heartbeat; back: string; badge?: Snippet; actions?: Snippet };
	let { heartbeat: h, back, badge, actions }: Props = $props();
</script>

<header class="mb-6 flex flex-wrap items-start gap-4">
	<div class="min-w-48 flex-1">
		<div class="flex items-center gap-3">
			<BackLink href={back} />
			<h1 class="-ml-1 truncate text-2xl leading-8 font-semibold tracking-[-0.02em]">{h.name}</h1>
			<span title={formatStamp(h.status_since_ms)}>
				<StatusBadge tone={heartbeatTone[h.status]}>
					{t(`heartbeats.status.${h.status}`)}{#if h.status !== 'new'}
						· {t('heartbeats.for', { d: duration(Date.now() - h.status_since_ms) })}{/if}
				</StatusBadge>
			</span>
			{@render badge?.()}
		</div>
		<div class="mt-1 flex flex-wrap items-center gap-x-3 text-xs text-text-tertiary">
			<span class={h.schedule_kind === 'cron' ? 'font-mono' : ''}>{scheduleText(h)}</span>
			<span>{t('heartbeats.meta.grace', { span: span(h.grace_s) })}</span>
			<span title={formatStamp(h.last_ping_ms)}>
				{#if h.last_ping_ms != null && h.last_ping_kind}
					{t('heartbeats.meta.last_ping', {
						kind: t(`heartbeats.kind.${h.last_ping_kind}`),
						ago: timeAgo(h.last_ping_ms)
					})}
				{:else}{t('heartbeats.meta.no_ping')}{/if}
			</span>
			{#if h.next_due_ms != null}
				<span title={formatStamp(h.next_due_ms)}>
					{t('heartbeats.meta.next', { when: timeAgo(h.next_due_ms) })}
				</span>
			{/if}
			{#if isMuted(h.muted_until_ms)}
				<span title={formatStamp(h.muted_until_ms)}>{t('common.mute.muted')}</span>
			{/if}
		</div>
	</div>
	{#if actions}<div class="ml-auto flex flex-wrap items-center justify-end gap-2">
			{@render actions()}
		</div>{/if}
</header>
