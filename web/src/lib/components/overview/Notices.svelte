<script lang="ts">
	// Mandatory notices of the last 30 days that no channel has delivered: there was none, or its sends failed.
	// They cannot be dismissed (security notices), only collapsed to one line per browser; a newer
	// notice expands them again.
	import ShieldAlert from '@lucide/svelte/icons/shield-alert';
	import { ws } from '#lib/api/http.js';
	import type { Notice } from '#lib/api/types/overview.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { prefs } from '#lib/stores/prefs.svelte.js';
	import { kindLabel } from '../notifications/kinds.js';
	import { formatDay, formatStamp } from '#lib/utils/time.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import { Button } from '#lib/components/ui/button/index.js';

	type Props = { notices: Notice[]; slug: string };
	let { notices, slug }: Props = $props();

	const newest = $derived(notices.reduce((a, b) => (b.at > a.at ? b : a)));
	const collapsed = $derived(prefs.noticesSeen === newest.incident_id);
</script>

<Callout tone="warning" icon={ShieldAlert}>
	{#if collapsed}
		<span class="font-medium">{tn('overview.notice.summary', notices.length)}</span>
	{:else}
		<ul class="space-y-1">
			{#each notices as n (n.incident_id)}
				<li>
					<!-- The reason names who and what ("Hub admin Dima joined as developer"). -->
					<span class="font-medium">{n.reason || kindLabel(n.kind)}</span>
					<span class="text-text-tertiary" title={formatStamp(n.at)}> · {formatDay(n.at)}</span>
				</li>
			{/each}
		</ul>
		<p class="mt-1 text-text-secondary">{t('overview.notice.undelivered')}</p>
	{/if}
	{#snippet action()}
		{#if collapsed}
			<Button variant="link" onclick={() => prefs.setNoticesSeen(null)}>
				{t('overview.notice.expand')}
			</Button>
		{:else}
			<Button variant="link" href={ws(slug, '/notifications')}>{t('overview.notice.add')}</Button>
			<Button variant="ghost" size="sm" onclick={() => prefs.setNoticesSeen(newest.incident_id)}>
				{t('overview.notice.collapse')}
			</Button>
		{/if}
	{/snippet}
</Callout>
