<script lang="ts">
	// Domain expiry of a target (S12-UI-1): days left, amber or red by the domain thresholds of /me, or
	// the state in words; the domain and its date, or the reason, as a tooltip.
	import type { SSLTarget } from '#lib/api/types/ssl.js';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import { tn, t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { formatDate } from '#lib/utils/time.js';
	import { domainReasonKey, domainTone } from './domain.js';

	type Props = { target: SSLTarget };
	let { target: x }: Props = $props();
	const tone = $derived(domainTone(x, auth.me?.thresholds.domain_crit_d ?? 7));
	const reason = $derived(domainReasonKey(x));
	// The domain and its date, then the reason: a known date can carry a failed refresh.
	const title = $derived(
		[x.domain, x.domain_expires_ms && formatDate(x.domain_expires_ms), reason && t(reason)]
			.filter(Boolean)
			.join(' · ')
	);
</script>

{#if x.domain_state === 'expired'}
	<StatusBadge tone="danger" dot={false} {title}>{t('ssl.domain.state.expired')}</StatusBadge>
{:else if x.domain_days_left != null && (x.domain_state === 'ok' || x.domain_state === 'expiring')}
	{#if tone === 'ok'}
		<span class="text-text-tertiary" {title}>{tn('ssl.days', x.domain_days_left)}</span>
	{:else}
		<StatusBadge {tone} dot={false} {title}>{tn('ssl.days', x.domain_days_left)}</StatusBadge>
	{/if}
{:else}
	<span class={tone === 'warning' ? 'text-warning' : 'text-text-muted'} {title}>
		{t(`ssl.domain.state.${x.domain_state}`)}
	</span>
{/if}
