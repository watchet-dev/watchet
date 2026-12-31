<script lang="ts">
	// Everything the hub knows about one certificate (docs/spec/impl/stage-2/03-api.md, SSL target):
	// state, subject and names, serial, validity, chain and hostname checks, its sites, the error, and
	// the registration of its domain (S12-UI-1).
	import { ws } from '#lib/api/http.js';
	import type { SSLTarget } from '#lib/api/types/ssl.js';
	import Sheet from '#lib/components/common/Sheet.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import Callout from '#lib/components/common/Callout.svelte';
	import { ago } from '#lib/components/sites/format.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatStamp } from '#lib/utils/time.js';
	import DaysLeft from './DaysLeft.svelte';
	import DomainLeft from './DomainLeft.svelte';
	import { domainReasonKey } from './domain.js';
	import { hubSide, stateTone } from './state.js';

	type Props = { slug: string; x: SSLTarget; onClose: () => void };
	let { slug, x, onClose }: Props = $props();

	let open = $state(true);
	$effect(() => {
		if (!open) onClose();
	});
	const check = (ok: boolean | null) => (ok == null ? '—' : ok ? t('ssl.ok') : t('ssl.not_ok'));
</script>

{#snippet fact(name: string, value: string, mono = false)}
	<div class="min-w-0">
		<dt class="text-xs text-text-tertiary">{name}</dt>
		<dd class={['mt-0.5 text-sm break-words tabular-nums', mono && 'font-mono']}>{value}</dd>
	</div>
{/snippet}

<Sheet bind:open title={x.port === 443 ? x.host : `${x.host}:${x.port}`}>
	<div class="space-y-5">
		<div class="flex flex-wrap items-center gap-2">
			<StatusBadge tone={x.enabled ? stateTone[x.state] : 'neutral'}>
				{x.enabled ? t(`ssl.state.${x.state}`) : t('ssl.disabled')}
			</StatusBadge>
			<DaysLeft target={x} />
		</div>
		{#if x.error}<Callout tone={hubSide(x) ? 'info' : 'danger'}>
				<span class="font-mono text-xs">{x.error}</span>
			</Callout>{/if}
		<dl class="grid grid-cols-2 gap-x-4 gap-y-3">
			{@render fact(t('ssl.detail.subject'), x.subject || '—')}
			{@render fact(t('ssl.col.issuer'), x.issuer || '—')}
			{@render fact(
				t('ssl.detail.valid_from'),
				x.not_before_ms ? formatStamp(x.not_before_ms) : '—'
			)}
			{@render fact(t('ssl.col.valid_to'), x.not_after_ms ? formatStamp(x.not_after_ms) : '—')}
			{@render fact(t('ssl.chain'), check(x.chain_valid))}
			{@render fact(t('ssl.hostname'), check(x.hostname_ok))}
			{@render fact(t('ssl.col.checked'), ago(x.last_checked_ms))}
			{@render fact(t('ssl.detail.last_ok'), ago(x.last_ok_ms))}
		</dl>
		<section>
			<h3 class="mb-1 flex items-center gap-2 text-xs text-text-tertiary">
				{t('ssl.domain.title')}
				<DomainLeft target={x} />
			</h3>
			<dl class="grid grid-cols-2 gap-x-4 gap-y-3">
				{@render fact(t('ssl.domain.name'), x.domain || '—', true)}
				{@render fact(
					t('ssl.domain.expires'),
					x.domain_expires_ms ? formatStamp(x.domain_expires_ms) : '—'
				)}
			</dl>
			{#if domainReasonKey(x)}<p class="mt-2 text-xs text-text-secondary">
					{t(domainReasonKey(x))}
				</p>{/if}
		</section>
		<section>
			<h3 class="mb-1 text-xs text-text-tertiary">{t('ssl.detail.serial')}</h3>
			<p class="font-mono text-xs break-all text-text-secondary">{x.serial || '—'}</p>
		</section>
		<section>
			<h3 class="mb-1 text-xs text-text-tertiary">{t('ssl.detail.sans', { n: x.sans.length })}</h3>
			{#if x.sans.length}
				<ul class="flex flex-wrap gap-1.5">
					{#each x.sans as name (name)}
						<li class="rounded-sm bg-fill-hover px-1.5 py-0.5 font-mono text-xs">{name}</li>
					{/each}
				</ul>
			{:else}<p class="text-sm">—</p>{/if}
		</section>
		<section>
			<h3 class="mb-1 text-xs text-text-tertiary">{t('ssl.detail.sites')}</h3>
			{#if x.sites.length}
				<ul class="space-y-1 text-sm">
					{#each x.sites as s (s.id)}
						<li>
							<a href={ws(slug, `/sites/${s.id}`)} class="text-link hover:underline">{s.name}</a>
						</li>
					{/each}
				</ul>
			{:else}<p class="text-sm text-text-secondary">{t('ssl.standalone')}</p>{/if}
		</section>
	</div>
</Sheet>
