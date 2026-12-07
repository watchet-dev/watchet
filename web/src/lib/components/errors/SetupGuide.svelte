<script lang="ts">
	// DSN with copy, SDK snippets per platform and "Send test event" (spec 4.11, "Add project form").
	import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
	import type { Project } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import CodeBlock from './CodeBlock.svelte';
	import CopyButton from './CopyButton.svelte';
	import TestSend from './TestSend.svelte';
	import { SNIPPET_TABS, UNTESTED, snippet, tabFor, type SnippetTab } from './logic.js';

	type Props = { slug: string; project: Project; canWrite: boolean };
	let { slug, project, canWrite }: Props = $props();

	let picked = $state<SnippetTab | null>(null);
	const tab = $derived(picked ?? tabFor(project.platform));
	const code = $derived(project.dsn ? snippet(tab, project.dsn) : null);
</script>

<div class="space-y-4">
	<div>
		<div class="mb-1.5 text-xs font-medium text-text-secondary">{t('errors.dsn')}</div>
		{#if project.dsn}
			<div
				class="flex h-9 items-center gap-2 rounded-lg border border-border-subtle bg-canvas pr-1 pl-3"
			>
				<code class="min-w-0 flex-1 truncate font-mono text-xs">{project.dsn}</code>
				<CopyButton text={project.dsn} />
			</div>
			<p class="mt-1.5 text-xs text-text-tertiary">{t('errors.dsn.help')}</p>
		{:else}
			<div
				class="flex gap-2 rounded-lg border border-warning-edge bg-warning-tint px-4 py-3 text-sm"
			>
				<TriangleAlert class="mt-0.5 size-4 shrink-0 text-warning" />
				<span>{t('errors.dsn.missing')}</span>
			</div>
		{/if}
	</div>

	{#if code}
		<div>
			<div class="mb-2 flex gap-1" role="tablist">
				{#each SNIPPET_TABS as s (s)}
					<button
						type="button"
						role="tab"
						aria-selected={tab === s}
						class="h-7 rounded-sm px-2.5 text-xs font-medium transition-colors {tab === s
							? 'bg-surface-selected text-text-primary'
							: 'text-text-tertiary hover:bg-fill-hover hover:text-text-primary'}"
						onclick={() => (picked = s)}
					>
						{t(`errors.snippet.${s}`)}
					</button>
				{/each}
			</div>
			{#if UNTESTED.includes(tab)}
				<p class="mb-2 text-xs text-text-tertiary">{t('errors.snippet.untested')}</p>
			{/if}
			<div class="space-y-2">
				<CodeBlock code={code.install} />
				<CodeBlock code={code.config} />
			</div>
		</div>
		{#if canWrite}
			<TestSend {slug} projectId={project.id} />
		{/if}
	{/if}
</div>
