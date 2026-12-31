<script lang="ts">
	import Callout from '#lib/components/common/Callout.svelte';
	import Segmented from '#lib/components/common/Segmented.svelte';
	// DSN with copy, SDK snippets per platform and "Send test event" (spec 4.11, "Add project form").
	import type { Project } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import CodeBlock from '#lib/components/common/CodeBlock.svelte';
	import CopyButton from '#lib/components/common/CopyButton.svelte';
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
			<Callout tone="warning">{t('errors.dsn.missing')}</Callout>
		{/if}
	</div>

	{#if code}
		<div>
			<Segmented
				items={SNIPPET_TABS.map((s) => ({ id: s, label: t(`errors.snippet.${s}`) }))}
				bind:value={() => tab, (v: string) => (picked = SNIPPET_TABS.find((s) => s === v) ?? tab)}
				class="mb-2"
			/>
			{#if UNTESTED.includes(tab)}
				<p class="mb-2 text-xs text-text-tertiary">{t('errors.snippet.untested')}</p>
			{/if}
			<div class="space-y-2">
				<CodeBlock code={code.install} />
				<CodeBlock code={code.config} />
			</div>
			<div class="mt-4 mb-1 text-xs font-medium text-text-secondary">
				{t('errors.snippet.release')}
			</div>
			<p class="mb-2 text-xs text-text-tertiary">{t('errors.snippet.release.help')}</p>
			<CodeBlock code={code.release} />
		</div>
		{#if canWrite}
			<TestSend {slug} projectId={project.id} />
		{/if}
	{/if}
</div>
