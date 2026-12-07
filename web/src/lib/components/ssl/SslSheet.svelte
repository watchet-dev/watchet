<script lang="ts">
	// Add a standalone host (host, port, enabled, mute) or edit a target (enabled; mute only for a
	// standalone one, S2-API-13). Domain expiry is "(later)" and has no field yet.
	import { Dialog } from 'bits-ui';
	import X from '@lucide/svelte/icons/x';
	import { api, ApiError, ws } from '#lib/api/http.js';
	import type { SSLTarget } from '#lib/api/types/ssl.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ErrorCallout from '#lib/components/sites/ErrorCallout.svelte';
	import Field from '#lib/components/sites/Field.svelte';
	import Toggle from '#lib/components/sites/Toggle.svelte';
	import { fieldErrors } from '#lib/components/sites/errors.js';
	import { toLocalInput } from '#lib/components/sites/form.js';
	import { btn, iconBtn, input } from '#lib/components/sites/ui.js';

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
			if (e.code === 'validation') errors = fieldErrors(e);
			else alert = e;
		} finally {
			saving = false;
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Portal>
		<Dialog.Overlay class="fixed inset-0 z-50 bg-backdrop" />
		<Dialog.Content
			class="fixed inset-y-0 right-0 z-50 flex w-[480px] max-w-full flex-col border-l border-border-default bg-surface-raised shadow-2xl shadow-black/50"
		>
			<div class="flex items-center gap-3 border-b border-line px-6 py-4">
				<Dialog.Title class="text-[15px] font-semibold">
					{target ? t('ssl.form.edit_title', { host: target.host }) : t('ssl.form.add_title')}
				</Dialog.Title>
				<Dialog.Close class={iconBtn('md', 'ml-auto')} aria-label={t('common.cancel')}>
					<X class="size-4" />
				</Dialog.Close>
			</div>
			<form class="flex min-h-0 flex-1 flex-col" onsubmit={handleSubmit} novalidate>
				<div class="flex flex-1 flex-col gap-4 overflow-y-auto px-6 py-5">
					{#if alert}<ErrorCallout error={alert} />{/if}
					<div class="grid grid-cols-[1fr_96px] gap-3">
						<Field
							label={t('ssl.form.host')}
							id="ssl-host"
							hint={t('ssl.form.host_hint')}
							error={errors.host}
						>
							<input
								id="ssl-host"
								class={input(!!errors.host, 'font-mono text-[13px]')}
								placeholder="example.com"
								disabled={!!target}
								bind:value={host}
							/>
						</Field>
						<Field label={t('ssl.form.port')} id="ssl-port" error={errors.port}>
							<input
								id="ssl-port"
								class={input(!!errors.port)}
								type="number"
								min="1"
								max="65535"
								disabled={!!target}
								bind:value={port}
							/>
						</Field>
					</div>
					<Toggle
						bind:checked={enabled}
						label={t('ssl.form.enabled')}
						hint={t('ssl.form.enabled_hint')}
					/>
					{#if canMute}
						<Field
							label={t('sites.form.mute_until')}
							id="ssl-mute"
							optional
							hint={t('sites.form.mute_until_hint')}
							error={errors.muted_until_ms}
						>
							<input
								id="ssl-mute"
								class={input(!!errors.muted_until_ms)}
								type="datetime-local"
								bind:value={muted}
							/>
						</Field>
					{:else}
						<p class="text-xs text-text-tertiary">{t('ssl.form.mute_attached')}</p>
					{/if}
				</div>
				<div class="flex items-center justify-end gap-2 border-t border-line px-6 py-4">
					<Dialog.Close type="button" class={btn('ghost')}>{t('common.cancel')}</Dialog.Close>
					<button type="submit" class={btn('primary', 'lg')} disabled={saving}>
						{target ? t('common.save') : t('ssl.add')}
					</button>
				</div>
			</form>
		</Dialog.Content>
	</Dialog.Portal>
</Dialog.Root>
