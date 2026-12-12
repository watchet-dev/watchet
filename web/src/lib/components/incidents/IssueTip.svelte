<script lang="ts">
	// The reason of an error-tracking incident with the issue itself on hover: its title and culprit,
	// loaded once when the tip first opens. Without access to errors the tip shows the reason only.
	import type { Snippet } from 'svelte';
	import { api, ws } from '#lib/api/http.js';
	import type { Issue } from '#lib/api/types/errors.js';
	import Tip from '#lib/components/common/Tip.svelte';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';

	type Props = { slug: string; issueId: string; reason: string; class?: string; children: Snippet };
	let { slug, issueId, reason, class: cls, children }: Props = $props();

	let issue = $state<Issue | null>(null);
	let failed = $state(false);
	let started = false;

	async function handleOpen() {
		if (started) return;
		started = true;
		try {
			issue = await api.get<Issue>(ws(slug, `/errors/issues/${encodeURIComponent(issueId)}`));
		} catch {
			// No errors access or the issue is gone: the tip keeps the reason text.
			failed = true;
		}
	}
</script>

{#snippet body()}
	{#if issue}
		<div class="font-mono break-words">{issue.title}</div>
		{#if issue.culprit}<div class="mt-0.5 break-words text-text-tertiary">{issue.culprit}</div>{/if}
	{:else if failed}{reason}
	{:else}<Skeleton class="my-1 h-3 w-48" />{/if}
{/snippet}

<Tip content={body} class={cls} contentClass="max-w-[26rem]" onopen={handleOpen}>
	{@render children()}
</Tip>
