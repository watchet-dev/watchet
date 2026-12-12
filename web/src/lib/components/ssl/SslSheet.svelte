<script lang="ts">
	// Add a standalone host (host, port, enabled, mute) or edit a target (enabled; mute only for a
	// standalone one, S2-API-13). Domain expiry is "(later)" and has no field yet.
	import NumberInput from '#lib/components/common/NumberInput.svelte';
	import CircleAlert from '@lucide/svelte/icons/circle-alert';
	import { api, ApiError, ws } from '#lib/api/http.js';
	import type { SSLTarget } from '#lib/api/types/ssl.js';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Sheet from '#lib/components/ui/sheet/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Field from '#lib/components/common/Field.svelte';
	import SwitchField from '#lib/components/common/SwitchField.svelte';
	import { errorMessage, fieldErrors } from '#lib/utils/errors.js';
	import { toLocalInput } from '#lib/components/sites/form.js';

	type Props = { open: boolean; slug: string; target: SSLTarget | null; onsaved: () => void };
	let { open = $bindable(), slug, target, onsaved }: Props = $props();

	let host = $state('');
	let port = $state(443);
	let enabled = $state(true);
	let muted = $state('');
	let errors = $state<Record<string, string>>({});
	let alert = $state<ApiError | null>(null);
	let saving = $state(false);
	const canMute = $derived(!target || !target.auto_created);

	$effect(() => {
		if (!open) return;
		host = target?.host ?? '';
		port = target?.port ?? 443;
		enabled = target?.enabled ?? true;
		const m = target?.muted_until_ms;
		muted = m && m > Date.now() ? toLocalInput(m) : '';
		errors = {};
		alert = null;
	});

	async function handleSubmit(ev: SubmitEvent) {
		ev.preventDefault();
		if (!target && !host.trim()) {
			errors = { host: t('sites.form.err.required') };
			return;
		}
		saving = true;
		alert = null;
		const until = muted ? new Date(muted).getTime() : null;
		try {
			if (target) {
				const body = canMute ? { enabled, muted_until_ms: until } : { enabled };
				await api.patch(ws(slug, `/ssl/${target.id}`), body);
			} else {
				await api.post(ws(slug, '/ssl'), {
					host: host.trim(),
					port,
					enabled,
					muted_until_ms: until
				});
			}
			open = false;
			onsaved();
		} catch (e) {
			if (!(e instanceof ApiError)) throw e;
			if (e.code === 'validation') errors = fieldErrors(e, 'sites');
			else alert = e;
		} finally {
			saving = false;
		}
	}
</script>

<Sheet.Root bind:open>
	<Sheet.Content class="w-[30rem] gap-0 sm:max-w-[30rem]">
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
				{#if canMute}
					<Field
						label={t('sites.form.mute_until')}
						id="ssl-mute"
						optional
						help={t('sites.form.mute_until_hint')}
						error={errors.muted_until_ms}
					>
						<Input
							id="ssl-mute"
							aria-invalid={!!errors.muted_until_ms}
							type="datetime-local"
							bind:value={muted}
						/>
					</Field>
				{:else}
					<p class="text-xs text-text-tertiary">{t('ssl.form.mute_attached')}</p>
				{/if}
			</div>
			<Sheet.Footer class="flex-row items-center justify-end border-t border-line px-6 py-4">
				<Button variant="ghost" onclick={() => (open = false)}>{t('common.cancel')}</Button>
				<Button type="submit" disabled={saving}>
					{target ? t('common.save') : t('ssl.add')}
				</Button>
			</Sheet.Footer>
		</form>
	</Sheet.Content>
</Sheet.Root>
