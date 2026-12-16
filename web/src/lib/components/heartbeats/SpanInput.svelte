<script lang="ts">
	// A span of time as a number and a unit (minutes, hours, days): the period and the grace.
	import NumberInput from '#lib/components/common/NumberInput.svelte';
	import * as Select from '#lib/components/ui/select/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { UNITS, type Unit } from './format.js';

	type Props = { id: string; value: number | null; unit: Unit; invalid: boolean };
	let { id, value = $bindable(), unit = $bindable(), invalid }: Props = $props();
</script>

<div class="grid grid-cols-[1fr_8rem] gap-2">
	<NumberInput {id} aria-invalid={invalid} min={1} step="any" bind:value />
	<Select.Root
		type="single"
		bind:value={
			() => unit,
			(v) => {
				const u = UNITS.find((x) => x === v);
				if (u) unit = u;
			}
		}
	>
		<Select.Trigger class="w-full" aria-label={t('heartbeats.form.unit')}>
			{t(`heartbeats.form.unit_${unit}`)}
		</Select.Trigger>
		<Select.Content>
			{#each UNITS as u (u)}<Select.Item value={u} label={t(`heartbeats.form.unit_${u}`)} />{/each}
		</Select.Content>
	</Select.Root>
</div>
