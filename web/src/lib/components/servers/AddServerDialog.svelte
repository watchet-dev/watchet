<script lang="ts">
	// Add server sheet (stage-1 B.8 + stage-3 §7): name, tags, Docker, mount filter → install command.
	import { goto } from '$app/navigation';
	import { api, ApiError, ws } from '#lib/api/http.js';
	import type { Enrollment, Server } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import CheckField from './CheckField.svelte';
	import InstallCommand from './InstallCommand.svelte';
	import SettingsField from './SettingsField.svelte';
	import { DEFAULT_MOUNTS_EXCLUDE, listText, parseList } from './metrics.js';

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

<Dialog.Root bind:open>
	<Dialog.Content class="max-h-[90vh] overflow-y-auto sm:max-w-[640px]">
		<Dialog.Header>
			<Dialog.Title>{t('servers.add.title')}</Dialog.Title>
			<Dialog.Description>{t('servers.add.text')}</Dialog.Description>
		</Dialog.Header>
		{#if done?.server}
			{#if warn}<ErrorState error={warn} />{/if}
			<InstallCommand enrollment={done} {docker} {slug} serverId={done.server.id} />
			<Dialog.Footer>
				<Button variant="ghost" onclick={() => (open = false)}>{t('servers.close')}</Button>
				<Button onclick={() => done?.server && goto(ws(slug, `/servers/${done.server.id}`))}>
					{t('servers.add.open')}
				</Button>
			</Dialog.Footer>
		{:else}
			<form class="space-y-4" onsubmit={handleSubmit}>
				<SettingsField label={t('servers.field.name')} error={nameErr}>
					{#snippet children(id)}
						<Input {id} bind:value={name} required maxlength={80} aria-invalid={!!nameErr} />
					{/snippet}
				</SettingsField>
				<SettingsField label={t('servers.field.tags')} optional={t('servers.optional')}>
					{#snippet children(id)}
						<Input {id} bind:value={tags} placeholder="prod, db" />
					{/snippet}
				</SettingsField>
				<CheckField
					bind:checked={docker}
					label={t('servers.field.docker')}
					hint={t('servers.docker.warning')}
				/>
				<SettingsField
					label={t('servers.field.mounts_exclude')}
					hint={t('servers.field.patterns_hint')}
				>
					{#snippet children(id)}
						<Input {id} class="font-mono" bind:value={mounts} />
					{/snippet}
				</SettingsField>
				{#if error && !nameErr}<ErrorState {error} />{/if}
				<Dialog.Footer>
					<Button variant="ghost" onclick={() => (open = false)}>{t('common.cancel')}</Button>
					<Button type="submit" disabled={busy || !name.trim()}>
						{t('servers.add.submit')}
					</Button>
				</Dialog.Footer>
			</form>
		{/if}
	</Dialog.Content>
</Dialog.Root>
