<script lang="ts">
	// One alert kind for one server: saved as an `alert_rules` override (target_type server); Reset
	// deletes the override so the workspace rule applies again (stage-3 §5, §7).
	import { api, ws } from '#lib/api/http.js';
	import type { AlertRule, ServerAlertKind } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import InfoTip from '#lib/components/common/InfoTip.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { KIND_DEFAULTS, type Effective } from './metrics.js';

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
	const hasValue = $derived(kind !== 'server_offline' && kind !== 'container_down');
	const hasDuration = $derived(kind !== 'server_offline');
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
		<div class="relative">
			<Input
				type="number"
				class="pr-14 tabular-nums"
				min="0"
				step="any"
				bind:value={threshold}
				aria-label={t('servers.thr.threshold')}
			/>
			<span class="absolute top-1.5 right-2.5 text-xs text-text-tertiary">
				{kind === 'load' ? t('servers.thr.per_core') : '%'}
			</span>
		</div>
	{:else}<span></span>{/if}
	{#if hasDuration}
		<div class="relative">
			<Input
				type="number"
				class="pr-8 tabular-nums"
				min="0"
				step="1"
				bind:value={durationS}
				aria-label={t('servers.thr.duration')}
			/>
			<span class="absolute top-1.5 right-2.5 text-xs text-text-tertiary">
				{t('servers.unit.s', { n: '' })}
			</span>
		</div>
	{:else}<span></span>{/if}
	<div class="flex justify-end gap-2">
		{#if eff.override}
			<Button variant="ghost" disabled={busy} onclick={handleReset}>
				{t('servers.thr.reset')}
			</Button>
		{/if}
		<Button variant="outline" disabled={busy || !dirty} onclick={handleSave}>
			{t('common.save')}
		</Button>
	</div>
	{#if error}<div class="col-span-5"><ErrorState {error} /></div>{/if}
</div>
