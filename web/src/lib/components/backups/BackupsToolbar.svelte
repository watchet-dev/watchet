<script lang="ts">
	// Filter row of /backups: status segments with counts and the server (S5-VAL-2).
	import type { JobFilter } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import SelectInput from '#lib/components/common/SelectInput.svelte';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import { JOB_FILTERS, isJobFilter } from './filters.js';

	type Props = {
		status: JobFilter;
		server: string;
		servers: { id: string; name: string }[];
		counts: Record<JobFilter, number>;
		onChange: (status: JobFilter, server: string) => void;
	};
	let { status, server, servers, counts, onChange }: Props = $props();

	const options = $derived([
		{ value: '', label: t('backups.filter.all_servers') },
		...servers.map((s) => ({ value: s.id, label: s.name }))
	]);
</script>

<div class="mb-4 flex flex-wrap items-center gap-3">
	<ToggleGroup.Root
		type="single"
		variant="outline"
		size="sm"
		aria-label={t('backups.filter.status')}
		bind:value={
			() => status,
			(v) => {
				if (isJobFilter(v)) onChange(v, server);
			}
		}
	>
		{#each JOB_FILTERS as f (f)}
			{#if f === 'all' || counts[f] > 0 || status === f}
				<ToggleGroup.Item value={f}>
					{t(`backups.filter.${f}`)}
					<i class="font-mono text-[0.6875rem] font-medium text-text-muted not-italic">
						{counts[f]}
					</i>
				</ToggleGroup.Item>
			{/if}
		{/each}
	</ToggleGroup.Root>
	{#if servers.length > 1 || server}
		<SelectInput
			class="ml-auto w-56"
			aria-label={t('backups.filter.server')}
			value={server}
			{options}
			onchange={(v: string) => onChange(status, v)}
		/>
	{/if}
</div>
