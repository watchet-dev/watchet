<script lang="ts">
	// Window of the server charts and disk history: presets that end now (stage-3 spec §7), a custom
	// span, and the tier to read (S3-API-4).
	import SelectInput from '#lib/components/common/SelectInput.svelte';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import CustomRange from './CustomRange.svelte';
	import { RANGES } from './metrics.js';
	import { bounds, RESOLUTIONS, type View } from './range.js';

	type Props = { view: View };
	let { view = $bindable() }: Props = $props();

	const shown = $derived(bounds(view, Date.now()));

	function handleCustom(from: number, to: number) {
		view = { ...view, range: 'custom', from, to };
	}
</script>

<div class="flex items-center justify-end gap-2">
	<ToggleGroup.Root
		type="single"
		variant="outline"
		size="sm"
		bind:value={
			() => (view.range === 'custom' ? '' : view.range),
			(v) => {
				const r = RANGES.find((x) => x === v);
				if (r) view = { ...view, range: r };
			}
		}
	>
		{#each RANGES as r (r)}
			<ToggleGroup.Item value={r} class="tabular-nums">{t(`servers.range.${r}`)}</ToggleGroup.Item>
		{/each}
	</ToggleGroup.Root>
	<CustomRange
		active={view.range === 'custom'}
		from={shown.from}
		to={shown.to}
		onapply={handleCustom}
	/>
	<SelectInput
		class="w-36"
		aria-label={t('servers.res.label')}
		bind:value={
			() => view.res,
			(v) => {
				const r = RESOLUTIONS.find((x) => x === v);
				if (r) view = { ...view, res: r };
			}
		}
		options={RESOLUTIONS.map((r) => ({ value: r, label: t(`servers.res.${r}`) }))}
	/>
</div>
