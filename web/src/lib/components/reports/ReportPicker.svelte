<script lang="ts">
	// The sites and the days of the shown report.
	import Globe from '@lucide/svelte/icons/globe';
	import Segmented from '#lib/components/common/Segmented.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Popover from '#lib/components/ui/popover/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { ScopeForm } from './form.js';
	import { nameOf, type ReportOptions } from './options.svelte.js';
	import { daysOf, presetOf, PRESETS, validDays, type Days } from './period.js';
	import ScopeFields from './ScopeFields.svelte';

	type Props = { scope: ScopeForm; days: Days; now: string; options: ReportOptions };
	let { scope = $bindable(), days = $bindable(), now, options }: Props = $props();

	let custom = $state(false);
	const preset = $derived(custom ? 'custom' : presetOf(days, now));
	function handlePreset(v: string) {
		const p = PRESETS.find((x) => x === v) ?? 'custom';
		custom = p === 'custom';
		if (p !== 'custom') days = daysOf(p, now);
	}
	const label = $derived(
		scope.scope === 'group' && scope.group_id
			? nameOf(options.groups, scope.group_id)
			: scope.scope === 'chosen'
				? t('reports.scope.count', { n: scope.site_ids.length })
				: t('reports.scope.all')
	);
</script>

<div class="flex flex-wrap items-center gap-3">
	<Popover.Root>
		<Popover.Trigger>
			{#snippet child({ props })}
				<Button {...props} variant="outline" disabled={!options.ready} class="max-w-60">
					<Globe /><span class="truncate">{label}</span>
				</Button>
			{/snippet}
		</Popover.Trigger>
		<Popover.Content align="start" class="flex w-96 max-w-[calc(100vw-2rem)] flex-col gap-4 p-4">
			<ScopeFields id="rp" bind:value={scope} {options} />
		</Popover.Content>
	</Popover.Root>
	<div class="max-w-full overflow-x-auto">
		<Segmented
			label={t('reports.days')}
			items={PRESETS.map((p) => ({ id: p, label: t(`reports.days.${p}`) }))}
			bind:value={() => preset, handlePreset}
		/>
	</div>
	{#if preset === 'custom'}
		<div class="flex items-center gap-2 text-sm text-text-tertiary">
			<Input
				type="date"
				class="w-40"
				aria-label={t('reports.from')}
				aria-invalid={!validDays(days)}
				bind:value={days.from}
			/>
			–
			<Input
				type="date"
				class="w-40"
				aria-label={t('reports.to')}
				aria-invalid={!validDays(days)}
				bind:value={days.to}
			/>
		</div>
	{/if}
</div>
{#if !validDays(days)}<p class="text-xs text-danger">{t('reports.days.invalid')}</p>{/if}
