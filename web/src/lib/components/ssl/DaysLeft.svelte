<script lang="ts">
	// Days-left badge: red ≤ critical, amber ≤ warning (thresholds from /me), muted text otherwise.
	import type { SSLTarget } from '#lib/api/types/ssl.js';
	import { tn, t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import { sslTone } from './state.js';

	type Props = { target: SSLTarget };
	let { target }: Props = $props();
	const th = $derived(auth.me?.thresholds ?? { ssl_warn_d: 14, ssl_crit_d: 3 });
	const tone = $derived(sslTone(target, th.ssl_warn_d, th.ssl_crit_d));
</script>

{#if target.days_left == null}
	<span class="text-text-muted">—</span>
{:else if target.state === 'expired'}
	<StatusBadge tone="danger" dot={false}>{t('ssl.state.expired')}</StatusBadge>
{:else if tone === 'ok'}
	<span class="text-text-tertiary">{tn('ssl.days', target.days_left)}</span>
{:else}
	<StatusBadge {tone} dot={false}>{tn('ssl.days', target.days_left)}</StatusBadge>
{/if}
