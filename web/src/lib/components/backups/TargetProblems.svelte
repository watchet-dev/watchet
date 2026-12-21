<script lang="ts">
	// What went wrong with a storage change (S14-UI-1): the last failed try to apply it, which the hub sends only to
	// members who manage backups, and the servers whose repository started empty and needs setup again.
	import type { TargetStatus } from '#lib/api/types/backups.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import CodeBlock from '#lib/components/common/CodeBlock.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatDateTime } from '#lib/utils/time.js';
	import { applyErrorKey } from './targets.js';

	type Props = { status: TargetStatus };
	let { status }: Props = $props();
	const pending = $derived(status.pending);
</script>

{#if pending?.apply_error}
	<Callout tone="warning" class="-mt-2 mb-6">
		{t('backups.target.apply_failed', {
			time: pending.apply_error_ms != null ? formatDateTime(pending.apply_error_ms) : '—',
			reason: t(applyErrorKey(pending.apply_error))
		})}
	</Callout>
{/if}
{#if status.setup_servers.length}
	<Callout tone="warning" class="-mt-2 mb-6">
		<p>{t('backups.target.setup_again', { servers: status.setup_servers.join(', ') })}</p>
		<CodeBlock code="sudo watchet-agent backup setup" class="mt-2" />
	</Callout>
{/if}
