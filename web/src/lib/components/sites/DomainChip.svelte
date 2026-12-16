<script lang="ts">
	// The registered domain of a site's certificate target, after the SSL chip (S12-UI-1): days left or
	// the state, colored by the domain thresholds; domain, date and reason in a tooltip; links to /ssl.
	import Globe from '@lucide/svelte/icons/globe';
	import { ws } from '#lib/api/http.js';
	import type { SSLTarget } from '#lib/api/types/ssl.js';
	import { tones } from '#lib/components/common/styles.js';
	import { domainReasonKey, domainTone } from '#lib/components/ssl/domain.js';
	import * as Tooltip from '#lib/components/ui/tooltip/index.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { formatDate } from '#lib/utils/time.js';
	import { ago } from './format.js';

	type Props = { slug: string; x: SSLTarget };
	let { slug, x }: Props = $props();
	const tone = $derived(domainTone(x, auth.me?.thresholds.domain_crit_d ?? 7));
	const reason = $derived(domainReasonKey(x));
	const detail = $derived(
		x.domain_days_left != null && (x.domain_state === 'ok' || x.domain_state === 'expiring')
			? tn('ssl.days', x.domain_days_left)
			: t(`ssl.domain.state.${x.domain_state}`)
	);
</script>

<Tooltip.Provider delayDuration={200}>
	<Tooltip.Root>
		<Tooltip.Trigger>
			{#snippet child({ props })}
				<a
					{...props}
					href={ws(slug, '/ssl')}
					class="inline-flex items-center gap-1 hover:underline {tone === 'ok' || tone === 'neutral'
						? 'text-text-tertiary'
						: tones[tone].text}"
				>
					<span class="inline-flex items-center gap-1 font-medium {tones[tone].text}">
						<Globe class="size-3.5" />{t('sites.domain.chip')}
					</span><span>· {detail}</span>
				</a>
			{/snippet}
		</Tooltip.Trigger>
		<Tooltip.Content>
			<dl class="grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5">
				<dt class="text-text-tertiary">{t('ssl.domain.name')}</dt>
				<dd class="font-mono">{x.domain || '—'}</dd>
				<dt class="text-text-tertiary">{t('ssl.domain.expires')}</dt>
				<dd>{x.domain_expires_ms ? formatDate(x.domain_expires_ms) : '—'}</dd>
				<dt class="text-text-tertiary">{t('ssl.domain.checked')}</dt>
				<dd>{ago(x.domain_checked_ms)}</dd>
			</dl>
			{#if reason}<p class="mt-1">{t(reason)}</p>{/if}
		</Tooltip.Content>
	</Tooltip.Root>
</Tooltip.Provider>
