<script lang="ts">
	// Row actions of a site: Check now as an icon button, the rest in a "…" menu.
	import { DropdownMenu } from 'bits-ui';
	import Ellipsis from '@lucide/svelte/icons/ellipsis';
	import Pause from '@lucide/svelte/icons/pause';
	import Pencil from '@lucide/svelte/icons/pencil';
	import Play from '@lucide/svelte/icons/play';
	import RefreshCw from '@lucide/svelte/icons/refresh-cw';
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import type { SiteItem } from '#lib/api/types/sites.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { SiteAction } from './list.js';
	import { iconBtn, menuContent, menuItem } from './ui.js';

	type Props = { site: SiteItem; busy: boolean; onaction: (a: SiteAction) => void };
	let { site, busy, onaction }: Props = $props();
</script>

<div class="flex items-center justify-end gap-0.5">
	<button
		type="button"
		class={iconBtn('sm')}
		title={t('sites.action.check_now')}
		aria-label={t('sites.action.check_now')}
		disabled={busy || site.paused}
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
				{#if site.paused}
					<DropdownMenu.Item class={menuItem} onSelect={() => onaction('resume')}>
						<Play class="size-4" />{t('sites.action.resume')}
					</DropdownMenu.Item>
				{:else}
					<DropdownMenu.Item class={menuItem} onSelect={() => onaction('pause')}>
						<Pause class="size-4" />{t('sites.action.pause')}
					</DropdownMenu.Item>
				{/if}
				<DropdownMenu.Item class={menuItem} onSelect={() => onaction('edit')}>
					<Pencil class="size-4" />{t('common.edit')}
				</DropdownMenu.Item>
				<DropdownMenu.Separator class="my-1 h-px bg-line" />
				<DropdownMenu.Item
					class="{menuItem} text-danger data-highlighted:text-danger"
					onSelect={() => onaction('delete')}
				>
					<Trash2 class="size-4" />{t('common.delete')}
				</DropdownMenu.Item>
			</DropdownMenu.Content>
		</DropdownMenu.Portal>
	</DropdownMenu.Root>
</div>
