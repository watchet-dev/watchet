<script lang="ts">
	// Offline banner of the server page (stage-3 spec §7): how long the server is offline, since when
	// there is no data; the history stays shown below.
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatStamp } from '#lib/utils/time.js';
	import { clock, duration } from './format.js';

	type Props = { since: number | null; lastSample: number | null; offlineAfter: number };
	let { since, lastSample, offlineAfter }: Props = $props();
</script>

<Alert.Root variant="destructive" role="status">
	<Alert.Title>
		{#if since}
			<span title={formatStamp(since)}>
				{t('servers.offline_for', { d: duration((Date.now() - since) / 1000) })}
			</span>
		{:else}{t('servers.status.offline')}{/if}
	</Alert.Title>
	<Alert.Description>
		{#if lastSample}
			<span title={formatStamp(lastSample)}>
				{t('servers.no_data_since', { time: clock(lastSample) })}.
			</span>
		{/if}
		{t('servers.offline_hint', { s: offlineAfter })}
	</Alert.Description>
</Alert.Root>
