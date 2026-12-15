<script lang="ts">
	// Filter row of the server list: text (name, hostname, tag), needs attention, CPU trend window.
	import Search from '@lucide/svelte/icons/search';
	import SelectInput from '#lib/components/common/SelectInput.svelte';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { SPARK_WINDOWS, type SparkWindow } from './metrics.js';

	type Props = {
		q: string;
		onlyAttention: boolean;
		minutes: SparkWindow;
		total: number;
		flagged: number;
	};
	let {
		q = $bindable(),
		onlyAttention = $bindable(),
		minutes = $bindable(),
		total,
		flagged
	}: Props = $props();

	const windows = $derived(
		Object.entries(SPARK_WINDOWS).map(([m, w]) => ({
			value: m,
			label: t('servers.spark.window', { w: t(`servers.range.${w}`) })
		}))
	);
	const isWindow = (v: number): v is SparkWindow => v in SPARK_WINDOWS;
</script>

<div class="flex items-center gap-3">
	<div class="relative w-60">
		<Search class="absolute top-2 left-2.5 size-4 text-text-muted" />
		<Input
			class="pl-8"
			bind:value={q}
			placeholder={t('servers.filter')}
			aria-label={t('servers.filter')}
		/>
	</div>
	<ToggleGroup.Root
		type="single"
		variant="outline"
		size="sm"
		bind:value={
			() => (onlyAttention ? 'attention' : 'all'),
			(v) => {
				if (v) onlyAttention = v === 'attention';
			}
		}
	>
		<ToggleGroup.Item value="all">
			{t('servers.seg.all')}<span class="text-text-tertiary tabular-nums">{total}</span>
		</ToggleGroup.Item>
		<ToggleGroup.Item value="attention">
			{t('servers.seg.attention')}<span
				class="tabular-nums {flagged ? 'text-warning' : 'text-text-tertiary'}"
			>
				{flagged}
			</span>
		</ToggleGroup.Item>
	</ToggleGroup.Root>
	<SelectInput
		class="w-40"
		aria-label={t('servers.spark.label')}
		options={windows}
		bind:value={
			() => String(minutes),
			(v) => {
				const m = Number(v);
				if (isWindow(m)) minutes = m;
			}
		}
	/>
	<span class="ml-auto text-[0.8125rem] text-text-tertiary">{t('servers.sorted')}</span>
</div>
