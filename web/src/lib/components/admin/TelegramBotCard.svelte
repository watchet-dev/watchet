<script lang="ts">
	// Admin → System: the hub's Telegram bot (GET /hub/telegram-bot, S9-BOT-4). A conflict or a
	// refused token is shown as a problem; the details and the token are in Settings.
	import { api } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { HubBot } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import { formatDateTime } from '#lib/utils/time.js';
	import { botHelp, botTone } from './botState.js';
	import InfoCard from './InfoCard.svelte';

	const res = poll((signal) => api.get<HubBot>('/hub/telegram-bot', { signal }), 30_000);
	$effect(() => res.start());
</script>

{#if res.data}
	{@const b = res.data}
	{@const help = botHelp[b.state]}
	<InfoCard
		title={t('admin.sys.telegram')}
		rows={[
			{ label: t('admin.bot.bot'), value: b.username ? `@${b.username}` : '—', mono: true },
			{
				label: t('admin.bot.checked'),
				value: b.checked_ms ? formatDateTime(b.checked_ms) : '—'
			},
			...(help ? [{ label: t('admin.bot.state'), value: t(help) }] : [])
		]}
	>
		{#snippet badge()}
			<StatusBadge tone={botTone[b.state]}>{t(`admin.bot.state.${b.state}`)}</StatusBadge>
		{/snippet}
	</InfoCard>
{/if}
