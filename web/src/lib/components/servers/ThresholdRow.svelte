<script lang="ts">
	// One alert kind for one server: saved as an `alert_rules` override (target_type server); Reset
	// deletes the override so the workspace rule applies again.
	import { api, ws } from '#lib/api/http.js';
	import type { AlertRule, ServerAlertKind } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import InfoTip from '#lib/components/common/InfoTip.svelte';
	import NumberInput from '#lib/components/common/NumberInput.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { KIND_DEFAULTS, type Effective } from './metrics.js';
	import {
		hasThreshold,
		thresholdMessage,
		thresholdUnit,
		validThreshold
	} from '#lib/components/notifications/kinds.js';

	type Props = {
		kind: ServerAlertKind;
		eff: Effective;
		slug: string;
		id: string;
		onchange: () => void;
	};
	let { kind, eff, slug, id, onchange }: Props = $props();

	const base = $derived(eff.rule ?? { ...KIND_DEFAULTS[kind], enabled: true, mandatory: false });
	let enabled = $derived(base.enabled);
	let threshold = $derived(base.threshold);
	let durationS = $derived(base.duration_s);
	let busy = $state(false);
	let error = $state<unknown>(null);

	const uid = $props.id();
	const hasValue = $derived(hasThreshold(kind));
	const hasDuration = $derived(kind !== 'server_offline');
	// The hub skips a threshold it cannot use, so saving one would silently turn the alert off.
	const badThreshold = $derived(hasValue && !validThreshold(kind, threshold));
	const dirty = $derived(
		enabled !== base.enabled || threshold !== base.threshold || durationS !== base.duration_s
	);

	async function run(fn: () => Promise<unknown>) {
		busy = true;
		error = null;
		try {
			await fn();
			onchange();
		} catch (x) {
			error = x;
		} finally {
			busy = false;
		}
	}

	const handleSave = () =>
		run(() => {
			const body = { threshold, duration_s: durationS, enabled };
			if (eff.override && eff.rule)
				return api.patch<AlertRule>(ws(slug, `/alert-rules/${eff.rule.id}`), body);
			return api.post<AlertRule>(ws(slug, '/alert-rules'), {
				...body,
				name: kind,
				kind,
				target_type: 'server',
				target_id: id,
				repeat_s: eff.global?.repeat_s ?? 0,
				channel_ids: eff.global?.channel_ids ?? []
			});
		});
	const handleReset = () => run(() => api.del(ws(slug, `/alert-rules/${eff.rule?.id ?? ''}`)));
</script>

<div
	class="grid grid-cols-[minmax(0,1fr)_auto_7.5rem_7.5rem_10.5rem] items-center gap-4 px-5 py-3.5"
>
	<div class="min-w-0">
		<div class="flex items-center gap-2">
			<span class="text-[0.8125rem] font-semibold">{t(`servers.kind.${kind}`)}</span>
			{#if kind === 'load'}<InfoTip text={t('servers.metric.load_info')} />{/if}
			{#if eff.override}<StatusBadge tone="info" dot={false}>
					{t('servers.thr.custom')}
				</StatusBadge>{/if}
		</div>
		<div class="text-xs text-text-tertiary">{t(`servers.kind_hint.${kind}`)}</div>
	</div>
	<div class="flex items-center gap-2">
		<Checkbox id="{uid}-on" bind:checked={enabled} disabled={base.mandatory} />
		<Label for="{uid}-on" class="font-normal text-text-secondary">{t('servers.thr.on')}</Label>
	</div>
	{#if hasValue}
		<NumberInput
			min="0"
			step="any"
			unit={kind === 'load' ? t('servers.thr.per_core') : thresholdUnit(kind)}
			bind:value={threshold}
			aria-invalid={badThreshold || undefined}
			aria-label={t('servers.thr.threshold')}
		/>
	{:else}<span></span>{/if}
	{#if hasDuration}
		<NumberInput
			min="0"
			step="1"
			unit={t('servers.unit.s', { n: '' }).trim()}
			bind:value={durationS}
			aria-label={t('servers.thr.duration')}
		/>
	{:else}<span></span>{/if}
	<div class="flex justify-end gap-2">
		{#if eff.override}
			<Button variant="ghost" disabled={busy} onclick={handleReset}>
				{t('servers.thr.reset')}
			</Button>
		{/if}
		<Button
			variant="outline"
			disabled={busy || !dirty || badThreshold || durationS == null}
			onclick={handleSave}
		>
			{t('common.save')}
		</Button>
	</div>
	{#if badThreshold}<div class="col-span-5 text-xs text-danger">{thresholdMessage(kind)}</div>{/if}
	{#if error}<div class="col-span-5"><ErrorState {error} /></div>{/if}
</div>
