<script lang="ts">
	// One settings input with its label, unit, range help and lock state (URL set on the server).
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
	};
	let { def, value = $bindable(), error, settings }: Props = $props();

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
</script>

<Field id={fid} label={t(`admin.set.f.${def.key}`)} {help} {error} optional={def.optional}>
	<div class="flex items-center gap-2">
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
			class={def.kind === 'number' ? 'w-28' : ''}
		/>
		{#if def.unit}
			<span class="text-[0.8125rem] text-text-tertiary">{t(`admin.set.unit.${def.unit}`)}</span>
		{/if}
	</div>
</Field>
