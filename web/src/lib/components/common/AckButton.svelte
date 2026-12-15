<script lang="ts">
	// Acknowledge an incident of a workspace (stage-1 route 57) or, with `slug` null, of the hub. Ack
	// only marks the incident as seen: reminders keep coming until it resolves. A failure shows as a
	// toast; the list refresh after success shows the new state.
	import { api } from '#lib/api/http.js';
	import { alertsPath } from '#lib/components/notifications/scope.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { toast } from './toast.js';

	type Props = { slug: string | null; id: string; onacked: () => void };
	let { slug, id, onacked }: Props = $props();
	let busy = $state(false);

	async function handleAck() {
		if (busy) return;
		busy = true;
		try {
			await api.post(alertsPath(slug, `/incidents/${encodeURIComponent(id)}/ack`));
			onacked();
		} catch (err) {
			toast.error(t('common.ack_failed'), errorMessage(err));
		} finally {
			busy = false;
		}
	}
</script>

<Button size="sm" variant="outline" loading={busy} onclick={handleAck}>{t('common.ack')}</Button>
