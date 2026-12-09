<script lang="ts">
	// Acknowledge a workspace incident (stage-1 route 57). Ack only marks the incident as seen:
	// reminders keep coming until it resolves. A failure shows as a toast; the list refresh after
	// success shows the new state.
	import { api, ws } from '#lib/api/http.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { toast } from './toast.js';

	type Props = { slug: string; id: string; onacked: () => void };
	let { slug, id, onacked }: Props = $props();
	let busy = $state(false);

	async function handleAck() {
		if (busy) return;
		busy = true;
		try {
			await api.post(ws(slug, `/incidents/${encodeURIComponent(id)}/ack`));
			onacked();
		} catch (err) {
			toast.error(t('common.ack_failed'), errorMessage(err));
		} finally {
			busy = false;
		}
	}
</script>

<Button size="sm" variant="outline" loading={busy} onclick={handleAck}>{t('common.ack')}</Button>
