<script lang="ts">
	// Ignore ▾ (spec 4.11): forever / 1 h / 24 h / next 100 events, and a custom time and count. On an
	// ignored issue the same menu replaces its conditions; no unresolve is needed first.
	import ChevronDown from '@lucide/svelte/icons/chevron-down';
	import type { IssuePatch } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { buttonVariants } from '#lib/components/ui/button/index.js';
	import IgnoreDialog from './IgnoreDialog.svelte';
	import { IGNORE_OPTIONS } from './logic.js';

	type Props = { ignored: boolean; busy: boolean; onignore: (b: IssuePatch) => void };
	let { ignored, busy, onignore }: Props = $props();

	let custom = $state(false);
</script>

<DropdownMenu.Root>
	<DropdownMenu.Trigger
		class={buttonVariants({ variant: 'outline', size: 'default' })}
		disabled={busy}
	>
		{t(ignored ? 'errors.action.ignore_change' : 'errors.action.ignore')}
		<ChevronDown class="size-3.5 text-text-tertiary" />
	</DropdownMenu.Trigger>
	<DropdownMenu.Content align="end" sideOffset={4}>
		{#each IGNORE_OPTIONS as o (o.key)}
			<DropdownMenu.Item onSelect={() => onignore({ status: 'ignored', ...o.body })}>
				{t(`errors.ignore.${o.key}`)}
			</DropdownMenu.Item>
		{/each}
		<DropdownMenu.Separator />
		<DropdownMenu.Item onSelect={() => (custom = true)}>
			{t('errors.ignore.custom')}
		</DropdownMenu.Item>
	</DropdownMenu.Content>
</DropdownMenu.Root>

{#if custom}
	<IgnoreDialog bind:open={custom} onsubmit={onignore} />
{/if}
