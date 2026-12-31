<script lang="ts">
	// Server and agent config (PATCH servers/:id, R-11, S3-CFG-1); a change is pushed to the agent.
	import { untrack } from 'svelte';
	import { api, ApiError, ws } from '#lib/api/http.js';
	import { fieldErrors } from '#lib/utils/errors.js';
	import type { Server, ServerPatch } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import Field from '#lib/components/common/Field.svelte';
	import GroupSelect from '#lib/components/groups/GroupSelect.svelte';
	import { follow } from '#lib/components/common/unsaved.js';
	import AgentConfigFields from './AgentConfigFields.svelte';
	import { configForm, configPatch } from './config.js';
	import { listText, parseList } from './metrics.js';

	type Props = { slug: string; server: Server; onsaved: (s: Server) => void };
	let { slug, server, onsaved }: Props = $props();

	let f = $state(untrack(() => form(server)));
	let cfg = $state(untrack(() => configForm(server)));
	// What the fields were filled from; the polled server moves on under the open form.
	let base = untrack(() => ({ f: form(server), cfg: configForm(server) }));
	$effect(() => {
		const now = { f: form(server), cfg: configForm(server) };
		untrack(() => {
			f = follow(f, base.f, now.f);
			cfg = follow(cfg, base.cfg, now.cfg);
			base = now;
		});
	});
	let busy = $state(false);
	let error = $state<unknown>(null);
	let saved = $state(false);
	const fe = $derived(error instanceof ApiError ? error.fields : {});
	const patch = $derived(diff(form(server), f));

	function form(s: Server) {
		return { name: s.name, tags: listText(s.tags), group: s.group_id ?? '' };
	}

	function diff(a: ReturnType<typeof form>, b: ReturnType<typeof form>): ServerPatch {
		const p: ServerPatch = configPatch(configForm(server), cfg);
		if (a.name !== b.name) p.name = b.name.trim();
		if (a.tags !== b.tags) p.tags = parseList(b.tags);
		if (a.group !== b.group) p.group_id = b.group || null;
		return p;
	}

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = null;
		saved = false;
		const sent = $state.snapshot({ f, cfg });
		try {
			const s = await api.patch<Server>(ws(slug, `/servers/${server.id}`), patch);
			// What was typed since then stays.
			f = follow(f, sent.f, form(s));
			cfg = follow(cfg, sent.cfg, configForm(s));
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
			<GroupSelect {slug} bind:value={f.group} error={fieldErrors(error).group_id} />
			<AgentConfigFields bind:form={cfg} errors={fe} dockerHint={t('servers.docker.reinstall')} />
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
