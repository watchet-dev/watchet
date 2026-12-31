<script lang="ts">
	// The conditions on the response as rows (S23-UI-1): the part of the response and its name, then the comparison and
	// the value. All must hold.
	import Plus from '@lucide/svelte/icons/plus';
	import X from '@lucide/svelte/icons/x';
	import type { ConditionOp, ConditionSource } from '#lib/api/types/sites.js';
	import SelectInput from '#lib/components/common/SelectInput.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import {
		conditionRow,
		MAX_CONDITIONS,
		needsValue,
		OPS,
		rowError,
		SOURCES,
		withoutRow,
		withSource,
		type ConditionRow
	} from './conditions.js';

	type Props = { rows: ConditionRow[]; head: boolean; errors: Record<string, string> };
	let { rows = $bindable(), head, errors = $bindable() }: Props = $props();

	const sources = $derived(
		SOURCES.map((s) => ({
			value: s,
			label: t(`sites.condition.source.${s}`),
			disabled: head && s !== 'header'
		}))
	);
	const ops = (source: ConditionSource) =>
		OPS[source].map((op) => ({ value: op, label: t(`sites.condition.op.${op}`) }));
	const bad = (i: number, field: string) => !!errors[`conditions.${i}.${field}`];
</script>

<fieldset class="flex min-w-0 flex-col gap-1.5">
	<legend class="mb-1.5 text-[0.8125rem] leading-[1.125rem] font-medium text-text-secondary">
		{t('sites.form.conditions')}
		<span class="font-normal text-text-tertiary">{t('common.optional')}</span>
	</legend>
	{#each rows as row, i (row.id)}
		{@const error =
			rowError(errors, i) ??
			(head && row.source !== 'header' ? t('sites.form.err.head') : undefined)}
		<div
			role="group"
			aria-label={t('sites.condition.row', { n: i + 1 })}
			class="grid grid-cols-[9.5rem_minmax(0,1fr)_2.25rem] gap-2 rounded-lg border border-border-subtle p-2.5"
		>
			<SelectInput
				aria-label={t('sites.condition.part')}
				invalid={bad(i, 'source')}
				options={sources}
				bind:value={
					() => row.source, (v: string) => (rows[i] = withSource(row, v as ConditionSource))
				}
			/>
			{#if row.source === 'body'}
				<span class="self-center text-xs text-text-tertiary">{t('sites.condition.whole')}</span>
			{:else}
				<Input
					class="font-mono"
					maxlength={200}
					autocomplete="off"
					spellcheck={false}
					aria-invalid={bad(i, 'name')}
					aria-label={t(`sites.condition.name.${row.source}`)}
					placeholder={row.source === 'json' ? 'data.items[0].status' : 'Cache-Control'}
					bind:value={row.name}
				/>
			{/if}
			<Button
				variant="ghost"
				size="icon"
				aria-label={t('sites.condition.remove')}
				onclick={() => {
					rows = rows.filter((r) => r.id !== row.id);
					errors = withoutRow(errors, i);
				}}
			>
				<X />
			</Button>
			<SelectInput
				aria-label={t('sites.condition.comparison')}
				invalid={bad(i, 'op')}
				options={ops(row.source)}
				bind:value={() => row.op, (v: string) => (row.op = v as ConditionOp)}
			/>
			{#if needsValue(row.op)}
				<Input
					class="font-mono"
					maxlength={200}
					autocomplete="off"
					aria-invalid={bad(i, 'value')}
					aria-label={t('sites.condition.value')}
					placeholder={t('sites.condition.value')}
					bind:value={row.value}
				/>
			{/if}
			{#if error}<p class="col-span-3 text-xs text-danger">{error}</p>{/if}
		</div>
	{/each}
	<Button
		variant="ghost"
		size="sm"
		class="self-start"
		disabled={rows.length >= MAX_CONDITIONS}
		onclick={() => (rows = [...rows, conditionRow(head ? { source: 'header' } : {})])}
	>
		<Plus />{t('sites.condition.add')}
	</Button>
	{#if errors.conditions}
		<p class="text-xs text-danger">{errors.conditions}</p>
	{:else}
		<p class="text-xs text-text-tertiary">{t('sites.form.conditions_hint')}</p>
	{/if}
</fieldset>
