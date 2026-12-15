<script lang="ts">
	// Mute a monitored object for a while (a site, a server, an errors project): its incidents are
	// recorded but not notified until `muted_until_ms`. The parent sends the PATCH.
	import Bell from '@lucide/svelte/icons/bell';
	import BellOff from '@lucide/svelte/icons/bell-off';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { isMuted } from './mute.js';

	type Props = {
		mutedUntil: number | null;
		disabled: boolean;
		onmute: (until: number | null) => void;
	};
	let { mutedUntil, disabled, onmute }: Props = $props();
	const H = 3_600_000;
	const OPTIONS = [
		{ key: '1h', ms: H },
		{ key: '8h', ms: 8 * H },
		{ key: '24h', ms: 24 * H },
		{ key: '7d', ms: 7 * 24 * H },
		// The hub accepts at most 365 days ahead (S2-VAL-6); an hour less leaves room for a client
		// clock that runs ahead of the hub's.
		{ key: '1y', ms: 365 * 24 * H - H }
	];
	const muted = $derived(isMuted(mutedUntil));
</script>

<DropdownMenu.Root>
	<DropdownMenu.Trigger {disabled}>
		{#snippet child({ props })}
			<Button {...props} variant="outline">
				{#if muted}<BellOff />{t('common.mute.muted')}{:else}<Bell />{t('common.mute.mute')}{/if}
			</Button>
		{/snippet}
	</DropdownMenu.Trigger>
	<DropdownMenu.Content align="end" class="min-w-44">
		{#each OPTIONS as o (o.key)}
			<DropdownMenu.Item onSelect={() => onmute(Date.now() + o.ms)}>
				{t(`common.mute.for_${o.key}`)}
			</DropdownMenu.Item>
		{/each}
		{#if muted}
			<DropdownMenu.Separator />
			<DropdownMenu.Item onSelect={() => onmute(null)}>{t('common.mute.unmute')}</DropdownMenu.Item>
		{/if}
	</DropdownMenu.Content>
</DropdownMenu.Root>
