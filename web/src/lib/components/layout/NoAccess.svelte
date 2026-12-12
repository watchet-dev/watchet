<script lang="ts">
	import NativeSelect from '#lib/components/common/NativeSelect.svelte';
	import Field from '#lib/components/common/Field.svelte';
	// "No access" card for /w/<slug> without a membership (stage-0 spec, Overview row). The hub
	// answers 404 for both an unknown slug and a workspace the caller may not see, so the text does not
	// tell them apart. A hub admin may add themselves (route 25, confirm `member.self` [wsID]).
	import Lock from '@lucide/svelte/icons/lock';
	import { all, api, ws } from '#lib/api/http.js';
	import type { Role, Workspace } from '#lib/api/types/core.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import ConfirmPassword from '#lib/components/common/ConfirmPassword.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import Skeleton from '#lib/components/common/Skeleton.svelte';
	import { card } from '#lib/components/common/styles.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { buttonVariants } from '#lib/components/ui/button/index.js';

	type Props = { slug: string };
	let { slug }: Props = $props();

	// Admins only: find the workspace to learn its id (the confirm target) and whether it exists.
	let target = $state<Workspace | null>(null);
	let loading = $state(false);
	let error = $state<unknown>(null);
	let role = $state<Role>('developer');
	let open = $state(false);

	async function find() {
		loading = true;
		error = null;
		try {
			target = (await all<Workspace>('/workspaces')).find((w) => w.slug === slug) ?? null;
		} catch (e) {
			error = e;
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		if (auth.isAdmin) void find();
	});

	async function addMe(token: string) {
		await api.post(ws(slug, '/members/self'), { role }, { confirm: token });
		await auth.load();
	}
</script>

<svelte:head><title>{t('shell.noaccess.title')} · Watchet</title></svelte:head>

<div class="mx-auto mt-16 max-w-[30rem] {card} p-6">
	<div
		class="mb-4 grid size-10 place-items-center rounded-lg border border-border-subtle bg-surface-raised text-text-tertiary"
	>
		<Lock class="size-4.5" aria-hidden="true" />
	</div>
	<h1 class="text-lg font-semibold">{t('shell.noaccess.title')}</h1>
	<p class="mt-1 text-[0.8125rem] text-text-secondary">{t('shell.noaccess.text')}</p>

	{#if auth.isAdmin}
		<div class="mt-5">
			{#if loading}
				<Skeleton rows={1} height={32} />
			{:else if error}
				<ErrorState {error} onretry={find} compact />
			{:else if target && target.status !== 'deleted'}
				<p class="text-[0.8125rem] text-text-secondary">
					{t('shell.noaccess.admin', { name: target.name })}
				</p>
				<Field id="self-role" label={t('shell.noaccess.role')} class="mt-4">
					<div class="flex gap-2">
						<NativeSelect
							id="self-role"
							class="w-44"
							bind:value={
								() => role, (v: string) => (role = v === 'observer' ? 'observer' : 'developer')
							}
							options={[
								{ value: 'developer', label: t('shell.role.developer') },
								{ value: 'observer', label: t('shell.role.observer') }
							]}
						/>
						<Button onclick={() => (open = true)}>
							{t('shell.noaccess.add_me')}
						</Button>
					</div>
				</Field>
				<p class="mt-2 text-xs text-text-tertiary">{t('shell.noaccess.logged')}</p>
				<ConfirmPassword
					bind:open
					title={t('shell.noaccess.add_me')}
					action="member.self"
					target={target.id}
					confirmLabel={t('shell.noaccess.add_me')}
					onconfirm={addMe}
				>
					{t('shell.noaccess.confirm', { name: target.name })}
				</ConfirmPassword>
			{/if}
		</div>
	{/if}

	<div class="mt-6">
		<a href="/?pick" class={buttonVariants({ variant: 'outline', size: 'default' })}>
			{t('shell.noaccess.back')}
		</a>
	</div>
</div>
