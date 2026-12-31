<script lang="ts">
	// Add a standalone host (host, port, enabled, domain check, mute) or edit a target (enabled; the
	// domain check and mute only for a standalone one, S2-API-13 and S12-CFG-1: an automatic target
	// follows its sites).
	import { untrack } from 'svelte';
	import NumberInput from '#lib/components/common/NumberInput.svelte';
	import CircleAlert from '@lucide/svelte/icons/circle-alert';
	import { api, ApiError, ws } from '#lib/api/http.js';
	import type { SSLTarget } from '#lib/api/types/ssl.js';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Sheet from '#lib/components/ui/sheet/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import CloseConfirm from '#lib/components/common/CloseConfirm.svelte';
	import { CloseGuard } from '#lib/components/common/closeGuard.svelte.js';
	import { changed } from '#lib/components/common/unsaved.js';
	import Field from '#lib/components/common/Field.svelte';
	import GroupSelect from '#lib/components/groups/GroupSelect.svelte';
	import SwitchField from '#lib/components/common/SwitchField.svelte';
	import { errorMessage, fieldErrors } from '#lib/utils/errors.js';
	import { fromLocalInput, isHalfTyped, toLocalInput, zoneName } from '#lib/utils/time.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { validWarnDays } from './state.js';

	type Props = { open: boolean; slug: string; target: SSLTarget | null; onsaved: () => void };
	let { open = $bindable(), slug, target, onsaved }: Props = $props();

	let host = $state('');
	let port = $state(443);
	let enabled = $state(true);
	let checkDomain = $state(true);
	let muted = $state('');
	let muteInput = $state<HTMLInputElement | null>(null);
	/** null: the common threshold. */
	let warnDays = $state<number | null>(null);
	let group = $state('');
	let errors = $state<Record<string, string>>({});
	let alert = $state<ApiError | null>(null);
	let saving = $state(false);
	const canMute = $derived(!target || !target.auto_created);
	const th = $derived(auth.me?.thresholds ?? { ssl_warn_d: 14, ssl_crit_d: 3 });
	const values = () => ({ host, port, enabled, checkDomain, muted, group, warnDays });
	let initial = $state.raw(values());
	const dirty = $derived(changed(initial, values()));
	const guard = new CloseGuard(
		() => dirty,
		(v) => (open = v)
	);

	$effect(() => {
		if (!open) return;
		// Only an opening fills the form: the polled target and /me change under it.
		untrack(() => {
			host = target?.host ?? '';
			port = target?.port ?? 443;
			enabled = target?.enabled ?? true;
			checkDomain = target ? (target.auto_created ? target.domain_on : target.check_domain) : true;
			const m = target?.muted_until_ms;
			muted = m && m > Date.now() ? toLocalInput(m) : '';
			group = target?.group_id ?? '';
			warnDays = target?.warn_days ?? null;
			initial = values();
			errors = {};
			alert = null;
		});
	});

	async function handleSubmit(ev: SubmitEvent) {
		ev.preventDefault();
		if (!target && !host.trim()) {
			errors = { host: t('sites.form.err.required') };
			return;
		}
		if (isHalfTyped(muteInput, muted)) {
			errors = { muted_until_ms: t('common.date_incomplete') };
			return;
		}
		// A value kept from before the common critical threshold rose can stay.
		if (
			warnDays != null &&
			warnDays !== target?.warn_days &&
			!validWarnDays(warnDays, th.ssl_crit_d)
		) {
			errors = { warn_days: t('ssl.form.warn_days_range', { min: th.ssl_crit_d + 1 }) };
			return;
		}
		errors = {};
		saving = true;
		alert = null;
		const until = fromLocalInput(muted, target?.muted_until_ms);
		try {
			if (target) {
				const body = canMute
					? {
							enabled,
							warn_days: warnDays,
							muted_until_ms: until,
							check_domain: checkDomain,
							group_id: group || null
						}
					: { enabled, warn_days: warnDays };
				await api.patch(ws(slug, `/ssl/${target.id}`), body);
			} else {
				await api.post(ws(slug, '/ssl'), {
					host: host.trim(),
					port,
					enabled,
					warn_days: warnDays,
					muted_until_ms: until,
					check_domain: checkDomain,
					group_id: group || null
				});
			}
			open = false;
			onsaved();
		} catch (e) {
			if (!(e instanceof ApiError)) throw e;
			if (e.code === 'validation') {
				errors = fieldErrors(e, 'sites');
				if (errors.warn_days)
					errors.warn_days = t('ssl.form.warn_days_range', { min: th.ssl_crit_d + 1 });
			} else alert = e;
		} finally {
			saving = false;
		}
	}
