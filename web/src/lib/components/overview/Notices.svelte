<script lang="ts">
	// Mandatory notices of the last 30 days that reached nobody: the workspace had no enabled channel.
	import ShieldAlert from '@lucide/svelte/icons/shield-alert';
	import { ws } from '#lib/api/http.js';
	import type { Notice } from '#lib/api/types/overview.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { kindLabel } from '../notifications/kinds.js';
	import { formatDay } from '#lib/utils/time.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import { Button } from '#lib/components/ui/button/index.js';

	type Props = { notices: Notice[]; slug: string };
	let { notices, slug }: Props = $props();
</script>

{#each notices as n (n.incident_id)}
	<Callout tone="warning" icon={ShieldAlert}>
		<span class="font-medium">{kindLabel(n.kind)}</span>
		<span class="text-text-tertiary"> · {formatDay(n.at)}</span>
		{#if n.reason}<br />{n.reason}{/if}
		<br /><span class="text-text-secondary">{t('overview.notice.undelivered')}</span>
		{#snippet action()}
			<Button variant="link" href={ws(slug, '/notifications')}>{t('overview.notice.add')}</Button>
		{/snippet}
	</Callout>
{/each}
