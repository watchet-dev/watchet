<script lang="ts">
	// The hub's own connectivity check (GET /hub/netcheck): the last probe of each target set in
	// Settings → netcheck_targets, and how long the hub has been online.
	import { api } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { NetcheckStatus } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { formatDurationShort } from '#lib/utils/format.js';
	import { formatDateTime } from '#lib/utils/time.js';
	import InfoCard from './InfoCard.svelte';

	const res = poll((signal) => api.get<NetcheckStatus>('/hub/netcheck', { signal }), 30_000);
	$effect(() => res.start());
</script>

{#if res.error && !res.data}
	<Card.Root>
		<Card.Header><Card.Title>{t('admin.sys.netcheck')}</Card.Title></Card.Header>
		<Card.Content>
			<ErrorState error={res.error} scope="settings" onretry={res.refresh} />
		</Card.Content>
	</Card.Root>
{:else if res.data}
	{@const s = res.data}
	<InfoCard
		title={t('admin.sys.netcheck')}
		rows={[
			{
				label: t('admin.sys.netcheck_checked'),
				value: s.checked_ms ? formatDateTime(s.checked_ms) : t('admin.sys.netcheck_never')
			},
			{
				label: t('admin.sys.netcheck_online_for'),
				value: s.online ? formatDurationShort(s.online_for_s * 1000) : '—'
			},
			...s.targets.map((x) => ({
				label: x.target,
				value: x.ok ? t('admin.sys.ok') : x.error || t('admin.sys.netcheck_failed'),
				mono: true
			}))
		]}
	>
		{#snippet badge()}
			<StatusBadge tone={s.online ? 'success' : 'danger'}>
				{s.online ? t('admin.sys.netcheck_online') : t('admin.sys.netcheck_offline')}
			</StatusBadge>
		{/snippet}
	</InfoCard>
{/if}