</script>

<Sheet.Root bind:open={() => open, guard.set}>
	<Sheet.Content
		class="w-[30rem] gap-0 sm:max-w-[30rem]"
		interactOutsideBehavior={saving ? 'ignore' : 'close'}
		escapeKeydownBehavior={saving ? 'ignore' : 'close'}
	>
		<Sheet.Header class="border-b border-line px-6 py-4">
			<Sheet.Title>
				{target ? t('ssl.form.edit_title', { host: target.host }) : t('ssl.form.add_title')}
			</Sheet.Title>
		</Sheet.Header>
		<form class="flex min-h-0 flex-1 flex-col" onsubmit={handleSubmit} novalidate>
			<div class="flex flex-1 flex-col gap-4 overflow-y-auto px-6 py-5">
				{#if alert}
					<Alert.Root variant="destructive">
						<CircleAlert />
						<Alert.Description>{errorMessage(alert, 'sites')}</Alert.Description>
					</Alert.Root>
				{/if}
				<div class="grid grid-cols-[1fr_6rem] gap-3">
					<Field
						label={t('ssl.form.host')}
						id="ssl-host"
						help={t('ssl.form.host_hint')}
						error={errors.host}
					>
						<Input
							id="ssl-host"
							class="font-mono"
							aria-invalid={!!errors.host}
							placeholder="example.com"
							disabled={!!target}
							bind:value={host}
						/>
					</Field>
					<Field label={t('ssl.form.port')} id="ssl-port" error={errors.port}>
						<NumberInput
							id="ssl-port"
							aria-invalid={!!errors.port}
							min="1"
							max="65535"
							disabled={!!target}
							bind:value={port}
						/>
					</Field>
				</div>
				<SwitchField
					bind:checked={enabled}
					label={t('ssl.form.enabled')}
					hint={t('ssl.form.enabled_hint')}
				/>
				<Field
					label={t('ssl.form.warn_days')}
					id="ssl-warn"
					optional
					help={t('ssl.form.warn_days_hint', { warn: th.ssl_warn_d, crit: th.ssl_crit_d })}
					error={errors.warn_days}
				>
					<NumberInput
						id="ssl-warn"
						aria-invalid={!!errors.warn_days}
						min="1"
						max="365"
						step="1"
						unit={t('ssl.form.warn_days_unit')}
						placeholder={String(th.ssl_warn_d)}
						bind:value={warnDays}
					/>
				</Field>
				<SwitchField
					bind:checked={checkDomain}
					disabled={!canMute}
					label={t('ssl.form.check_domain')}
					hint={canMute ? t('ssl.form.check_domain_hint') : t('ssl.form.check_domain_auto')}
				/>
				{#if errors.check_domain}<span class="text-xs text-danger">{errors.check_domain}</span>{/if}
				{#if canMute}
					<GroupSelect {slug} bind:value={group} error={errors.group_id} />
					<Field
						label={t('sites.form.mute_until')}
						id="ssl-mute"
						optional
						help="{t('sites.form.mute_until_hint')} {t('common.zone.yours', { zone: zoneName() })}"
						error={errors.muted_until_ms}
					>
						<Input
							id="ssl-mute"
							aria-invalid={!!errors.muted_until_ms}
							type="datetime-local"
							bind:value={muted}
							bind:ref={() => muteInput, (el) => (muteInput = el)}
						/>
					</Field>
				{:else}
					<p class="text-xs text-text-tertiary">{t('ssl.form.mute_attached')}</p>
				{/if}
			</div>
			<Sheet.Footer class="flex-row items-center justify-end border-t border-line px-6 py-4">
				<Button variant="ghost" disabled={saving} onclick={guard.request}>
					{t('common.cancel')}
				</Button>
				<Button type="submit" disabled={saving}>
					{target ? t('common.save') : t('ssl.add')}
				</Button>
			</Sheet.Footer>
		</form>
	</Sheet.Content>
	<CloseConfirm bind:open={guard.asking} onclose={guard.discard} />
</Sheet.Root>
