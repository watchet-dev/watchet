<script lang="ts">
	// Custom ignore: for a time, for a number of further events, or both (the issue reopens at
	// whichever comes first). Limits are the hub's (S4-VAL-4). On an ignored issue the form opens with what is left of
	// its conditions.
	import { untrack } from 'svelte';
	import type { Issue, IssuePatch } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Modal from '#lib/components/common/Modal.svelte';
	import { changed } from '#lib/components/common/unsaved.js';
	import NumberInput from '#lib/components/common/NumberInput.svelte';
	import Segmented from '#lib/components/common/Segmented.svelte';
	import { label } from '#lib/components/common/styles.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { IGNORE_MAX, ignoreBody, ignoreInput, type IgnoreUnit } from './issueState.js';

	type Props = { open: boolean; issue: Issue; onsubmit: (b: IssuePatch) => void };
	let { open = $bindable(), issue, onsubmit }: Props = $props();

	const initial = untrack(() => ignoreInput(issue, Date.now()));
	const editing = untrack(() => issue.status === 'ignored');
	let duration = $state(initial.duration);
	let unit = $state(initial.unit);
	let count = $state(initial.count);
	const body = $derived(ignoreBody({ duration, unit, count }));
	const dirty = $derived(changed(initial, { duration, unit, count }));
	const UNITS: IgnoreUnit[] = ['h', 'd'];

	function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (!body) return;
		open = false;
		onsubmit(body);
	}
</script>

<Modal
	bind:open
	title={t(editing ? 'errors.action.ignore_change' : 'errors.ignore_custom.title')}
	description={t('errors.ignore_custom.text')}
	{dirty}
>
	<form id="ignore-custom" class="space-y-4" onsubmit={handleSubmit}>
		<div>
			<label class={label} for="ignore-for">{t('errors.ignore_custom.for')}</label>
			<div class="flex items-center gap-2">
				<NumberInput
					id="ignore-for"
					class="w-32"
					min={1}
					max={IGNORE_MAX[unit]}
					bind:value={duration}
				/>
				<Segmented
					items={UNITS.map((u) => ({ id: u, label: t(`errors.ignore_custom.unit.${u}`) }))}
					bind:value={() => unit, (v: string) => (unit = UNITS.find((u) => u === v) ?? unit)}
					label={t('errors.ignore_custom.unit')}
				/>
			</div>
			<p class="mt-1 text-xs text-text-tertiary">
				{t('errors.ignore_custom.for_help', { max: IGNORE_MAX.d })}
			</p>
		</div>
		<div>
			<label class={label} for="ignore-count">{t('errors.ignore_custom.count')}</label>
			<NumberInput
				id="ignore-count"
				class="w-32"
				min={1}
				max={IGNORE_MAX.count}
				unit={t('errors.ignore_custom.count_unit')}
				bind:value={count}
			/>
		</div>
	</form>
	{#snippet footer(close)}
		<Button variant="outline" onclick={close}>{t('common.cancel')}</Button>
		<Button type="submit" form="ignore-custom" disabled={!body}>
			{t(editing ? 'common.save' : 'errors.action.ignore')}
		</Button>
	{/snippet}
</Modal>
