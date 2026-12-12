<script lang="ts">
	// Server and agent config (PATCH servers/:id, R-11, S3-CFG-1); a change is pushed to the agent.
	import NumberInput from '#lib/components/common/NumberInput.svelte';
	import { untrack } from 'svelte';
	import { api, ApiError, ws } from '#lib/api/http.js';
	import type { Server, ServerPatch } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import CheckboxField from '#lib/components/common/CheckboxField.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import { listText, parseList } from './metrics.js';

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

<Card.Root class="max-w-[40rem]">
	<Card.Content class="pt-5">
		<form class="space-y-4" onsubmit={handleSubmit}>
			<Field label={t('servers.field.name')} error={fe.name?.message}>
				{#snippet children(id)}<Input {id} bind:value={f.name} required maxlength={80} />{/snippet}
			</Field>
			<Field label={t('servers.field.tags')} error={fe.tags?.message}>
				{#snippet children(id)}<Input {id} bind:value={f.tags} />{/snippet}
			</Field>
			<div class="grid grid-cols-3 gap-4">
				<Field
					label={t('servers.field.sample_interval')}
					help="5–60"
					error={fe.sample_interval_s?.message}
				>
					{#snippet children(id)}
						<NumberInput {id} min="5" max="60" bind:value={f.sample_interval_s} />
					{/snippet}
				</Field>
				<Field
					label={t('servers.field.send_interval')}
					help="10–300"
					error={fe.send_interval_s?.message}
				>
					{#snippet children(id)}
						<NumberInput {id} min="10" max="300" bind:value={f.send_interval_s} />
					{/snippet}
				</Field>
				<Field
					label={t('servers.field.disk_interval')}
					help="10–3600"
					error={fe.disk_interval_s?.message}
				>
					{#snippet children(id)}
						<NumberInput {id} min="10" max="3600" bind:value={f.disk_interval_s} />
					{/snippet}
				</Field>
			</div>
			<p class="text-xs text-text-tertiary">
				{t('servers.field.offline_after', { s: Math.max(90, 3 * Number(f.send_interval_s)) })}
			</p>
			<Field
				label={t('servers.field.mounts_exclude')}
				help={t('servers.field.patterns_hint')}
				error={fe.mounts_exclude?.message}
			>
				{#snippet children(id)}<Input
						{id}
						class="font-mono"
						bind:value={f.mounts_exclude}
					/>{/snippet}
			</Field>
			<Field
				label={t('servers.field.nic_exclude')}
				help={t('servers.field.patterns_hint')}
				error={fe.nic_exclude?.message}
			>
				{#snippet children(id)}<Input {id} class="font-mono" bind:value={f.nic_exclude} />{/snippet}
			</Field>
			<CheckboxField
				bind:checked={f.docker_enabled}
				label={t('servers.field.docker')}
				hint={t('servers.docker.reinstall')}
			/>
			<CheckboxField
				bind:checked={f.docker_alert_removed}
				disabled={!f.docker_enabled}
				label={t('servers.field.docker_alert_removed')}
				hint={t('servers.field.docker_alert_removed_hint')}
			/>
			{#if error && Object.keys(fe).length === 0}<ErrorState {error} />{/if}
			<div class="flex items-center justify-end gap-3 pt-2">
				{#if saved}<span class="text-[0.8125rem] text-success">{t('servers.saved')}</span>{/if}
				<Button type="submit" disabled={busy || Object.keys(patch).length === 0}>
					{t('common.save')}
				</Button>
			</div>
		</form>
	</Card.Content>
</Card.Root>
