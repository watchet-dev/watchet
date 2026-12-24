<script lang="ts">
	// An IANA time zone picked from a searched list (DESIGN.md "Select listbox"). The search starts
	// empty on the picked zone, so changing it needs no clearing.
	import ChevronDown from '@lucide/svelte/icons/chevron-down';
	import * as Command from '#lib/components/ui/command/index.js';
	import * as Popover from '#lib/components/ui/popover/index.js';
	import { selectChevronClass, selectTriggerClass } from '#lib/components/ui/select/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { matchZones, zoneNames } from '#lib/utils/zones.js';

	type Props = { id: string; value: string; invalid?: boolean };
	let { id, value = $bindable(), invalid = false }: Props = $props();

	let open = $state(false);
	let query = $state('');
	/** The option the keyboard is on. */
	let active = $state('');
	const found = $derived(matchZones(zoneNames(value), query));

	function handleOpen(next: boolean) {
		if (next) {
			query = '';
			active = value;
		}
		open = next;
	}
	function handlePick(zone: string) {
		value = zone;
		open = false;
	}
</script>

<Popover.Root bind:open={() => open, handleOpen}>
	<Popover.Trigger
		{id}
		data-size="default"
		class={selectTriggerClass}
		aria-invalid={invalid || undefined}
	>
		<span class={['min-w-0 flex-1 truncate', !value && 'text-text-muted']}>
			{value || t('common.zone.placeholder')}
		</span>
		<ChevronDown class={selectChevronClass} />
	</Popover.Trigger>
	<Popover.Content
		align="start"
		class="w-(--bits-popover-anchor-width) min-w-60 gap-0 overflow-hidden p-0"
	>
		<Command.Root bind:value={active} shouldFilter={false} label={t('common.zone.search')}>
			<Command.Input bind:value={query} maxlength={64} placeholder={t('common.zone.search')} />
			<Command.List>
				{#each found as zone (zone)}
					<Command.Item value={zone} checked={zone === value} onSelect={() => handlePick(zone)}>
						{zone}
					</Command.Item>
				{:else}
					<p class="px-2 py-1.5 text-[0.8125rem] text-text-tertiary">{t('common.zone.none')}</p>
				{/each}
			</Command.List>
		</Command.Root>
	</Popover.Content>
</Popover.Root>
