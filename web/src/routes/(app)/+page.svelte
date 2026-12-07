<script lang="ts">
	// "/" → the last used workspace, the only one, or a picker; an admin with no workspace sees
	// "Create workspace" (stage-0 spec, "UI"). `/?pick` always shows the picker.
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import ChevronRight from '@lucide/svelte/icons/chevron-right';
	import Inbox from '@lucide/svelte/icons/inbox';
	import { ws } from '#lib/api/http.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { prefs } from '#lib/stores/prefs.svelte.js';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import { card } from '#lib/components/common/styles.js';
	import CreateWorkspace from '#lib/components/layout/CreateWorkspace.svelte';
	import { buttonVariants } from '#lib/components/ui/button/index.js';

	const list = $derived(auth.me?.memberships ?? []);
	const pick = $derived(page.url.searchParams.has('pick'));
	const auto = $derived(
		pick
			? null
			: (list.find((m) => m.workspace.slug === prefs.lastWorkspace) ??
					(list.length === 1 ? list[0] : null))
	);

	$effect(() => {
		if (auto) void goto(ws(auto.workspace.slug), { replaceState: true });
	});
</script>

{#if !auto}
	{#if list.length > 0}
		<PageHeader title={t('shell.picker.title')} subtitle={t('shell.picker.subtitle')}>
			{#snippet actions()}
				{#if auth.isAdmin}
					<a
						href="/admin/workspaces"
						class={buttonVariants({ variant: 'outline', size: 'default' })}
					>
						{t('shell.picker.manage')}
					</a>
				{/if}
			{/snippet}
		</PageHeader>
		<ul class="grid max-w-[720px] gap-2">
			{#each list as m (m.workspace.id)}
				<li>
					<a
						href={ws(m.workspace.slug)}
						class="{card} flex items-center gap-3 px-5 py-4 transition-colors hover:border-border-hover"
					>
						<div class="min-w-0">
							<div class="truncate font-semibold">{m.workspace.name}</div>
							<div class="font-mono text-xs text-text-muted">{m.workspace.slug}</div>
						</div>
						<span class="ml-auto flex items-center gap-2">
							{#if m.workspace.status === 'suspended'}
								<StatusBadge tone="warning">{t('shell.ws.suspended')}</StatusBadge>
							{/if}
							<StatusBadge tone="neutral" dot={false}>{t(`shell.role.${m.role}`)}</StatusBadge>
							<ChevronRight size={16} class="text-text-muted" aria-hidden="true" />
						</span>
					</a>
				</li>
			{/each}
		</ul>
	{:else if auth.isAdmin}
		<PageHeader title={t('shell.create.title')} subtitle={t('shell.create.subtitle')} />
		<CreateWorkspace />
	{:else}
		<PageHeader title={t('shell.picker.title')} />
		<div class={card}>
			<EmptyState icon={Inbox} title={t('shell.picker.none')} text={t('shell.picker.none_text')} />
		</div>
	{/if}
{/if}
