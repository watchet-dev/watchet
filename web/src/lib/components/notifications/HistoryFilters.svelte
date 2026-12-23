<script lang="ts">
	// Filters of the delivery history: channel, event, result, and the incident a link from an
	// incident page set (shown as a chip that clears it).
	import X from '@lucide/svelte/icons/x';
	import type { Channel } from '#lib/api/types/notifications.js';
	import SelectInput from '#lib/components/common/SelectInput.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';

	type Props = {
		channels: Channel[];
		channel: string;
		event: string;
		ok: string;
		incident: string;
		onchange: () => void;
		onclearincident: () => void;
	};
	let {
		channels,
		channel = $bindable(),
		event = $bindable(),
		ok = $bindable(),
		incident,
		onchange,
		onclearincident
	}: Props = $props();

	const events = [
		'opened',
		'escalated',
		'reminder',
		'resolved',
		'point',
		'summary',
		'report',
		'test'
	];
</script>

<div class="mb-4 flex flex-wrap items-center gap-3">
	<SelectInput
		class="w-48"
		bind:value={channel}
		{onchange}
		aria-label={t('notifications.col.channel')}
		options={[
			{ value: '', label: t('notifications.filter.all_channels') },
			...channels.map((c) => ({ value: c.id, label: c.name }))
		]}
	/>
	<SelectInput
		class="w-44"
		bind:value={event}
		{onchange}
		aria-label={t('notifications.col.event')}
		options={[
			{ value: '', label: t('notifications.filter.all_events') },
			...events.map((e) => ({ value: e, label: t(`notifications.event.${e}`) }))
		]}
	/>
	<SelectInput
		class="w-40"
		bind:value={ok}
		{onchange}
		aria-label={t('notifications.col.state')}
		options={[
			{ value: '', label: t('notifications.filter.any_result') },
			{ value: 'true', label: t('notifications.filter.ok') },
			{ value: 'false', label: t('notifications.filter.not_ok') }
		]}
	/>
	{#if incident}
		<Button
			variant="outline"
			title={t('notifications.filter.incident_clear')}
			onclick={onclearincident}
		>
			{t('notifications.filter.incident')}<X class="size-3.5" />
		</Button>
	{/if}
</div>
