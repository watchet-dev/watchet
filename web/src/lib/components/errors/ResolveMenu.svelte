<script lang="ts">
	// Resolve ▾ [in next release] on an open or ignored issue. On a resolved issue a menu switches
	// between "resolved now" and "resolved in the next release"; no unresolve is needed first.
	import Check from '@lucide/svelte/icons/check';
	import ChevronDown from '@lucide/svelte/icons/chevron-down';
	import type { Issue, IssuePatch } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { Button, buttonVariants } from '#lib/components/ui/button/index.js';
	import { cn } from '#lib/utils.js';

	type Props = { issue: Issue; busy: boolean; onresolve: (b: IssuePatch) => void };
	let { issue, busy, onresolve }: Props = $props();

	const resolved = $derived(issue.status === 'resolved');
	const nextRelease = $derived(resolved && issue.resolved_in_release != null);
</script>

{#snippet items()}
	{#if resolved}
		<DropdownMenu.Item onSelect={() => onresolve({ status: 'resolved' })}>
			<span class="flex-1">{t('errors.action.resolve_now')}</span>
			{#if !nextRelease}<Check class="size-4 text-brand-blue" />{/if}
		</DropdownMenu.Item>
	{/if}
	<DropdownMenu.Item
		disabled={!issue.last_release}
		onSelect={() => onresolve({ status: 'resolved', in_next_release: true })}
	>
		<span class="flex-1">
			{issue.last_release
				? t('errors.action.resolve_next', { release: issue.last_release })
				: t('errors.action.resolve_next_none')}
		</span>
		{#if nextRelease}<Check class="size-4 text-brand-blue" />{/if}
	</DropdownMenu.Item>
{/snippet}

{#if resolved}
	<DropdownMenu.Root>
		<DropdownMenu.Trigger
			class={buttonVariants({ variant: 'outline', size: 'default' })}
			disabled={busy}
		>
			{t('errors.action.resolve_change')}<ChevronDown class="size-3.5 text-text-tertiary" />
		</DropdownMenu.Trigger>
		<DropdownMenu.Content align="end" sideOffset={4}>{@render items()}</DropdownMenu.Content>
	</DropdownMenu.Root>
{:else}
	<div class="flex">
		<Button
			variant="success"
			class="rounded-r-none"
			disabled={busy}
			onclick={() => onresolve({ status: 'resolved' })}
		>
			<Check class="size-4" />{t('errors.action.resolve')}
		</Button>
		<DropdownMenu.Root>
			<DropdownMenu.Trigger
				class={cn(
					buttonVariants({ variant: 'success', size: 'default' }),
					'-ml-px w-8 rounded-l-none px-0'
				)}
				disabled={busy}
				aria-label={t('errors.action.resolve_more')}
			>
				<ChevronDown class="size-3.5" />
			</DropdownMenu.Trigger>
			<DropdownMenu.Content align="end" sideOffset={4}>{@render items()}</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/if}
