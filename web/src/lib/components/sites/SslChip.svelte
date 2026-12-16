<script lang="ts">
	// The site's certificate as a chip in the page header (owner, 2026-12-09): days left, colored by the
	// certificate state and the days-left thresholds; details in a tooltip; links to /ssl. Polled every 60 s.
	// The domain chip of the same target follows it (S12-UI-1). A new `rev` (the site's `updated`) reads the target
	// again at once: an edit of the site can switch its domain check.
	import ShieldCheck from '@lucide/svelte/icons/shield-check';
	import ShieldAlert from '@lucide/svelte/icons/shield-alert';
	import { api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { SSLTarget } from '#lib/api/types/ssl.js';
	import { tones, type Tone } from '#lib/components/common/styles.js';
	import { sslTone, stateTone } from '#lib/components/ssl/state.js';
	import * as Tooltip from '#lib/components/ui/tooltip/index.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { formatDate } from '#lib/utils/time.js';
	import DomainChip from './DomainChip.svelte';

	type Props = { slug: string; targetId: string; rev: number };
	let { slug, targetId, rev }: Props = $props();
	const res = poll(
		(signal) => api.get<SSLTarget>(ws(slug, `/ssl/${targetId}`), { signal }),
		60_000
	);
	$effect(() => res.start());
	let seenRev: number | undefined;
	$effect(() => {
		const current = rev;
		if (seenRev !== undefined && current !== seenRev) void res.refresh();
		seenRev = current;
	});

	const th = $derived(auth.me?.thresholds ?? { ssl_warn_d: 14, ssl_crit_d: 3 });
	const tone = $derived.by((): Tone => {
		const x = res.data;
		if (!x) return 'neutral';
		const byState = stateTone[x.state];
		return byState === 'ok' ? sslTone(x, th.ssl_warn_d, th.ssl_crit_d) : byState;
	});
	// After "SSL": days left while the certificate is usable, else its state.
	const detail = $derived.by(() => {
		const x = res.data;
		if (!x) return '';
		if (x.state === 'ok' || x.state === 'expiring')
			return x.days_left == null ? '' : tn('ssl.days', x.days_left);
		return t(`ssl.state.${x.state}`);
	});
	const Icon = $derived(tone === 'ok' || tone === 'neutral' ? ShieldCheck : ShieldAlert);
</script>

{#if res.data}
	{@const x = res.data}
	<Tooltip.Provider delayDuration={200}>
		<Tooltip.Root>
			<Tooltip.Trigger>
				{#snippet child({ props })}
					<a
						{...props}
						href={ws(slug, '/ssl')}
						class="inline-flex items-center gap-1 hover:underline {tone === 'ok'
							? 'text-text-tertiary'
							: tones[tone].text}"
					>
						<span class="inline-flex items-center gap-1 font-medium {tones[tone].text}">
							<Icon class="size-3.5" />{t('sites.ssl.chip')}
						</span>{#if detail}<span>· {detail}</span>{/if}
					</a>
				{/snippet}
			</Tooltip.Trigger>
			<Tooltip.Content>
				<dl class="grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5">
					<dt class="text-text-tertiary">{t('ssl.col.state')}</dt>
					<dd>{t(`ssl.state.${x.state}`)}</dd>
					<dt class="text-text-tertiary">{t('ssl.col.valid_to')}</dt>
					<dd>{x.not_after_ms ? formatDate(x.not_after_ms) : '—'}</dd>
					<dt class="text-text-tertiary">{t('ssl.col.issuer')}</dt>
					<dd class="truncate">{x.issuer ?? '—'}</dd>
				</dl>
				{#if x.error}<p class="mt-1 font-mono text-danger">{x.error}</p>{/if}
			</Tooltip.Content>
		</Tooltip.Root>
	</Tooltip.Provider>
	<DomainChip {slug} {x} />
{/if}
