<script lang="ts">
	// Mandatory notices of the last 30 days that reached nobody: the workspace had no enabled channel.
	import ShieldAlert from '@lucide/svelte/icons/shield-alert';
	import { ws } from '#lib/api/http.js';
	import type { Notice } from '#lib/api/types/overview.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { kindLabel } from '../notifications/kinds.js';
	import { date } from './format.js';

	type Props = { notices: Notice[]; slug: string };
	let { notices, slug }: Props = $props();
</script>

{#each notices as n (n.incident_id)}
	<div
		role="status"
		class="flex items-start gap-3 rounded-lg border border-warning-edge bg-warning-tint px-4 py-3 text-[13px] leading-5"
	>
		<ShieldAlert class="mt-0.5 size-4 shrink-0 text-warning" />
		<p class="flex-1">
			<span class="font-medium">{kindLabel(n.kind)}</span>
			<span class="text-text-tertiary"> · {date(n.at)}</span>
			{#if n.reason}<br />{n.reason}{/if}
			<br /><span class="text-text-secondary">{t('overview.notice.undelivered')}</span>
		</p>
		<a
			href={ws(slug, '/notifications')}
			class="font-medium whitespace-nowrap text-link hover:underline"
		>
			{t('overview.notice.add')}
		</a>
	</div>
{/each}
