<script lang="ts">
	// Active sessions (routes 6–8): revoke one, or sign out everywhere. Revoking the current session
	// signs this browser out.
	import Pager from '#lib/components/common/Pager.svelte';
	import { api } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { SessionList } from '#lib/api/types/account.js';
	import type { Session } from '#lib/api/types/core.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import Skeleton from '#lib/components/common/Skeleton.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import TimeAgo from '#lib/components/common/TimeAgo.svelte';
	import { formatDateTime } from '#lib/utils/time.js';
	import { describeAgent } from './agent.js';
	import Section from './Section.svelte';
	import TokensKept from './TokensKept.svelte';
	import { Button } from '#lib/components/ui/button/index.js';

	type Props = { tokens: number | null };
	let { tokens }: Props = $props();

	const sessions = poll((signal) => api.get<SessionList>('/auth/sessions', { signal }), 30_000);
	$effect(() => sessions.start());

	let busy = $state<string | null>(null);
	let error = $state<unknown>(null);

	const list = $derived(
		[...(sessions.data?.items ?? [])].sort(
			(a, b) => Number(b.current) - Number(a.current) || b.last_seen_ms - a.last_seen_ms
		)
	);

	async function revoke(s: Session) {
		busy = s.id;
		error = null;
		try {
			await api.del(`/auth/sessions/${encodeURIComponent(s.id)}`);
			if (s.current) return await auth.leave();
			await sessions.refresh();
		} catch (e) {
			error = e;
		} finally {
			busy = null;
		}
	}

	async function everywhere() {
		busy = 'all';
		error = null;
		try {
			await api.post('/auth/logout-all');
			await auth.leave();
		} catch (e) {
			error = e;
		} finally {
			busy = null;
		}
	}
</script>

<Section title={t('account.sessions.title')} text={t('account.sessions.text')}>
	{#snippet actions()}
		<Button variant="destructive" disabled={busy !== null} onclick={everywhere}>
			{t('account.sessions.all')}
		</Button>
	{/snippet}

	{#if error}<div class="mb-3"><ErrorState {error} compact /></div>{/if}

	{#if sessions.loading && !sessions.data}
		<Skeleton rows={2} height={52} label={t('common.loading')} />
	{:else if sessions.error && !sessions.data}
		<ErrorState error={sessions.error} onretry={sessions.refresh} />
	{:else}
		<Pager items={list}>
			{#snippet children(pageItems: typeof list)}
				<ul class="divide-y divide-border-subtle border-y border-border-subtle">
					{#each pageItems as s (s.id)}
						<li class="flex items-center gap-4 py-3">
							<div class="min-w-0 flex-1">
								<div class="flex items-center gap-2">
									<span class="truncate text-sm font-medium">{describeAgent(s.user_agent)}</span>
									{#if s.current}<StatusBadge tone="info">
											{t('account.sessions.current')}
										</StatusBadge>{/if}
								</div>
								<div class="mt-0.5 text-xs text-text-muted">
									<span class="font-mono">{s.ip}</span> ·
									{t('account.sessions.signed_in', {
										when: formatDateTime(s.created_ms, auth.me?.user.tz)
									})} ·
									{t('account.sessions.seen')}
									<TimeAgo ms={s.last_seen_ms} />
								</div>
							</div>
							<Button
								variant="outline"
								size="sm"
								disabled={busy !== null}
								onclick={() => revoke(s)}
							>
								{s.current ? t('shell.sign_out') : t('account.sessions.revoke')}
							</Button>
						</li>
					{/each}
				</ul>
			{/snippet}
		</Pager>
		<div class="mt-3"><TokensKept count={tokens} after="sessions" /></div>
	{/if}
</Section>
