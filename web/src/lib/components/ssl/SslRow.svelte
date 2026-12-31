<script lang="ts">
	// One certificate row: state, host and sites, issuer, valid to, days left, chain and hostname,
	// domain expiry, last checked, error, actions.
	import BellOff from '@lucide/svelte/icons/bell-off';
	import Check from '@lucide/svelte/icons/check';
	import X from '@lucide/svelte/icons/x';
	import { ws } from '#lib/api/http.js';
	import type { SSLTarget } from '#lib/api/types/ssl.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import StatusDot from '#lib/components/common/StatusDot.svelte';
	import { isMuted } from '#lib/components/common/mute.js';
	import { ago } from '#lib/components/sites/format.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { formatDate, formatStamp } from '#lib/utils/time.js';
	import RowCheck from '#lib/components/groups/RowCheck.svelte';
	import type { SelectCtx } from '#lib/components/groups/selection.js';
	import DaysLeft from './DaysLeft.svelte';
	import DomainLeft from './DomainLeft.svelte';
	import SslRowMenu from './SslRowMenu.svelte';
	import { cn } from '#lib/utils.js';
	import { hubSide, stateTone, type SslAction } from './state.js';

	type Props = {
		slug: string;
		x: SSLTarget;
		canWrite: boolean;
		busy: boolean;
		onaction: (a: SslAction) => void;
		select?: SelectCtx;
	};
	let { slug, x, canWrite, busy, onaction, select }: Props = $props();

	// The whole row opens the certificate's details; site links and row actions keep their own.
	function handleRowClick(e: MouseEvent) {
		if (e.target instanceof Element && e.target.closest('a, button')) return;
		onaction('details');
	}
</script>

<Table.Row
	class={['group h-[3.375rem] cursor-pointer tabular-nums', !x.enabled && 'opacity-60']}
	onclick={handleRowClick}
>
	{#if select}
		<!-- An automatic target follows its sites, so it is never selected (S17-UI-3). -->
		<Table.Cell class="w-10">
			<RowCheck ctx={select} id={x.id} name={x.host} disabled={x.auto_created} />
		</Table.Cell>
	{/if}
	<Table.Cell class="w-7">
		<StatusDot
			tone={x.enabled ? stateTone[x.state] : 'neutral'}
			pulse
			label={t(`ssl.state.${x.state}`)}
		/>
	</Table.Cell>
	<Table.Cell class="max-w-0">
		<button
			type="button"
			class="block max-w-full truncate text-left font-mono text-[0.8125rem] leading-5 hover:underline"
			onclick={() => onaction('details')}
		>
			{x.host}{x.port === 443 ? '' : `:${x.port}`}
			{#if isMuted(x.muted_until_ms)}<BellOff
					class="ml-1 inline size-3.5 text-text-muted"
					aria-label={t('common.mute.muted')}
				/>{/if}
		</button>
		<div class="truncate text-[0.6875rem] leading-4 text-text-muted">
			{#if !x.enabled}{t('ssl.disabled')}{:else if x.sites.length === 0}{t('ssl.standalone')}{/if}
			{#each x.sites as s, i (s.id)}{i ? ', ' : ''}<a
					href={ws(slug, `/sites/${s.id}`)}
					class="hover:text-link"
				>
					{s.name}
				</a>{/each}
		</div>
	</Table.Cell>
	<Table.Cell class="max-w-0 truncate text-text-secondary" title={x.issuer ?? ''}>
		{x.issuer ?? '—'}
	</Table.Cell>
	<Table.Cell class="text-right" title={formatStamp(x.not_after_ms)}>
		{x.not_after_ms ? formatDate(x.not_after_ms) : '—'}
	</Table.Cell>
	<Table.Cell class="text-right"><DaysLeft target={x} /></Table.Cell>
	<Table.Cell class="text-center">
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
	</Table.Cell>
	<Table.Cell class="max-w-0">
		<div class="truncate"><DomainLeft target={x} /></div>
		{#if x.domain && x.domain_state !== 'off'}<div
				class="truncate font-mono text-[0.6875rem] leading-4 text-text-muted"
			>
				{x.domain}
			</div>{/if}
	</Table.Cell>
	<Table.Cell class="text-right text-text-tertiary" title={formatStamp(x.last_checked_ms)}>
		{ago(x.last_checked_ms)}
		{#if x.stale}<div class="text-[0.6875rem] text-warning">
				{t('ssl.stale', { ago: ago(x.last_ok_ms) })}
			</div>{/if}
	</Table.Cell>
	<Table.Cell
		class={cn(
			'max-w-0 truncate font-mono text-xs',
			hubSide(x) ? 'text-text-tertiary' : 'text-danger'
		)}
		title={x.error ?? ''}
	>
		{x.error ?? ''}
	</Table.Cell>
	{#if canWrite}
		<Table.Cell class="w-20">
			<div class="opacity-0 group-focus-within:opacity-100 group-hover:opacity-100">
				<SslRowMenu {x} {busy} {onaction} />
			</div>
		</Table.Cell>
	{/if}
</Table.Row>
