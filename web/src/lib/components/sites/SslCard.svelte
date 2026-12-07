<script lang="ts">
	// The site's certificate in short, linking to /ssl. Polled every 60 s.
	import ShieldCheck from '@lucide/svelte/icons/shield-check';
	import { api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { SSLTarget } from '#lib/api/types/ssl.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import DaysLeft from '#lib/components/ssl/DaysLeft.svelte';
	import { stateTone } from '#lib/components/ssl/state.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatDate } from '#lib/utils/time.js';

	type Props = { slug: string; targetId: string };
	let { slug, targetId }: Props = $props();
	const res = poll(
		(signal) => api.get<SSLTarget>(ws(slug, `/ssl/${targetId}`), { signal }),
		60_000
	);
	$effect(() => res.start());
</script>

<Card.Root>
	<Card.Header>
		<Card.Title class="flex items-center gap-2">
			<ShieldCheck class="size-4 text-text-muted" />{t('sites.ssl.title')}
		</Card.Title>
		<Card.Action>
			<a href={ws(slug, '/ssl')} class="text-[13px] text-link hover:underline">
				{t('sites.ssl.all')}
			</a>
		</Card.Action>
	</Card.Header>
	<Card.Content>
		{#if res.error && !res.data}
			<ErrorState error={res.error} onretry={res.refresh} compact />
		{:else if !res.data}
			<Skeleton class="h-16" />
		{:else}
			{@const x = res.data}
			<dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-[13px]">
				<dt class="text-text-tertiary">{t('ssl.col.state')}</dt>
				<dd><StatusBadge tone={stateTone[x.state]}>{t(`ssl.state.${x.state}`)}</StatusBadge></dd>
				<dt class="text-text-tertiary">{t('ssl.col.days_left')}</dt>
				<dd><DaysLeft target={x} /></dd>
				<dt class="text-text-tertiary">{t('ssl.col.valid_to')}</dt>
				<dd>{x.not_after_ms ? formatDate(x.not_after_ms) : '—'}</dd>
				<dt class="text-text-tertiary">{t('ssl.col.issuer')}</dt>
				<dd class="truncate">{x.issuer ?? '—'}</dd>
			</dl>
			{#if x.error}<p class="mt-2 font-mono text-xs text-danger">{x.error}</p>{/if}
		{/if}
	</Card.Content>
</Card.Root>
