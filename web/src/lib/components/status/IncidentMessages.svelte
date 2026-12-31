<script lang="ts">
	// What the team tells visitors of status pages about an incident (S21-INC-2). Only outages reach a page.
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import { ApiError } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { IncidentMessage } from '#lib/api/types/status.js';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import { requestIds } from '#lib/components/common/requestIds.js';
	import { card } from '#lib/components/common/styles.js';
	import { toast } from '#lib/components/common/toast.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage, fieldErrors } from '#lib/utils/errors.js';
	import { formatDateTime, formatStamp } from '#lib/utils/time.js';
	import { statusActions } from './api.js';

	type Props = { slug: string; incident: string; canWrite: boolean };
	let { slug, incident, canWrite }: Props = $props();
	const act = $derived(statusActions(slug));
	const res = poll((signal) => act.messages(incident, signal), 30_000);
	$effect(() => res.start());
	const items = $derived(res.data?.items ?? []);

	let ridOf = requestIds();
	let text = $state('');
	let error = $state('');
	let busy = $state(false);
	let deleting = $state.raw<IncidentMessage | null>(null);

	async function handleSubmit(ev: SubmitEvent) {
		ev.preventDefault();
		const body = text.trim();
		if (busy || !body) return;
		busy = true;
		error = '';
		try {
			await act.addMessage(incident, body, ridOf(body));
			ridOf = requestIds();
			text = '';
			toast.success(t('status.toast.message'));
			void res.refresh();
		} catch (e) {
			if (!(e instanceof ApiError)) throw e;
			error = fieldErrors(e).text ?? errorMessage(e);
		} finally {
			busy = false;
		}
	}
	async function handleDelete() {
		if (!deleting) return;
		await act.removeMessage(incident, deleting.id);
		toast.success(t('status.toast.message_deleted'));
		void res.refresh();
	}
</script>

{#if canWrite || items.length || res.error}
	<section class="{card} mt-5 p-5" aria-labelledby="im-title">
		<h2 id="im-title" class="text-sm font-semibold">{t('status.messages.title')}</h2>
		<p class="mt-0.5 text-xs text-text-tertiary">{t('status.messages.help')}</p>
		{#if res.error}<ErrorState error={res.error} onretry={res.refresh} class="mt-4" />{/if}
		{#if items.length}
			<ol class="mt-4 flex flex-col gap-3">
				{#each items as m (m.id)}
					<li class="flex items-start gap-3">
						<div class="min-w-0 flex-1">
							<time
								class="text-xs text-text-tertiary tabular-nums"
								datetime={new Date(m.created).toISOString()}
								title={formatStamp(m.created)}
							>
								{formatDateTime(m.created)}
							</time>
							<p class="mt-0.5 text-sm break-words whitespace-pre-line">{m.text}</p>
						</div>
						{#if canWrite}
							<Button
								variant="ghost"
								size="icon-sm"
								title={t('status.messages.delete')}
								aria-label={t('status.messages.delete')}
								onclick={() => (deleting = m)}
							>
								<Trash2 />
							</Button>
						{/if}
					</li>
				{/each}
			</ol>
		{/if}
		{#if canWrite}
			<form class="mt-4 flex flex-col items-start gap-3" onsubmit={handleSubmit}>
				<Field label={t('status.messages.label')} id="im-text" {error} class="w-full">
					<Textarea
						id="im-text"
						rows={3}
						maxlength={1000}
						placeholder={t('status.messages.example')}
						aria-invalid={!!error}
						bind:value={text}
					/>
				</Field>
				<Button type="submit" loading={busy} disabled={!text.trim()}>
					{t('status.messages.add')}
				</Button>
			</form>
		{/if}
	</section>
	<ConfirmDialog
		scope="status"
		bind:open={() => deleting != null, (v) => (deleting = v ? deleting : null)}
		title={t('status.messages.delete_title')}
		description={t('status.messages.delete_text')}
		confirmLabel={t('common.delete')}
		onconfirm={handleDelete}
	/>
{/if}
