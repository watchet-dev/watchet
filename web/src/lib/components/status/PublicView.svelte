<script lang="ts">
	// What a visitor of a status page reads, top to bottom: is everything working, what is under maintenance,
	// each object, then the incidents unless the page hides them (S21-INC-3).
	import CircleAlert from '@lucide/svelte/icons/circle-alert';
	import CircleCheck from '@lucide/svelte/icons/circle-check';
	import CircleDashed from '@lucide/svelte/icons/circle-dashed';
	import CirclePause from '@lucide/svelte/icons/circle-pause';
	import Wrench from '@lucide/svelte/icons/wrench';
	import type { PublicPage } from '#lib/api/types/status.js';
	import { card, tones } from '#lib/components/common/styles.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { pageTime, stateTone } from './public.js';
	import PublicBlockRow from './PublicBlockRow.svelte';
	import PublicIncidents from './PublicIncidents.svelte';
	import PublicMaintenance from './PublicMaintenance.svelte';

	type Props = { view: PublicPage };
	let { view: v }: Props = $props();
	const icons = {
		up: CircleCheck,
		degraded: CircleAlert,
		down: CircleAlert,
		maintenance: Wrench,
		paused: CirclePause,
		unknown: CircleDashed
	};
	const Icon = $derived(icons[v.state]);
	const tone = $derived(tones[stateTone[v.state]]);
	const zone = $derived(v.time_zone);
</script>

<header>
	<h1 class="text-2xl leading-8 font-semibold tracking-[-0.02em] break-words">{v.title}</h1>
	{#if v.intro}
		<p class="mt-1.5 text-sm break-words whitespace-pre-line text-text-secondary">{v.intro}</p>
	{/if}
</header>
<section
	class={['flex items-center gap-3 rounded-xl border px-4 py-4 sm:px-5', tone.tint, tone.edge]}
>
	<Icon class={['size-6 shrink-0', tone.text]} aria-hidden="true" />
	<div class="min-w-0">
		<p class="text-lg leading-6 font-semibold">{t(`status.page.overall.${v.state}`)}</p>
		<p class="mt-0.5 text-xs text-text-secondary tabular-nums">
			{t('status.page.updated', { time: pageTime(v.built_ms, zone), zone })}
		</p>
	</div>
</section>
{#if v.maintenance.length}
	<PublicMaintenance items={v.maintenance} now={v.built_ms} {zone} />
{/if}
<section aria-labelledby="sp-services">
	<h2 id="sp-services" class="mb-2.5 text-base font-semibold">{t('status.page.services')}</h2>
	<ul class={card}>
		{#each v.blocks as block, i (i)}
			<PublicBlockRow {block} now={v.built_ms} {zone} />
		{/each}
	</ul>
</section>
{#if v.incidents}
	<PublicIncidents items={v.incidents} {zone} />
{/if}
