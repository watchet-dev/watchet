<script lang="ts">
	// One error project on the Errors page: name, platform, open issues, stored events; menu with
	// settings, DSN, rotate key and delete (the last two behind a password confirm).
	import Ellipsis from '@lucide/svelte/icons/ellipsis';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { goto } from '$app/navigation';
	import { api, ws } from '#lib/api/http.js';
	import type { ProjectDetail } from '#lib/api/types/errors.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import Badge from '#lib/components/common/StatusBadge.svelte';
	import ConfirmPassword from '#lib/components/common/ConfirmPassword.svelte';
	import { formatBytes } from '#lib/utils/bytes.js';
	import { formatNumber } from '#lib/utils/format.js';
	import Modal from '#lib/components/common/Modal.svelte';
	import SetupGuide from './SetupGuide.svelte';
	import { buttonVariants } from '#lib/components/ui/button/index.js';
	import { card } from '#lib/components/common/styles.js';

	type Props = { slug: string; project: ProjectDetail; canWrite: boolean; onchanged: () => void };
	let { slug, project, canWrite, onchanged }: Props = $props();

	let showDsn = $state(false);
	let rotating = $state(false);
	let deleting = $state(false);

	const path = $derived(ws(slug, `/errors/projects/${project.id}`));

	async function handleRotate(token: string) {
		await api.post(`${path}/rotate-key`, undefined, { confirm: token });
		onchanged();
	}
	async function handleDelete(token: string) {
		await api.del(path, { confirm: token });
		onchanged();
	}
</script>

<div class="{card} flex flex-col gap-4 p-5 transition-colors hover:border-border-hover">
	<div class="flex items-start gap-3">
		<div class="min-w-0 flex-1">
			<a
				href={ws(slug, `/errors/${project.id}`)}
				class="block truncate font-semibold hover:underline"
			>
				{project.name}
			</a>
			<div class="mt-0.5 text-sm text-text-tertiary">
				{t(`errors.platform.${project.platform}`)}
			</div>
		</div>
		{#if project.paused}<Badge dot={false} tone="neutral">{t('errors.project.paused')}</Badge>{/if}
		<DropdownMenu.Root>
			<DropdownMenu.Trigger
				class={buttonVariants({ variant: 'ghost', size: 'icon-sm' })}
				aria-label={t('errors.actions')}
			>
				<Ellipsis class="size-4" />
			</DropdownMenu.Trigger>
			<DropdownMenu.Content align="end" sideOffset={4}>
				<DropdownMenu.Item onSelect={() => goto(ws(slug, `/errors/${project.id}?tab=settings`))}>
					{canWrite ? t('errors.project.edit') : t('errors.project.settings')}
				</DropdownMenu.Item>
				<DropdownMenu.Item onSelect={() => (showDsn = true)}>
					{t('errors.project.show_dsn')}
				</DropdownMenu.Item>
				{#if canWrite}
					<DropdownMenu.Item onSelect={() => (rotating = true)}>
						{t('errors.project.rotate')}
					</DropdownMenu.Item>
					<DropdownMenu.Item class="text-danger" onSelect={() => (deleting = true)}>
						{t('common.delete')}
					</DropdownMenu.Item>
				{/if}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
	<div class="flex items-end gap-6">
		<a href={ws(slug, `/errors/${project.id}`)} class="group">
			<div
				class="text-2xl font-semibold tabular-nums {project.usage.unresolved
					? 'text-danger'
					: 'text-text-primary'}"
			>
				{formatNumber(project.usage.unresolved)}
			</div>
			<div class="text-xs text-text-tertiary group-hover:text-text-secondary">
				{tn('errors.project.open', project.usage.unresolved)}
			</div>
		</a>
		<div>
			<div class="text-sm tabular-nums">{formatNumber(project.usage.events)}</div>
			<div class="text-xs text-text-tertiary">{t('errors.project.stored')}</div>
		</div>
		<div>
			<div class="text-sm tabular-nums">{formatBytes(project.stored_bytes)}</div>
			<div class="text-xs text-text-tertiary">{t('errors.project.size')}</div>
		</div>
	</div>
</div>

<Modal bind:open={showDsn} size="lg" title={t('errors.project.dsn_title', { name: project.name })}>
	<SetupGuide {slug} {project} canWrite={false} />
</Modal>
<ConfirmPassword
	bind:open={rotating}
	title={t('errors.rotate.title')}
	action="errors.rotate_key"
	target={project.id}
	confirmLabel={t('errors.rotate.submit')}
	onconfirm={handleRotate}
	danger
>
	{t('errors.rotate.text')}
</ConfirmPassword>
<ConfirmPassword
	bind:open={deleting}
	title={t('errors.delete.title', { name: project.name })}
	action="errors.delete"
	target={project.id}
	confirmLabel={t('errors.delete.submit')}
	onconfirm={handleDelete}
	danger
>
	{t('errors.delete.text')}
</ConfirmPassword>
