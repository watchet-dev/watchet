<script lang="ts">
	// "Start now": a window that begins at once and lasts the picked number of minutes (S20-RUN-3).
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/http.js';
	import type { WindowObject } from '#lib/api/types/maintenance.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import NumberInput from '#lib/components/common/NumberInput.svelte';
	import Sheet from '#lib/components/common/Sheet.svelte';
	import { requestIds } from '#lib/components/common/requestIds.js';
	import { changed } from '#lib/components/common/unsaved.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage, fieldErrors, fieldMessage } from '#lib/utils/errors.js';
	import PublicTextField from './PublicTextField.svelte';
	import ScopeField from './ScopeField.svelte';
	import { maintenanceActions } from './api.js';
	import { START_MINUTES } from './form.js';
	import { lengthText } from './format.js';

	type Props = { open: boolean; slug: string; onstarted: () => void };
	let { open = $bindable(), slug, onstarted }: Props = $props();

	const blank = () => ({
		name: t('maintenance.form.default_name'),
		minutes: 30 as number | null,
		all: true,
		items: [] as WindowObject[],
		public_text: ''
	});
	let form = $state(blank());
	let initial = $state.raw(blank());
	let errors = $state<Record<string, string>>({});
	let failure = $state<ApiError | null>(null);
	let busy = $state(false);
	let ridOf = requestIds();

	$effect(() => {
		if (!open) return;
		untrack(() => {
			errors = {};
			failure = null;
			ridOf = requestIds();
			form = blank();
			initial = $state.snapshot(form);
		});
	});

	function check(): Record<string, string> {
		const out: Record<string, string> = {};
		const m = form.minutes;
		if (!form.name.trim()) out.name = 'required';
		if (m == null || !Number.isInteger(m) || m < 1 || m > 10080) out.duration_min = 'out_of_range';
		if (!form.all && !form.items.length) out.items = 'required';
		return Object.fromEntries(
			Object.entries(out).map(([k, code]) => [k, fieldMessage(code, '', 'maintenance')])
		);
	}

	async function handleSubmit(ev: SubmitEvent) {
		ev.preventDefault();
		if (busy) return;
		errors = check();
		if (Object.keys(errors).length) return;
		busy = true;
		failure = null;
		try {
			const draft = {
				name: form.name.trim(),
				duration_min: form.minutes ?? 0,
				all: form.all,
				items: form.all ? [] : form.items.map(({ type, id }) => ({ type, id })),
				public_text: form.public_text.trim()
			};
			await maintenanceActions(slug).start(draft, ridOf(draft));
			open = false;
			onstarted();
		} catch (e) {
			if (!(e instanceof ApiError)) throw e;
			if (e.code === 'validation') errors = fieldErrors(e, 'maintenance');
			else failure = e;
		} finally {
			busy = false;
		}
	}
</script>

<Sheet
	bind:open
	title={t('maintenance.form.start_title')}
	description={t('maintenance.subtitle')}
	dirty={changed(initial, form)}
	{busy}
>
	<form id="mw-start-form" class="flex flex-col gap-4" onsubmit={handleSubmit} novalidate>
		{#if failure}<Callout tone="danger">{errorMessage(failure, 'maintenance')}</Callout>{/if}
		<Field label={t('maintenance.form.name')} id="mws-name" error={errors.name}>
			<Input id="mws-name" maxlength={80} aria-invalid={!!errors.name} bind:value={form.name} />
		</Field>
		<Field label={t('maintenance.form.length')} id="mws-minutes" error={errors.duration_min}>
			<div class="flex flex-wrap items-center gap-2">
				<NumberInput
					id="mws-minutes"
					min={1}
					max={10080}
					unit={t('maintenance.form.minutes')}
					aria-invalid={!!errors.duration_min}
					bind:value={form.minutes}
				/>
				{#each START_MINUTES as m (m)}
					<Button
						type="button"
						size="sm"
						variant={form.minutes === m ? 'default' : 'outline'}
						onclick={() => (form.minutes = m)}
					>
						{lengthText(m)}
					</Button>
				{/each}
			</div>
		</Field>
		<ScopeField {slug} bind:all={form.all} bind:items={form.items} error={errors.items} />
		<PublicTextField id="mws-public" error={errors.public_text} bind:value={form.public_text} />
	</form>
	{#snippet footer(close)}
		<Button variant="ghost" onclick={close}>{t('common.cancel')}</Button>
		<Button type="submit" form="mw-start-form" disabled={busy}>{t('maintenance.start')}</Button>
	{/snippet}
</Sheet>
