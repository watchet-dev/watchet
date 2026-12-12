<script lang="ts">
	// First-run checklist while the workspace watches nothing yet (Stage 1 A.9 registry, inlined for now).
	import CircleCheck from '@lucide/svelte/icons/circle-check';
	import Circle from '@lucide/svelte/icons/circle';
	import { ws } from '#lib/api/http.js';
	import type { Summary } from '#lib/api/types/overview.js';
	import { t } from '#lib/i18n/index.svelte.js';

	type Props = { summary: Summary; hasChannel: boolean; slug: string; canWrite: boolean };
	let { summary, hasChannel, slug, canWrite }: Props = $props();

	const items = $derived(
		[
			{ key: 'channel', done: hasChannel, href: ws(slug, '/notifications'), show: true },
			{
				key: 'site',
				done: !!summary.sites?.total,
				href: ws(slug, '/sites'),
				show: !!summary.sites
			},
			{
				key: 'server',
				done: !!summary.servers?.total,
				href: ws(slug, '/servers'),
				show: !!summary.servers
			}
		].filter((i) => i.show)
	);
</script>

<section class="rounded-xl border border-border-subtle bg-surface p-6">
	<h2 class="text-base leading-6 font-semibold tracking-[-0.01em]">{t('overview.start.title')}</h2>
	<p class="mt-1 text-[0.8125rem] leading-5 text-text-secondary">
		{canWrite ? t('overview.start.text') : t('overview.start.observer')}
	</p>
	<ul class="mt-4 space-y-1">
		{#each items as i (i.key)}
			<li>
				<a
					href={i.href}
					class="flex items-center gap-3 rounded-md px-2 py-2 text-sm hover:bg-fill-hover"
				>
					{#if i.done}
						<CircleCheck class="size-4 text-success" />
					{:else}
						<Circle class="size-4 text-text-muted" />
					{/if}
					<span class={i.done ? 'text-text-tertiary line-through' : ''}>
						{t(`overview.start.${i.key}`)}
					</span>
				</a>
			</li>
		{/each}
	</ul>
</section>
