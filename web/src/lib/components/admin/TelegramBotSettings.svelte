<script lang="ts">
	// Admin → Settings → Telegram bot (S9-UI-3): the state of the hub's bot, its name and masked
	// token; a new token is checked by the hub with Telegram before it is saved. Saving and removing ask
	// for a confirmation (S9-BOT-5).
	import { api } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { HubBot } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import { toast } from '#lib/components/common/toast.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { fieldErrors } from '#lib/utils/errors.js';
	import { formatDateTime } from '#lib/utils/time.js';
	import { botHelp, botTone } from './botState.js';

	const bot = poll((signal) => api.get<HubBot>('/hub/telegram-bot', { signal }), 10_000);
	$effect(() => bot.start());

	let token = $state('');
	let saveOpen = $state(false);
	let error = $state('');
	let removeOpen = $state(false);

	function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		error = '';
		saveOpen = true;
	}

	// A refused bot token is shown on its field, so the dialog closes; any other failure stays in the dialog.
	async function handleSave(confirm: string | undefined) {
		try {
			bot.data = await api.put<HubBot>('/hub/telegram-bot', { token: token.trim() }, { confirm });
		} catch (err) {
			const refused = fieldErrors(err, 'admin.bot').token;
			if (!refused) throw err;
			error = refused;
			return;
		}
		token = '';
		toast.success(t('admin.bot.saved'));
	}

	async function handleRemove(confirm: string | undefined) {
		await api.del('/hub/telegram-bot', { confirm });
		await bot.refresh();
	}
</script>

{#if bot.error && !bot.data}
	<ErrorState error={bot.error} scope="admin.bot" onretry={bot.refresh} />
{:else if bot.data}
	{@const b = bot.data}
	{@const help = botHelp[b.state]}
	<div class="space-y-5">
		<dl class="grid grid-cols-[9rem_1fr] gap-x-4 gap-y-2 text-[0.8125rem]">
			<dt class="text-text-tertiary">{t('admin.bot.state')}</dt>
			<dd><StatusBadge tone={botTone[b.state]}>{t(`admin.bot.state.${b.state}`)}</StatusBadge></dd>
			{#if b.username}
				<dt class="text-text-tertiary">{t('admin.bot.bot')}</dt>
				<dd class="font-mono">@{b.username}</dd>
			{/if}
			{#if b.checked_ms}
				<dt class="text-text-tertiary">{t('admin.bot.checked')}</dt>
				<dd>{formatDateTime(b.checked_ms)}</dd>
			{/if}
		</dl>
		{#if help}
			<Callout tone={botTone[b.state] === 'danger' ? 'danger' : 'warning'}>
				{t(help)}
				{#if b.error}<span class="mt-1 block font-mono text-xs break-all">{b.error}</span>{/if}
			</Callout>
		{/if}
		<form class="space-y-3" onsubmit={handleSubmit} novalidate>
			<Field
				id="bot-token"
				label={t('admin.bot.token')}
				help={b.token
					? t('admin.bot.token_replace', { masked: b.token })
					: t('admin.bot.token_help')}
				error={error || undefined}
			>
				<Input
					id="bot-token"
					class="font-mono"
					type="password"
					autocomplete="off"
					bind:value={token}
					placeholder={b.token || '123456:ABC…'}
					aria-invalid={error ? 'true' : undefined}
					aria-describedby={error ? 'bot-token-error' : undefined}
				/>
			</Field>
			<div class="flex items-center gap-3">
				<Button type="submit" disabled={!token.trim()}>
					{t('common.save')}
				</Button>
				{#if b.token}
					<Button variant="ghost" onclick={() => (removeOpen = true)}>
						{t('admin.bot.remove')}
					</Button>
				{/if}
			</div>
		</form>
	</div>
	<ConfirmDialog
		bind:open={saveOpen}
		title={b.token ? t('admin.bot.replace_title') : t('admin.bot.save_title')}
		description={b.token ? t('admin.bot.replace_text') : undefined}
		confirmLabel={t('common.save')}
		tone="primary"
		confirmAction={{ action: 'telegram_bot.update', target: 'global' }}
		scope="admin.bot"
		onconfirm={handleSave}
	/>
	<ConfirmDialog
		bind:open={removeOpen}
		title={t('admin.bot.remove_title')}
		description={t('admin.bot.remove_text')}
		confirmLabel={t('admin.bot.remove')}
		tone="danger"
		confirmAction={{ action: 'telegram_bot.delete', target: 'global' }}
		scope="admin.bot"
		onconfirm={handleRemove}
	/>
{/if}
