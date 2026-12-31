<script lang="ts">
	// The custom window of the server charts: two local times in a popover, checked against the
	// hub's limits (S3-API-4) before they apply.
	import CalendarRange from '@lucide/svelte/icons/calendar-range';
	import Field from '#lib/components/common/Field.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Popover from '#lib/components/ui/popover/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatDateTime, toLocalInput, zoneName } from '#lib/utils/time.js';
	import { parseCustom, type CustomError } from './range.js';

	type Props = {
		active: boolean;
		from: number;
		to: number;
		onapply: (from: number, to: number) => void;
	};
	let { active, from, to, onapply }: Props = $props();

	let open = $state(false);
	let fromText = $state('');
	let toText = $state('');
	let error = $state<CustomError | null>(null);
	// A live range moves on while the popover is open.
	let shown = { from: 0, to: 0 };

	function handleOpen(next: boolean) {
		open = next;
		if (!next) return;
		shown = { from, to };
		fromText = toLocalInput(from);
		toText = toLocalInput(to);
		error = null;
	}
	function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		const r = parseCustom(fromText, toText, shown);
		if ('error' in r) {
			error = r.error;
			return;
		}
		open = false;
		onapply(r.from, r.to);
	}
</script>

<Popover.Root bind:open={() => open, handleOpen}>
	<Popover.Trigger>
		{#snippet child({ props })}
			<Button {...props} variant={active ? 'secondary' : 'outline'} size="sm" class="tabular-nums">
				<CalendarRange />
				{active ? `${formatDateTime(from)} – ${formatDateTime(to)}` : t('servers.range.custom')}
			</Button>
		{/snippet}
	</Popover.Trigger>
	<Popover.Content align="end" class="w-80">
		<form class="space-y-3" onsubmit={handleSubmit}>
			<Field label={t('servers.range.from')}>
				{#snippet children(id)}
					<Input {id} type="datetime-local" bind:value={fromText} aria-invalid={!!error} />
				{/snippet}
			</Field>
			<Field
				label={t('servers.range.to')}
				help={t('common.zone.yours', { zone: zoneName() })}
				error={error ? t(`servers.range.error.${error}`) : undefined}
			>
				{#snippet children(id)}
					<Input {id} type="datetime-local" bind:value={toText} aria-invalid={!!error} />
				{/snippet}
			</Field>
			<div class="flex justify-end">
				<Button type="submit" size="sm">{t('servers.range.apply')}</Button>
			</div>
		</form>
	</Popover.Content>
</Popover.Root>
