<script lang="ts">
	// Send the report the page shows to channels one time, without a schedule (S21-SCH-5).
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/http.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import { requestIds } from '#lib/components/common/requestIds.js';
	import Sheet from '#lib/components/common/Sheet.svelte';
	import { changed } from '#lib/components/common/unsaved.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { i18n, t } from '#lib/i18n/index.svelte.js';
	import { errorMessage, fieldErrors, fieldMessage } from '#lib/utils/errors.js';
	import { reportActions, type ReportQuery } from './api.js';
	import DeliveryFields from './DeliveryFields.svelte';
	import { channelErrors, type Delivery } from './form.js';
	import type { ReportOptions } from './options.svelte.js';

	type Props = {
		open: boolean;
		slug: string;
		query: ReportQuery;
		/** How many sites the shown report has. */
		count: number;
		options: ReportOptions;
		onsent: () => void;
	};
	let { open = $bindable(), slug, query, count, options, onsent }: Props = $props();

	const act = $derived(reportActions(slug));
	const blank = (): Delivery => ({ form: 'full', lang: i18n.lang, channel_ids: [] });
	let form = $state<Delivery>(blank());
	let initial = $state.raw<Delivery>(blank());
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

	async function handleSubmit(ev: SubmitEvent) {
		ev.preventDefault();
		if (busy) return;
		errors = Object.fromEntries(
			Object.entries(channelErrors(form.channel_ids)).map(([k, code]) => [
				k,
				fieldMessage(code, '', 'reports')
			])
		);
		if (Object.keys(errors).length) return;
		busy = true;
		failure = null;
		try {
			const delivery = $state.snapshot(form);
			await act.sendOnce(query, delivery, ridOf([query, delivery]));
			open = false;
			onsent();
		} catch (e) {
			if (!(e instanceof ApiError)) throw e;
			errors = e.code === 'validation' ? fieldErrors(e, 'reports') : {};
			if (!errors.channel_ids) failure = e;
		} finally {
			busy = false;
		}
	}
</script>

<Sheet
	bind:open
	title={t('reports.once.title')}
	description={t('reports.once.text', { from: query.from, to: query.to, n: count })}
	dirty={changed(initial, form)}
	{busy}
>
	<form id="ro-form" class="flex flex-col gap-4" onsubmit={handleSubmit} novalidate>
		{#if failure}<Callout tone="danger">
				{failure.code === 'no_sites'
					? t('reports.once.no_sites')
					: errorMessage(failure, 'reports')}
			</Callout>{/if}
		<DeliveryFields bind:value={form} {options} {errors} />
	</form>
	{#snippet footer(close)}
		<Button variant="ghost" onclick={close}>{t('common.cancel')}</Button>
		<Button type="submit" form="ro-form" disabled={busy}>{t('reports.schedule.send')}</Button>
	{/snippet}
</Sheet>
