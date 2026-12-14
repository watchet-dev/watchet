<script lang="ts">
	// One settings input with its label, unit, range help and lock state (URL set on the server).
	// `row`: label and help on the left, a compact input on the right, for lists of short values.
	import type { HubSettings } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import Field from '#lib/components/common/Field.svelte';
	import type { FieldDef } from './settingsFields.js';

	type Props = {
		def: FieldDef;
		value: string | number | null;
		error?: string;
		settings: HubSettings;
		row?: boolean;
	};
	let { def, value = $bindable(), error, settings, row = false }: Props = $props();

	const locked = $derived(
		(def.key === 'public_url' && settings.public_url_locked) ||
			(def.key === 'machine_url' && settings.machine_url_locked)
	);
	const effective = $derived(
		def.key === 'public_url'
			? settings.effective_public_url
			: def.key === 'machine_url'
				? settings.effective_machine_url
				: ''
	);
	const help = $derived.by(() => {
		if (locked) return t('admin.set.locked', { url: effective });
		const parts = [t(`admin.set.h.${def.key}`)];
		if (def.min != null && def.max != null)
			parts.push(t('admin.set.range', { min: def.min, max: def.max }));
		if (effective && effective !== value) parts.push(t('admin.set.effective', { url: effective }));
		return parts.filter(Boolean).join(' ');
	});
	const fid = $derived(`set-${def.key}`);
	// Inside a titled group the row label drops the group's name ("Warning" under "SSL certificates").
	const label = $derived(t(`admin.set.${row && def.group ? 'r' : 'f'}.${def.key}`));
	const width = $derived(
		def.kind === 'number' ? 'w-24 text-right tabular-nums' : def.wide ? 'w-80' : 'w-44'
	);
</script>

{#snippet control(cls: string)}
	<Input
		id={fid}
		bind:value
		type={def.kind === 'number' ? 'number' : 'text'}
		inputmode={def.kind === 'number' ? 'numeric' : undefined}
		min={def.min}
		max={def.max}
		mono={def.mono}
		disabled={locked}
		aria-invalid={error ? 'true' : undefined}
		aria-describedby={error ? `${fid}-error` : undefined}
		class={cls}
	/>
{/snippet}

{#if row}
	<div class="flex items-center justify-between gap-6 px-4 py-3">
		<div class="min-w-0">
			<label for={fid} class="text-sm text-text-primary">
				{label}{#if def.optional}<span class="text-text-tertiary">{t('common.optional')}</span>{/if}
			</label>
			{#if error}
				<p id="{fid}-error" class="mt-0.5 text-xs text-danger">{error}</p>
			{:else if help}
				<p class="mt-0.5 text-xs text-text-tertiary">{help}</p>
			{/if}
		</div>
		<div class="flex shrink-0 items-center gap-2">
			{@render control(width)}
			{#if def.unit}
				<span class="w-10 text-[0.8125rem] text-text-tertiary">
					{t(`admin.set.unit.${def.unit}`)}
				</span>
			{/if}
		</div>
	</div>
{:else}
	<Field id={fid} {label} {help} {error} optional={def.optional}>
		<div class="flex items-center gap-2">
			{@render control(def.kind === 'number' ? 'w-28' : '')}
			{#if def.unit}
				<span class="text-[0.8125rem] text-text-tertiary">{t(`admin.set.unit.${def.unit}`)}</span>
			{/if}
		</div>
	</Field>
{/if}
