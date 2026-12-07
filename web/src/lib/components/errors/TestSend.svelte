<script lang="ts">
	// "Send test event": the hub ingests a synthetic event (route 122); the UI confirms it arrived by
	// polling the event until it can be read, then links to its issue.
	import CircleCheck from '@lucide/svelte/icons/circle-check';
	import Send from '@lucide/svelte/icons/send';
	import { api, ws } from '#lib/api/http.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { Button } from '#lib/components/ui/button/index.js';

	type Props = { slug: string; projectId: string };
	let { slug, projectId }: Props = $props();

	type State =
		| { s: 'idle' }
		| { s: 'sending' }
		| { s: 'waiting' }
		| { s: 'ok'; issue: string }
		| { s: 'timeout' }
		| { s: 'error'; text: string };
	let st = $state<State>({ s: 'idle' });

	const base = $derived(`/w/${encodeURIComponent(slug)}/errors`);

	async function arrived(issue: string, event: string) {
		for (let i = 0; i < 15; i++) {
			try {
				await api.get(`${base}/issues/${issue}/events/${event}`);
				return true;
			} catch {
				await new Promise((r) => setTimeout(r, 1000));
			}
		}
		return false;
	}

	async function handleSend() {
		st = { s: 'sending' };
		try {
			const r = await api.post<{ event_id: string; issue_id: string }>(
				`${base}/projects/${projectId}/test-event`
			);
			st = { s: 'waiting' };
			st = (await arrived(r.issue_id, r.event_id))
				? { s: 'ok', issue: r.issue_id }
				: { s: 'timeout' };
		} catch (e) {
			st = { s: 'error', text: errorMessage(e, 'errors') };
		}
	}
</script>

<div class="flex flex-wrap items-center gap-3">
	<Button
		variant="outline"
		disabled={st.s === 'sending' || st.s === 'waiting'}
		onclick={handleSend}
	>
		<Send class="size-3.5" />
		{st.s === 'waiting' ? t('errors.test.waiting') : t('errors.test.send')}
	</Button>
	{#if st.s === 'ok'}
		<span class="flex items-center gap-1.5 text-sm text-success">
			<CircleCheck class="size-4" />{t('errors.test.ok')}
		</span>
		<a class="text-sm text-link hover:underline" href={ws(slug, `/errors/issues/${st.issue}`)}>
			{t('errors.test.open')}
		</a>
	{:else if st.s === 'timeout'}
		<span class="text-sm text-warning">{t('errors.test.timeout')}</span>
	{:else if st.s === 'error'}
		<span class="text-sm text-danger">{st.text}</span>
	{/if}
</div>
