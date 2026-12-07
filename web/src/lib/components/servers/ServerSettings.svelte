<script lang="ts">
	// Server and agent config (PATCH servers/:id, R-11, S3-CFG-1); a change is pushed to the agent.
	import { untrack } from 'svelte';
	import { api, ApiError, ws } from '#lib/api/http.js';
	import type { Server, ServerPatch } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ErrorCallout from './ErrorCallout.svelte';
	import SettingsField from './SettingsField.svelte';
	import { listText, parseList } from './metrics.js';
	import { btn, card, input } from './ui.js';

	type Props = { slug: string; server: Server; onsaved: (s: Server) => void };
	let { slug, server, onsaved }: Props = $props();

	let f = $state(untrack(() => form(server)));
	let busy = $state(false);
	let error = $state<unknown>(null);
	let saved = $state(false);
	const fe = $derived(error instanceof ApiError ? error.fields : {});
	const patch = $derived(diff(form(server), f));

	function form(s: Server) {
		return {
			name: s.name,
			tags: listText(s.tags),
			docker_enabled: s.docker_enabled,
			docker_alert_removed: s.docker_alert_removed,
			sample_interval_s: s.sample_interval_s,
			send_interval_s: s.send_interval_s,
			disk_interval_s: s.disk_interval_s,
			mounts_exclude: listText(s.mounts_exclude),
			nic_exclude: listText(s.nic_exclude)
		};
	}

	function diff(a: ReturnType<typeof form>, b: ReturnType<typeof form>): ServerPatch {
		const p: ServerPatch = {};
		if (a.name !== b.name) p.name = b.name.trim();
		if (a.tags !== b.tags) p.tags = parseList(b.tags);
		if (a.docker_enabled !== b.docker_enabled) p.docker_enabled = b.docker_enabled;
		if (a.docker_alert_removed !== b.docker_alert_removed)
			p.docker_alert_removed = b.docker_alert_removed;
		for (const k of ['sample_interval_s', 'send_interval_s', 'disk_interval_s'] as const)
			if (a[k] !== b[k]) p[k] = Number(b[k]);
		if (a.mounts_exclude !== b.mounts_exclude) p.mounts_exclude = parseList(b.mounts_exclude);
		if (a.nic_exclude !== b.nic_exclude) p.nic_exclude = parseList(b.nic_exclude);
		return p;
	}

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = null;
		saved = false;
		try {
			const s = await api.patch<Server>(ws(slug, `/servers/${server.id}`), patch);
			f = form(s);
			saved = true;
			onsaved(s);
		} catch (x) {
			error = x;
		} finally {
			busy = false;
		}
	}
</script>

<form class="{card} max-w-[640px] space-y-4 p-6" onsubmit={handleSubmit}>
	<SettingsField label={t('servers.field.name')} error={fe.name?.message}>
		<input class={input} bind:value={f.name} required maxlength="80" />
	</SettingsField>
	<SettingsField label={t('servers.field.tags')} error={fe.tags?.message}>
		<input class={input} bind:value={f.tags} />
	</SettingsField>
	<div class="grid grid-cols-3 gap-4">
		<SettingsField
			label={t('servers.field.sample_interval')}
			hint="5–60"
			error={fe.sample_interval_s?.message}
		>
			<input type="number" min="5" max="60" class={input} bind:value={f.sample_interval_s} />
		</SettingsField>
		<SettingsField
			label={t('servers.field.send_interval')}
			hint="10–300"
			error={fe.send_interval_s?.message}
		>
			<input type="number" min="10" max="300" class={input} bind:value={f.send_interval_s} />
		</SettingsField>
		<SettingsField
			label={t('servers.field.disk_interval')}
			hint="10–3600"
			error={fe.disk_interval_s?.message}
		>
			<input type="number" min="10" max="3600" class={input} bind:value={f.disk_interval_s} />
		</SettingsField>
	</div>
	<p class="text-xs text-text-tertiary">
		{t('servers.field.offline_after', { s: Math.max(90, 3 * Number(f.send_interval_s)) })}
	</p>
	<SettingsField
		label={t('servers.field.mounts_exclude')}
		hint={t('servers.field.patterns_hint')}
		error={fe.mounts_exclude?.message}
	>
		<input class="{input} font-mono" bind:value={f.mounts_exclude} />
	</SettingsField>
	<SettingsField
		label={t('servers.field.nic_exclude')}
		hint={t('servers.field.patterns_hint')}
		error={fe.nic_exclude?.message}
	>
		<input class="{input} font-mono" bind:value={f.nic_exclude} />
	</SettingsField>
	<label class="flex items-start gap-2.5">
		<input type="checkbox" class="mt-1 accent-brand-blue" bind:checked={f.docker_enabled} />
		<span>
			<span class="block text-[13px] font-medium">{t('servers.field.docker')}</span>
			<span class="block text-xs text-text-tertiary">{t('servers.docker.reinstall')}</span>
		</span>
	</label>
	<label class="flex items-start gap-2.5">
		<input
			type="checkbox"
			class="mt-1 accent-brand-blue"
			bind:checked={f.docker_alert_removed}
			disabled={!f.docker_enabled}
		/>
		<span>
			<span class="block text-[13px] font-medium">{t('servers.field.docker_alert_removed')}</span>
			<span class="block text-xs text-text-tertiary">
				{t('servers.field.docker_alert_removed_hint')}
			</span>
		</span>
	</label>
	{#if error && Object.keys(fe).length === 0}<ErrorCallout {error} />{/if}
	<div class="flex items-center justify-end gap-3 pt-2">
		{#if saved}<span class="text-[13px] text-success">{t('servers.saved')}</span>{/if}
		<button class={btn.primary} disabled={busy || Object.keys(patch).length === 0}>
			{t('common.save')}
		</button>
	</div>
</form>
