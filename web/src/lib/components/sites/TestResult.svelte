<script lang="ts">
	// Result of "Test now" or "Check now": status, latency, and the error when it failed.
	import type { CheckResult } from '#lib/api/types/sites.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Badge from './Badge.svelte';
	import { latency } from './format.js';

	type Props = { result: CheckResult };
	let { result }: Props = $props();
</script>

<div
	class="flex flex-col gap-1 rounded-lg border border-border-subtle bg-canvas px-3 py-2.5 text-[13px]"
	role="status"
>
	<div class="flex items-center gap-3">
		<Badge tone={result.ok ? 'ok' : 'bad'} dot>
			{result.ok ? t('sites.test.ok') : t('sites.test.failed')}
		</Badge>
		{#if result.status_code}<span class="font-mono">HTTP {result.status_code}</span>{/if}
		<span class="text-text-secondary tabular-nums">{latency(result.latency_ms)}</span>
	</div>
	{#if result.error}<p class="font-mono text-xs break-words text-danger">{result.error}</p>{/if}
</div>
