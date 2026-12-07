<script lang="ts">
	// Row actions of an SSL target: Recheck, then Edit and Delete (standalone only) in a menu.
	import Ellipsis from '@lucide/svelte/icons/ellipsis';
	import Pencil from '@lucide/svelte/icons/pencil';
	import RefreshCw from '@lucide/svelte/icons/refresh-cw';
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import type { SSLTarget } from '#lib/api/types/ssl.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { canDelete, type SslAction } from './state.js';

	type Props = { x: SSLTarget; busy: boolean; onaction: (a: SslAction) => void };
	let { x, busy, onaction }: Props = $props();
</script>

<div class="flex items-center justify-end gap-0.5">
	<Button
		variant="ghost"
		size="icon-sm"
		title={t('ssl.action.recheck')}
		aria-label={t('ssl.action.recheck')}
		disabled={busy || !x.enabled}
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
			<DropdownMenu.Item onSelect={() => onaction('edit')}>
				<Pencil />{t('common.edit')}
			</DropdownMenu.Item>
			{#if canDelete(x)}
				<DropdownMenu.Separator />
				<DropdownMenu.Item variant="destructive" onSelect={() => onaction('delete')}>
					<Trash2 />{t('common.delete')}
				</DropdownMenu.Item>
			{/if}
		</DropdownMenu.Content>
	</DropdownMenu.Root>
</div>
