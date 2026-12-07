<script lang="ts">
	// The site's certificate in short, linking to /ssl. Polled every 60 s.
	import ShieldCheck from '@lucide/svelte/icons/shield-check';
	import { api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { SSLTarget } from '#lib/api/types/ssl.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import DaysLeft from '#lib/components/ssl/DaysLeft.svelte';
	import { stateTone } from '#lib/components/ssl/state.js';
	import Badge from './Badge.svelte';
	import ErrorCallout from './ErrorCallout.svelte';
	import Skeleton from './Skeleton.svelte';
	import { date } from './format.js';
	import { card } from './ui.js';

	type Props = { slug: string; targetId: string };
	let { slug, targetId }: Props = $props();
	const res = poll(
		(signal) => api.get<SSLTarget>(ws(slug, `/ssl/${targetId}`), { signal }),
		60_000
	);
	$effect(() => res.start());
</script>

<section class="{card} p-5">
	<div class="mb-3 flex items-center gap-2">
		<ShieldCheck class="size-4 text-text-muted" />
		<h2 class="text-[15px] font-semibold">{t('sites.ssl.title')}</h2>
		<a href={ws(slug, '/ssl')} class="ml-auto text-[13px] text-link hover:underline">
			{t('sites.ssl.all')}
		</a>
	</div>
	{#if res.error && !res.data}
		<ErrorCallout error={res.error} onretry={res.refresh} />
	{:else if !res.data}
		<Skeleton class="h-16" />
	{:else}
		{@const x = res.data}
		<dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-[13px]">
			<dt class="text-text-tertiary">{t('ssl.col.state')}</dt>
			<dd><Badge tone={stateTone[x.state]} dot>{t(`ssl.state.${x.state}`)}</Badge></dd>
			<dt class="text-text-tertiary">{t('ssl.col.days_left')}</dt>
			<dd><DaysLeft target={x} /></dd>
			<dt class="text-text-tertiary">{t('ssl.col.valid_to')}</dt>
			<dd>{x.not_after_ms ? date(x.not_after_ms) : '—'}</dd>
			<dt class="text-text-tertiary">{t('ssl.col.issuer')}</dt>
			<dd class="truncate">{x.issuer ?? '—'}</dd>
		</dl>
		{#if x.error}<p class="mt-2 font-mono text-xs text-danger">{x.error}</p>{/if}
	{/if}
</section>
