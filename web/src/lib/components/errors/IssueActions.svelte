<script lang="ts">
	// Issue actions (spec 4.11): Copy link, Unresolve when not open, Ignore ▾ (presets and custom),
	// Resolve ▾ [in next release], Delete. Ignore and resolve conditions change in place.
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import { page } from '$app/state';
	import type { Issue, IssuePatch } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import CopyButton from '#lib/components/common/CopyButton.svelte';
	import { errorMessage } from '#lib/utils/errors.js';
	import Modal from '#lib/components/common/Modal.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import IgnoreMenu from './IgnoreMenu.svelte';
	import ResolveMenu from './ResolveMenu.svelte';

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
	const handlePatch = (b: IssuePatch) => void run(() => onpatch(b));
</script>

<div class="ml-auto flex max-w-full flex-col items-end gap-1.5">
	<div class="flex flex-wrap items-center justify-end gap-2">
		<CopyButton text={page.url.href} label={t('errors.action.link')} />
		{#if canWrite}
			{#if issue.status !== 'unresolved'}
				<Button
					variant="outline"
					disabled={busy}
					onclick={() => handlePatch({ status: 'unresolved' })}
				>
					{t('errors.action.unresolve')}
				</Button>
			{/if}
			<IgnoreMenu ignored={issue.status === 'ignored'} {busy} onignore={handlePatch} />
			<ResolveMenu {issue} {busy} onresolve={handlePatch} />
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
