<script lang="ts">
	// Add server sheet (stage-1 B.8 + stage-3 §7): name, tags, Docker, mount filter → install command.
	import { goto } from '$app/navigation';
	import { api, ApiError, ws } from '#lib/api/http.js';
	import type { Enrollment, Server } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ErrorCallout from './ErrorCallout.svelte';
	import InstallCommand from './InstallCommand.svelte';
	import Modal from './Modal.svelte';
	import { DEFAULT_MOUNTS_EXCLUDE, listText, parseList } from './metrics.js';
	import { btn, input, label } from './ui.js';

	type Props = { open: boolean; slug: string; oncreated: () => void };
	let { open = $bindable(), slug, oncreated }: Props = $props();

	let name = $state('');
	let tags = $state('');
	let docker = $state(false);
	let mounts = $state(listText(DEFAULT_MOUNTS_EXCLUDE));
	let busy = $state(false);
	let error = $state<unknown>(null);
	let warn = $state<unknown>(null);
	let done = $state<Enrollment | null>(null);
	const nameErr = $derived(error instanceof ApiError ? error.fields.name?.message : undefined);

	$effect(() => {
		if (open) return;
		name = tags = '';
		docker = false;
		mounts = listText(DEFAULT_MOUNTS_EXCLUDE);
		error = warn = done = null;
	});

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = warn = null;
		try {
			const r = await api.post<Enrollment>(ws(slug, '/servers'), {
				name: name.trim(),
				tags: parseList(tags)
			});
			done = r;
			oncreated();
			const m = parseList(mounts);
			if (r.server && (docker || listText(m) !== listText(DEFAULT_MOUNTS_EXCLUDE)))
				await api
					.patch<Server>(ws(slug, `/servers/${r.server.id}`), {
						docker_enabled: docker,
						mounts_exclude: m
					})
					.catch((x: unknown) => (warn = x));
		} catch (x) {
			error = x;
		} finally {
			busy = false;
		}
	}
</script>

<Modal bind:open title={t('servers.add.title')} description={t('servers.add.text')} width={640}>
	{#if done?.server}
		{#if warn}<div class="mb-4"><ErrorCallout error={warn} /></div>{/if}
		<InstallCommand enrollment={done} {docker} {slug} serverId={done.server.id} />
		<div class="mt-6 flex justify-end gap-2">
			<button class={btn.ghost} onclick={() => (open = false)}>{t('servers.close')}</button>
			<button
				class={btn.primary}
				onclick={() => done?.server && goto(ws(slug, `/servers/${done.server.id}`))}
			>
				{t('servers.add.open')}
			</button>
		</div>
	{:else}
		<form class="space-y-4" onsubmit={handleSubmit}>
			<label class="block space-y-1.5">
				<span class={label}>{t('servers.field.name')}</span>
				<input class={input} bind:value={name} required maxlength="80" aria-invalid={!!nameErr} />
				{#if nameErr}<span class="text-xs text-danger">{nameErr}</span>{/if}
			</label>
			<label class="block space-y-1.5">
				<span class={label}>
					{t('servers.field.tags')}
					<span class="text-text-tertiary">{t('servers.optional')}</span>
				</span>
				<input class={input} bind:value={tags} placeholder="prod, db" />
			</label>
			<label class="flex items-start gap-2.5">
				<input type="checkbox" class="mt-1 accent-brand-blue" bind:checked={docker} />
				<span>
					<span class="block text-[13px] font-medium">{t('servers.field.docker')}</span>
					<span class="block text-xs text-text-tertiary">{t('servers.docker.warning')}</span>
				</span>
			</label>
			<label class="block space-y-1.5">
				<span class={label}>{t('servers.field.mounts_exclude')}</span>
				<input class="{input} font-mono" bind:value={mounts} />
				<span class="text-xs text-text-tertiary">{t('servers.field.patterns_hint')}</span>
			</label>
			{#if error && !nameErr}<ErrorCallout {error} />{/if}
			<div class="flex justify-end gap-2 pt-2">
				<button type="button" class={btn.ghost} onclick={() => (open = false)}>
					{t('common.cancel')}
				</button>
				<button class={btn.primary} disabled={busy || !name.trim()}>
					{t('servers.add.submit')}
				</button>
			</div>
		</form>
	{/if}
</Modal>
