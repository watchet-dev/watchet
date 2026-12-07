<script lang="ts">
	// Issue actions (spec 4.11): Copy link, Ignore ▾ [forever / 1 h / 24 h / next 100 events],
	// Resolve ▾ [in next release], Unresolve when not open, Delete.
	import Check from '@lucide/svelte/icons/check';
	import ChevronDown from '@lucide/svelte/icons/chevron-down';
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { page } from '$app/state';
	import type { Issue, IssuePatch } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import CopyButton from '#lib/components/common/CopyButton.svelte';
	import { errorMessage } from '#lib/utils/errors.js';
	import { IGNORE_OPTIONS } from './logic.js';
	import Modal from '#lib/components/common/Modal.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { buttonVariants } from '#lib/components/ui/button/index.js';
	import { cn } from '#lib/utils.js';

	type Props = {
		issue: Issue;
		canWrite: boolean;
		onpatch: (b: IssuePatch) => Promise<void>;
		ondelete: () => Promise<void>;
	};
	let { issue, canWrite, onpatch, ondelete }: Props = $props();

	let busy = $state(false);
	let error = $state('');
	let deleting = $state(false);

	async function run(fn: () => Promise<void>) {
		busy = true;
		error = '';
		try {
			await fn();
		} catch (e) {
			error = errorMessage(e, 'errors');
		} finally {
			busy = false;
		}
	}
</script>

<div class="flex flex-col items-end gap-1.5">
	<div class="flex items-center gap-2">
		<CopyButton text={page.url.href} label={t('errors.action.link')} />
		{#if canWrite}
			{#if issue.status !== 'unresolved'}
				<Button
					variant="outline"
					disabled={busy}
					onclick={() => run(() => onpatch({ status: 'unresolved' }))}
				>
					{t('errors.action.unresolve')}
				</Button>
			{/if}
			{#if issue.status !== 'ignored'}
				<DropdownMenu.Root>
					<DropdownMenu.Trigger
						class={buttonVariants({ variant: 'outline', size: 'default' })}
						disabled={busy}
					>
						{t('errors.action.ignore')}<ChevronDown class="size-3.5 text-text-tertiary" />
					</DropdownMenu.Trigger>
					<DropdownMenu.Content align="end" sideOffset={4}>
						{#each IGNORE_OPTIONS as o (o.key)}
							<DropdownMenu.Item
								onSelect={() => run(() => onpatch({ status: 'ignored', ...o.body }))}
							>
								{t(`errors.ignore.${o.key}`)}
							</DropdownMenu.Item>
						{/each}
					</DropdownMenu.Content>
				</DropdownMenu.Root>
			{/if}
			{#if issue.status !== 'resolved'}
				<div class="flex">
					<Button
						variant="success"
						class="rounded-r-none"
						disabled={busy}
						onclick={() => run(() => onpatch({ status: 'resolved' }))}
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
						<DropdownMenu.Content align="end" sideOffset={4}>
							<DropdownMenu.Item
								disabled={!issue.last_release}
								onSelect={() => run(() => onpatch({ status: 'resolved', in_next_release: true }))}
							>
								{issue.last_release
									? t('errors.action.resolve_next', { release: issue.last_release })
									: t('errors.action.resolve_next_none')}
							</DropdownMenu.Item>
						</DropdownMenu.Content>
					</DropdownMenu.Root>
				</div>
			{/if}
			<Button
				variant="ghost"
				size="icon"
				aria-label={t('errors.action.delete')}
				title={t('errors.action.delete')}
				onclick={() => (deleting = true)}
			>
				<Trash2 class="size-4" />
			</Button>
		{/if}
	</div>
	{#if error}<p class="text-sm text-danger">{error}</p>{/if}
</div>

<Modal
	bind:open={deleting}
	title={t('errors.issue_delete.title')}
	description={t('errors.issue_delete.text')}
>
	<p class="text-sm">{issue.title}</p>
	{#snippet footer()}
		<Button variant="outline" onclick={() => (deleting = false)}>
			{t('common.cancel')}
		</Button>
		<Button variant="destructive" disabled={busy} onclick={() => run(ondelete)}>
			{t('errors.action.delete')}
		</Button>
	{/snippet}
</Modal>
