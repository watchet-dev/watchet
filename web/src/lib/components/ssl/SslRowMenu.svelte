<script lang="ts">
	// Row actions of an SSL target: Recheck, then Edit and Delete (standalone only) in a menu.
	import { DropdownMenu } from 'bits-ui';
	import Ellipsis from '@lucide/svelte/icons/ellipsis';
	import Pencil from '@lucide/svelte/icons/pencil';
	import RefreshCw from '@lucide/svelte/icons/refresh-cw';
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import type { SSLTarget } from '#lib/api/types/ssl.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { iconBtn, menuContent, menuItem } from '#lib/components/sites/ui.js';
	import { canDelete, type SslAction } from './state.js';

	type Props = { x: SSLTarget; busy: boolean; onaction: (a: SslAction) => void };
	let { x, busy, onaction }: Props = $props();
</script>

<div class="flex items-center justify-end gap-0.5">
	<button
		type="button"
		class={iconBtn('sm')}
		title={t('ssl.action.recheck')}
		aria-label={t('ssl.action.recheck')}
		disabled={busy || !x.enabled}
		onclick={() => onaction('check')}
	>
		<RefreshCw class="size-3.5 {busy ? 'animate-spin' : ''}" />
	</button>
	<DropdownMenu.Root>
		<DropdownMenu.Trigger class={iconBtn('sm')} aria-label={t('sites.action.more')}>
			<Ellipsis class="size-4" />
		</DropdownMenu.Trigger>
		<DropdownMenu.Portal>
			<DropdownMenu.Content class={menuContent} align="end" sideOffset={4}>
				<DropdownMenu.Item class={menuItem} onSelect={() => onaction('edit')}>
					<Pencil class="size-4" />{t('common.edit')}
				</DropdownMenu.Item>
				{#if canDelete(x)}
					<DropdownMenu.Separator class="my-1 h-px bg-line" />
					<DropdownMenu.Item
						class="{menuItem} text-danger data-highlighted:text-danger"
						onSelect={() => onaction('delete')}
					>
						<Trash2 class="size-4" />{t('common.delete')}
					</DropdownMenu.Item>
				{/if}
			</DropdownMenu.Content>
		</DropdownMenu.Portal>
	</DropdownMenu.Root>
</div>
