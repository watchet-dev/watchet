<script lang="ts">
	// One certificate row: state, host and sites, issuer, valid to, days left, chain and hostname,
	// last checked, error, actions.
	import Check from '@lucide/svelte/icons/check';
	import X from '@lucide/svelte/icons/x';
	import { ws } from '#lib/api/http.js';
	import type { SSLTarget } from '#lib/api/types/ssl.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import StatusDot from '#lib/components/sites/StatusDot.svelte';
	import { ago, date, dateTime } from '#lib/components/sites/format.js';
	import { td } from '#lib/components/sites/ui.js';
	import DaysLeft from './DaysLeft.svelte';
	import SslRowMenu from './SslRowMenu.svelte';
	import { stateTone, type SslAction } from './state.js';

	type Props = {
		slug: string;
		x: SSLTarget;
		canWrite: boolean;
		busy: boolean;
		onaction: (a: SslAction) => void;
	};
	let { slug, x, canWrite, busy, onaction }: Props = $props();
</script>

<tr class="group hover:bg-fill-hover" class:opacity-60={!x.enabled}>
	<td class="{td} w-7">
		<StatusDot
			tone={x.enabled ? stateTone[x.state] : 'neutral'}
			label={t(`ssl.state.${x.state}`)}
		/>
	</td>
	<td class="{td} max-w-0">
		<div class="truncate font-mono text-[13px] leading-5">
			{x.host}{x.port === 443 ? '' : `:${x.port}`}
		</div>
		<div class="truncate text-[11px] leading-4 text-text-muted">
			{#if !x.enabled}{t('ssl.disabled')}{:else if x.sites.length === 0}{t('ssl.standalone')}{/if}
			{#each x.sites as s, i (s.id)}{i ? ', ' : ''}<a
					href={ws(slug, `/sites/${s.id}`)}
					class="hover:text-link"
				>
					{s.name}
				</a>{/each}
		</div>
	</td>
	<td class="{td} max-w-0 truncate text-text-secondary" title={x.issuer ?? ''}>
		{x.issuer ?? '—'}
	</td>
	<td class="{td} text-right" title={dateTime(x.not_after_ms)}>
		{x.not_after_ms ? date(x.not_after_ms) : '—'}
	</td>
	<td class="{td} text-right"><DaysLeft target={x} /></td>
	<td class="{td} text-center">
		{#if x.chain_valid == null}<span class="text-text-muted">—</span>
		{:else}
			<span class="inline-flex gap-2">
				{#each [[x.chain_valid, 'ssl.chain'], [x.hostname_ok, 'ssl.hostname']] as const as [ok, key] (key)}
					<span
						title="{t(key)}: {ok ? t('ssl.ok') : t('ssl.not_ok')}"
						class={ok ? 'text-success' : 'text-danger'}
					>
						{#if ok}<Check class="size-4" />{:else}<X class="size-4" />{/if}
					</span>
				{/each}
			</span>
		{/if}
	</td>
	<td class="{td} text-right text-text-tertiary" title={dateTime(x.last_checked_ms)}>
		{ago(x.last_checked_ms)}
		{#if x.stale}<div class="text-[11px] text-warning">
				{t('ssl.stale', { ago: ago(x.last_ok_ms) })}
			</div>{/if}
	</td>
	<td class="{td} max-w-0 truncate font-mono text-xs text-danger" title={x.error ?? ''}>
		{x.error ?? ''}
	</td>
	{#if canWrite}
		<td class="{td} w-20">
			<div class="opacity-0 group-focus-within:opacity-100 group-hover:opacity-100">
				<SslRowMenu {x} {busy} {onaction} />
			</div>
		</td>
	{/if}
</tr>
