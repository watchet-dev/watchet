<script lang="ts">
	// Filter row of /ssl: search by host or site, state segments with counts (as on /sites).
	import Search from '@lucide/svelte/icons/search';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { SSL_FILTERS, isSslFilter, type SslFilter } from './list.js';

	type Props = { q: string; filter: SslFilter; counts: Record<SslFilter, number> };
	let { q = $bindable(), filter = $bindable(), counts }: Props = $props();
</script>

<div class="flex items-center gap-3">
	<div class="relative w-60">
		<Search
			class="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-text-muted"
		/>
		<Input
			class="pl-8"
			type="search"
			placeholder={t('ssl.filter.search')}
			aria-label={t('ssl.filter.search')}
			bind:value={q}
		/>
	</div>
	<ToggleGroup.Root
		type="single"
		variant="outline"
		size="sm"
		aria-label={t('ssl.filter.state')}
		bind:value={
			() => filter,
			(v) => {
				if (isSslFilter(v)) filter = v;
			}
		}
	>
		{#each SSL_FILTERS as f (f)}
			{#if f === 'all' || counts[f] > 0 || filter === f}
				<ToggleGroup.Item value={f}>
					{f === 'all' ? t('ssl.filter.all') : t(`ssl.state.${f}`)}
					<i class="font-mono text-[0.6875rem] font-medium text-text-muted not-italic">
						{counts[f]}
					</i>
				</ToggleGroup.Item>
			{/if}
		{/each}
	</ToggleGroup.Root>
</div>
