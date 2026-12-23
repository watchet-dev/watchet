<script lang="ts">
	// The sites of a report: all, a group, or chosen ones.
	import Field from '#lib/components/common/Field.svelte';
	import Segmented from '#lib/components/common/Segmented.svelte';
	import SelectInput from '#lib/components/common/SelectInput.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import CheckList from './CheckList.svelte';
	import type { ScopeForm } from './form.js';
	import type { ReportOptions } from './options.svelte.js';

	type Props = {
		id: string;
		value: ScopeForm;
		options: ReportOptions;
		errors?: Record<string, string>;
	};
	let { id, value = $bindable(), options, errors = {} }: Props = $props();
	const scopes = ['all', 'group', 'chosen'] as const;
</script>

<Field label={t('reports.scope')}>
	<Segmented
		label={t('reports.scope')}
		items={scopes.map((s) => ({ id: s, label: t(`reports.scope.${s}`) }))}
		bind:value={
			() => value.scope, (v) => (value.scope = scopes.find((s) => s === v) ?? value.scope)
		}
	/>
</Field>
{#if value.scope === 'group'}
	<Field label={t('reports.group')} id="{id}-group" error={errors.group_id}>
		<SelectInput
			id="{id}-group"
			invalid={!!errors.group_id}
			options={[
				{ value: '', label: t('reports.group.pick'), disabled: true },
				...options.groups.map((g) => ({ value: g.id, label: g.name }))
			]}
			bind:value={value.group_id}
		/>
	</Field>
{:else if value.scope === 'chosen'}
	<Field label={t('reports.sites')} error={errors.site_ids}>
		<CheckList
			items={options.sites}
			label={t('reports.sites')}
			empty={t('reports.no_sites')}
			bind:picked={value.site_ids}
		/>
	</Field>
{/if}
