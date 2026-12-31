<script lang="ts">
	// What and how a site is checked (route 92), read-only for every member; writers change it in
	// the edit sheet. Header values never leave the hub, so only their names show. TCP, ping
	// and DNS checks show their target instead of the HTTP settings.
	import type { Site } from '#lib/api/types/sites.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatDateTime } from '#lib/utils/time.js';
	import { conditionText } from './conditions.js';
	import { interval, latency } from './format.js';

	type Props = { site: Site };
	let { site }: Props = $props();

	const onOff = (v: boolean) => (v ? t('sites.config.on') : t('sites.config.off'));
	const headers = $derived(Object.keys(site.headers));
</script>

{#snippet fact(name: string, value: string, mono = false)}
	<div class="min-w-0">
		<dt class="text-xs text-text-tertiary">{name}</dt>
		<dd class={['mt-0.5 truncate text-sm tabular-nums', mono && 'font-mono']} title={value}>
			{value}
		</dd>
	</div>
{/snippet}

<Card.Root>
	<Card.Header><Card.Title>{t('sites.config.title')}</Card.Title></Card.Header>
	<Card.Content>
		<dl class="grid grid-cols-4 gap-x-6 gap-y-4">
			{@render fact(t('sites.form.type'), t(`sites.type.${site.type}`))}
			{#if site.type === 'http'}
				{@render fact(t('sites.form.method'), site.method, true)}
				{@render fact(t('sites.form.expected_status'), site.expected_status, true)}
				{@render fact(
					t('sites.form.keyword'),
					site.keyword
						? t(`sites.config.${site.keyword_mode}`, { k: site.keyword })
						: t('sites.config.none')
				)}
				{#if site.conditions.length}
					<div class="col-span-4 min-w-0">
						<dt class="text-xs text-text-tertiary">{t('sites.form.conditions')}</dt>
						{#each site.conditions as condition, i (i)}
							<dd class="mt-0.5 text-sm break-words">{i + 1}. {conditionText(condition)}</dd>
						{/each}
					</div>
				{/if}
			{:else if site.type === 'dns'}
				{@render fact(t('sites.dns.host'), site.host, true)}
				{@render fact(t('sites.dns.type'), site.dns_type, true)}
				{@render fact(t('sites.dns.server'), site.dns_server || t('sites.dns.hub_server'))}
				<div class="col-span-4 min-w-0">
					<dt class="text-xs text-text-tertiary">
						{t(`sites.dns.expected.${site.dns_mode || 'exact'}`)}
					</dt>
					{#each site.dns_records as record (record)}
						<dd class="mt-0.5 font-mono text-sm break-all">{record}</dd>
					{:else}
						<dd class="mt-0.5 text-sm">{t('sites.dns.no_record')}</dd>
					{/each}
				</div>
			{:else}
				{@render fact(t('sites.form.host'), site.host, true)}
				{#if site.port != null}{@render fact(t('sites.form.port'), String(site.port), true)}{/if}
			{/if}
			{@render fact(t('sites.config.timeout'), interval(site.timeout_ms / 1000))}
			{@render fact(t('sites.form.fail_threshold'), String(site.fail_threshold))}
			{@render fact(
				t('sites.config.slow'),
				site.latency_threshold_ms ? latency(site.latency_threshold_ms) : t('sites.config.off')
			)}
			{#if site.type === 'http'}
				{@render fact(t('sites.config.redirects'), onOff(site.follow_redirects))}
				{@render fact(t('sites.config.tls'), onOff(!site.tls_skip_verify))}
				{@render fact(t('sites.config.ssl'), onOff(site.check_ssl))}
				{@render fact(t('sites.config.domain'), onOff(site.check_ssl && site.check_domain))}
			{/if}
			{@render fact(t('sites.form.tags'), site.tags.join(', ') || t('sites.config.none'))}
			{#if site.type === 'http'}
				{@render fact(
					t('sites.form.headers'),
					headers.join(', ') || t('sites.config.none'),
					headers.length > 0
				)}
			{/if}
			{@render fact(t('sites.config.changed'), formatDateTime(site.updated))}
		</dl>
		<p class="mt-4 text-xs text-text-tertiary">
			{t('sites.config.created', { time: formatDateTime(site.created) })}
		</p>
	</Card.Content>
</Card.Root>
