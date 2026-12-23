<script lang="ts">
	// "Maintenance until 14:30" on the page of an object that a running window covers (S20-UI-2).
	import { poll } from '#lib/api/poll.svelte.js';
	import type { RunObjectType } from '#lib/api/types/maintenance.js';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatStamp } from '#lib/utils/time.js';
	import { maintenanceActions } from './api.js';
	import { coveredUntil } from './form.js';
	import { untilText } from './format.js';

	type Props = { slug: string; type: RunObjectType; id: string };
	let { slug, type, id }: Props = $props();

	const res = poll((signal) => maintenanceActions(slug).overview(signal), 30_000);
	$effect(() => res.start());
	const until = $derived(coveredUntil(res.data?.running ?? [], type, id));
</script>

{#if until != null}
	<span title={formatStamp(until)}>
		<StatusBadge tone="info">{t('maintenance.chip', { time: untilText(until) })}</StatusBadge>
	</span>
{/if}
