<script lang="ts">
	// Mute a site for a while: incidents are recorded but not notified (muted_until_ms).
	import { DropdownMenu } from 'bits-ui';
	import Bell from '@lucide/svelte/icons/bell';
	import BellOff from '@lucide/svelte/icons/bell-off';
	import { t } from '#lib/i18n/index.svelte.js';
	import { btn, menuContent, menuItem } from './ui.js';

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
		{ key: '7d', ms: 7 * 24 * H }
	];
	const muted = $derived(mutedUntil != null && mutedUntil > Date.now());
</script>

<DropdownMenu.Root>
	<DropdownMenu.Trigger class={btn('secondary', 'lg')} {disabled}>
		{#if muted}<BellOff class="size-4" />{t('sites.mute.muted')}{:else}<Bell class="size-4" />{t(
				'sites.mute.mute'
			)}{/if}
	</DropdownMenu.Trigger>
	<DropdownMenu.Portal>
		<DropdownMenu.Content class={menuContent} align="end" sideOffset={4}>
			{#each OPTIONS as o (o.key)}
				<DropdownMenu.Item class={menuItem} onSelect={() => onmute(Date.now() + o.ms)}>
					{t(`sites.mute.for_${o.key}`)}
				</DropdownMenu.Item>
			{/each}
			{#if muted}
				<DropdownMenu.Separator class="my-1 h-px bg-line" />
				<DropdownMenu.Item class={menuItem} onSelect={() => onmute(null)}>
					{t('sites.mute.unmute')}
				</DropdownMenu.Item>
			{/if}
		</DropdownMenu.Content>
	</DropdownMenu.Portal>
</DropdownMenu.Root>
