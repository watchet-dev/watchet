<script lang="ts">
	// Row actions of a site: Check now as an icon button, the rest in a "…" menu.
	import Ellipsis from '@lucide/svelte/icons/ellipsis';
	import Pause from '@lucide/svelte/icons/pause';
	import Pencil from '@lucide/svelte/icons/pencil';
	import Play from '@lucide/svelte/icons/play';
	import RefreshCw from '@lucide/svelte/icons/refresh-cw';
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import type { SiteItem } from '#lib/api/types/sites.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { SiteAction } from './list.js';

	type Props = { site: SiteItem; busy: boolean; onaction: (a: SiteAction) => void };
	let { site, busy, onaction }: Props = $props();
</script>

<div class="flex items-center justify-end gap-0.5">
	<Button
		variant="ghost"
		size="icon-sm"
		title={t('sites.action.check_now')}
		aria-label={t('sites.action.check_now')}
		disabled={busy || site.paused}
		onclick={() => onaction('check')}
	>
		<RefreshCw class={busy ? 'animate-spin' : ''} />
	</Button>
	<DropdownMenu.Root>
		<DropdownMenu.Trigger>
			{#snippet child({ props })}
				<Button {...props} variant="ghost" size="icon-sm" aria-label={t('sites.action.more')}>
					<Ellipsis />
				</Button>
			{/snippet}
		</DropdownMenu.Trigger>
		<DropdownMenu.Content align="end" class="min-w-44">
			{#if site.paused}
				<DropdownMenu.Item onSelect={() => onaction('resume')}>
					<Play />{t('sites.action.resume')}
				</DropdownMenu.Item>
			{:else}
				<DropdownMenu.Item onSelect={() => onaction('pause')}>
					<Pause />{t('sites.action.pause')}
				</DropdownMenu.Item>
			{/if}
			<DropdownMenu.Item onSelect={() => onaction('edit')}>
				<Pencil />{t('common.edit')}
			</DropdownMenu.Item>
			<DropdownMenu.Separator />
			<DropdownMenu.Item variant="destructive" onSelect={() => onaction('delete')}>
				<Trash2 />{t('common.delete')}
			</DropdownMenu.Item>
		</DropdownMenu.Content>
	</DropdownMenu.Root>
</div>
