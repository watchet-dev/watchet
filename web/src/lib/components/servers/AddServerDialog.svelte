<script lang="ts">
	// Add server sheet: name, tags and the agent config → install command.
	// The create route takes name and tags only; the config goes in a PATCH right after it.
	import { goto } from '$app/navigation';
	import { api, ApiError, ws } from '#lib/api/http.js';
	import { fieldErrors } from '#lib/utils/errors.js';
	import type { Enrollment, Server } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import CloseConfirm from '#lib/components/common/CloseConfirm.svelte';
	import { CloseGuard } from '#lib/components/common/closeGuard.svelte.js';
	import { requestIds } from '#lib/components/common/requestIds.js';
	import { changed } from '#lib/components/common/unsaved.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import AgentConfigFields from './AgentConfigFields.svelte';
	import InstallCommand from './InstallCommand.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import GroupSelect from '#lib/components/groups/GroupSelect.svelte';
	import { configForm, configPatch, DEFAULT_CONFIG } from './config.js';
	import { parseList } from './metrics.js';

	type Props = { open: boolean; slug: string; oncreated: () => void };
	let { open = $bindable(), slug, oncreated }: Props = $props();

	let name = $state('');
	let tags = $state('');
	let group = $state('');
	let cfg = $state({ ...DEFAULT_CONFIG });
	let busy = $state(false);
	let error = $state<unknown>(null);
	let warn = $state<unknown>(null);
	let done = $state<Enrollment | null>(null);
	let ridOf = requestIds();
	const nameErr = $derived(error instanceof ApiError ? error.fields.name?.message : undefined);
	const groupErr = $derived(fieldErrors(error).group_id);
	const opened = { name: '', tags: '', group: '', cfg: DEFAULT_CONFIG };
	const dirty = $derived(!done && changed(opened, { name, tags, group, cfg }));
	const guard = new CloseGuard(
		() => dirty,
		(v) => (open = v)
	);

	$effect(() => {
		if (open) return;
		name = tags = group = '';
		cfg = { ...DEFAULT_CONFIG };
		error = warn = done = null;
		ridOf = requestIds();
	});

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = warn = null;
		try {
			const draft = { name: name.trim(), tags: parseList(tags), group_id: group || null };
			const r = await api.post<Enrollment>(ws(slug, '/servers'), { ...draft, rid: ridOf(draft) });
			done = r;
			oncreated();
			const p = r.server ? configPatch(configForm(r.server), cfg) : {};
			if (r.server && Object.keys(p).length)
				await api
					.patch<Server>(ws(slug, `/servers/${r.server.id}`), p)
					.catch((x: unknown) => (warn = x));
		} catch (x) {
			error = x;
		} finally {
			busy = false;
		}
	}
</script>

<Dialog.Root bind:open={() => open, guard.set}>
	<!-- The install command is shown once: only the buttons close it, and nothing while it is being made. -->
	<Dialog.Content
		class="max-h-[90vh] overflow-y-auto sm:max-w-[40rem]"
		closeDisabled={busy}
		showCloseButton={!done}
		interactOutsideBehavior={busy || done ? 'ignore' : 'close'}
		escapeKeydownBehavior={busy || done ? 'ignore' : 'close'}
	>
		<Dialog.Header>
			<Dialog.Title>{t('servers.add.title')}</Dialog.Title>
			<Dialog.Description>{t('servers.add.text')}</Dialog.Description>
		</Dialog.Header>
		{#if done?.server}
			{#if warn}<ErrorState error={warn} />{/if}
			<InstallCommand
				enrollment={done}
				docker={cfg.docker_enabled}
				{slug}
				serverId={done.server.id}
			/>
			<Dialog.Footer>
				<Button variant="ghost" onclick={() => (open = false)}>{t('servers.close')}</Button>
				<Button onclick={() => done?.server && goto(ws(slug, `/servers/${done.server.id}`))}>
					{t('servers.add.open')}
				</Button>
			</Dialog.Footer>
		{:else}
			<form class="space-y-4" onsubmit={handleSubmit}>
				<Field label={t('servers.field.name')} error={nameErr}>
					{#snippet children(id)}
						<Input {id} bind:value={name} required maxlength={80} aria-invalid={!!nameErr} />
					{/snippet}
				</Field>
				<Field label={t('servers.field.tags')} optional>
					{#snippet children(id)}
						<Input {id} bind:value={tags} placeholder="prod, db" />
					{/snippet}
				</Field>
				<GroupSelect {slug} bind:value={group} error={groupErr} />
				<AgentConfigFields bind:form={cfg} errors={{}} dockerHint={t('servers.docker.warning')} />
				{#if error && !nameErr && !groupErr}<ErrorState {error} />{/if}
				<Dialog.Footer>
					<Button variant="ghost" disabled={busy} onclick={guard.request}>
						{t('common.cancel')}
					</Button>
					<Button type="submit" disabled={busy || !name.trim()}>
						{t('servers.add.submit')}
					</Button>
				</Dialog.Footer>
			</form>
		{/if}
	</Dialog.Content>
	<CloseConfirm bind:open={guard.asking} onclose={guard.discard} />
</Dialog.Root>
