<script lang="ts">
	// In a dialog that deletes a channel, a group or sites: the report schedules this would stop
	// (S21-SCH-6). Read when the dialog opens; it stays empty when there are none.
	import Callout from '#lib/components/common/Callout.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { listSites } from '#lib/components/sites/api.js';
	import { reportActions } from './api.js';
	import { stoppedBy, type Gone } from './stopped.js';

	type Props = Gone & { slug: string };
	let { slug, channel, group, sites }: Props = $props();

	let names = $state.raw<string[]>([]);

	$effect(() => {
		const gone = { channel, group, sites };
		const abort = new AbortController();
		Promise.all([
			reportActions(slug).schedules(abort.signal),
			sites ? listSites(slug, 'name', abort.signal) : []
		])
			.then(([r, all]) => (names = stoppedBy(r.items, gone, all).map((s) => s.name)))
			// The deletion itself does not depend on this note.
			.catch(() => (names = []));
		return () => abort.abort();
	});
</script>

{#if names.length}
	<Callout tone="warning">{t('reports.stopped', { names: names.join(', ') })}</Callout>
{/if}
