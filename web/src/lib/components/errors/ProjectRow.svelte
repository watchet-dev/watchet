<script lang="ts">
	// One project in the Errors page's "By project" list: name, platform, open issues, activity, stored
	// events and size; menu with settings, DSN, rotate key and delete (the last two behind a password confirm).
	import BellOff from '@lucide/svelte/icons/bell-off';
	import Ellipsis from '@lucide/svelte/icons/ellipsis';
	import { isMuted } from '#lib/components/common/mute.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { goto } from '$app/navigation';
	import { api, ws } from '#lib/api/http.js';
	import type { Histogram, ProjectDetail } from '#lib/api/types/errors.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import Badge from '#lib/components/common/StatusBadge.svelte';
	import ConfirmPassword from '#lib/components/common/ConfirmPassword.svelte';
	import { formatBytes } from '#lib/utils/bytes.js';
	import { formatNumber } from '#lib/utils/format.js';
	import Modal from '#lib/components/common/Modal.svelte';
	import ProjectActivity from './ProjectActivity.svelte';
	import SetupGuide from './SetupGuide.svelte';
	import { buttonVariants } from '#lib/components/ui/button/index.js';

	type Props = {
		slug: string;
		project: ProjectDetail;
		spark?: Histogram;
		/** The sparklines could not be loaded. */
		sparkFailed: boolean;
		canWrite: boolean;
		onchanged: () => void;
	};
	let { slug, project, spark, sparkFailed, canWrite, onchanged }: Props = $props();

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

<div
	class="flex flex-wrap items-center gap-x-3 gap-y-2 border-t border-border-subtle px-5 py-3 hover:bg-fill-hover lg:flex-nowrap"
>
	<a href={ws(slug, `/errors/${project.id}`)} class="min-w-0 flex-1">
		<span class="flex items-center gap-2">
			<span class="truncate font-semibold">{project.name}</span>
			{#if project.paused}<Badge dot={false} tone="neutral">
					{t('errors.project.paused')}
				</Badge>{/if}
			{#if isMuted(project.muted_until_ms)}<BellOff
					class="size-3.5 shrink-0 text-text-muted"
					aria-label={t('common.mute.muted')}
				/>{/if}
		</span>
		<span class="block truncate text-xs text-text-muted">
			{t(`errors.platform.${project.platform}`)} ·
			<span class:text-danger={project.usage.unresolved > 0}>
				{tn('errors.project.open', project.usage.unresolved)}
			</span>
		</span>
	</a>
	<ProjectActivity last={project.last_event_ms} {spark} failed={sparkFailed} />
	<span class="text-right lg:min-w-20">
		<span class="block font-mono text-[0.8125rem] font-medium tabular-nums">
			{formatNumber(project.usage.events)}
		</span>
		<span class="block text-xs text-text-muted">{formatBytes(project.stored_bytes)}</span>
	</span>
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
