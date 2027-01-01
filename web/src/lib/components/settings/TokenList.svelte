<script lang="ts">
	// API tokens with what each may do, its last use and its end; revoking one asks first. The
	// account page shows the workspace of a token, the workspace settings show its owner.
	import type { ApiToken } from '#lib/api/types/account.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import Pager from '#lib/components/common/Pager.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import TimeAgo from '#lib/components/common/TimeAgo.svelte';
	import { toast } from '#lib/components/common/toast.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { formatDate } from '#lib/utils/time.js';
	import { isExpired, tokenAreas } from './tokens.js';

	type Props = {
		tokens: ApiToken[];
		showOwner?: boolean;
		revoke: (token: ApiToken) => Promise<void>;
	};
	let { tokens, showOwner = false, revoke }: Props = $props();

	let revoking = $state<ApiToken | null>(null);
	let open = $state(false);

	function rights(token: ApiToken): string {
		const areas = tokenAreas(token.permissions).map((a) => t(`settings.perm.group.${a}`));
		if (!areas.length) return t('settings.tokens.reads');
		const text = t('settings.tokens.changes', { areas: areas.join(', ') });
		return token.can_delete ? `${text} · ${t('settings.tokens.deletes')}` : text;
	}

	function handleRevoke(token: ApiToken) {
		revoking = token;
		open = true;
	}

	async function handleConfirm() {
		if (!revoking) return;
		await revoke(revoking);
		toast.success(t('settings.tokens.revoked', { name: revoking.name }));
	}
</script>

<Pager items={tokens}>
	{#snippet children(pageItems: ApiToken[])}
		<ul class="divide-y divide-border-subtle border-y border-border-subtle">
			{#each pageItems as token (token.id)}
				<li class="flex items-center gap-4 py-3">
					<div class="min-w-0 flex-1">
						<div class="flex items-center gap-2">
							<span class="truncate text-sm font-medium">{token.name}</span>
							{#if isExpired(token)}
								<StatusBadge tone="warning">{t('settings.tokens.expired')}</StatusBadge>
							{/if}
						</div>
						<div class="mt-0.5 text-xs text-text-secondary">
							{showOwner ? `${token.user.name} (${token.user.email})` : token.workspace.name} ·
							{rights(token)}
						</div>
						<div class="mt-0.5 text-xs text-text-muted">
							{#if token.last_used_ms}
								{t('settings.tokens.used')}
								<TimeAgo ms={token.last_used_ms} />
							{:else}
								{t('settings.tokens.unused')}
							{/if}
							·
							<span class="whitespace-nowrap">
								{token.expires_ms
									? t(isExpired(token) ? 'settings.tokens.ended' : 'settings.tokens.until', {
											date: formatDate(token.expires_ms)
										})
									: t('settings.tokens.no_end')}
							</span>
						</div>
					</div>
					<Button variant="outline" size="sm" onclick={() => handleRevoke(token)}>
						{t('settings.tokens.revoke')}
					</Button>
				</li>
			{/each}
		</ul>
	{/snippet}
</Pager>

{#if revoking}
	<ConfirmDialog
		bind:open
		title={t('settings.tokens.revoke_title', { name: revoking.name })}
		description={t('settings.tokens.revoke_text')}
		confirmLabel={t('settings.tokens.revoke')}
		scope="settings"
		onconfirm={handleConfirm}
	/>
{/if}
