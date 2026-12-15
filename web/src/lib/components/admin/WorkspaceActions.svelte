<script lang="ts">
	// The row menu of the admin workspace list: rename, limits, owner, the emergency ownership invite,
	// and the status transitions.
	import Ellipsis from '@lucide/svelte/icons/ellipsis';
	import type { Workspace } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { buttonVariants } from '#lib/components/ui/button/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { canRestore, transitions, type Transition } from './status.js';

	type Props = {
		w: Workspace;
		onrename: (w: Workspace) => void;
		onlimits: (w: Workspace) => void;
		ontransition: (w: Workspace, tr: Transition) => void;
		onowner: (w: Workspace) => void;
		onownership: (w: Workspace) => void;
	};
	let { w, onrename, onlimits, ontransition, onowner, onownership }: Props = $props();

	/** The emergency ownership invite exists only while the owner, if any, is the only member (D-12). */
	const ownerAlone = $derived(
		w.status === 'active' && (w.counts?.members ?? 0) <= (w.owner ? 1 : 0)
	);
</script>

<DropdownMenu.Root>
	<DropdownMenu.Trigger
		class={buttonVariants({ variant: 'ghost', size: 'icon-sm' })}
		aria-label={t('settings.actions')}
	>
		<Ellipsis class="size-4" />
	</DropdownMenu.Trigger>
	<DropdownMenu.Content align="end" sideOffset={4}>
		{#if w.status !== 'deleted'}
			<DropdownMenu.Item onSelect={() => onrename(w)}>
				{t('admin.ws.rename')}
			</DropdownMenu.Item>
			<DropdownMenu.Item onSelect={() => onlimits(w)}>
				{t('admin.ws.limits')}
			</DropdownMenu.Item>
			<DropdownMenu.Item onSelect={() => onowner(w)}>
				{t('admin.ws.owner')}
			</DropdownMenu.Item>
			{#if ownerAlone}
				<DropdownMenu.Item onSelect={() => onownership(w)}>
					{t('admin.ws.ownership_invite')}
				</DropdownMenu.Item>
			{/if}
			<DropdownMenu.Separator />
		{/if}
		{#each transitions(w.status) as tr (tr)}
			<DropdownMenu.Item
				variant={tr === 'delete' ? 'destructive' : 'default'}
				disabled={tr === 'restore' && !canRestore(w)}
				onSelect={() => ontransition(w, tr)}
			>
				{t(`admin.ws.${tr}`)}
			</DropdownMenu.Item>
		{/each}
	</DropdownMenu.Content>
</DropdownMenu.Root>
