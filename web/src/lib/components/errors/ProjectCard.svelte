<script lang="ts">
	// One error project on the Errors page: name, platform, open issues, stored events; menu with
	// settings, DSN, rotate key and delete (the last two behind a password confirm).
	import Ellipsis from '@lucide/svelte/icons/ellipsis';
	import { DropdownMenu } from 'bits-ui';
	import { goto } from '$app/navigation';
	import { api, ws } from '#lib/api/http.js';
	import type { ProjectDetail } from '#lib/api/types/errors.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import Badge from './Badge.svelte';
	import ConfirmPassword from './ConfirmPassword.svelte';
	import { bytes, num } from './format.js';
	import Modal from './Modal.svelte';
	import SetupGuide from './SetupGuide.svelte';
	import { btn, card, menu, menuItem } from './ui.js';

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
		{#if project.paused}<Badge tone="neutral">{t('errors.project.paused')}</Badge>{/if}
		<DropdownMenu.Root>
			<DropdownMenu.Trigger class={btn('ghost', 'sm', 'w-7 px-0')} aria-label={t('errors.actions')}>
				<Ellipsis class="size-4" />
			</DropdownMenu.Trigger>
			<DropdownMenu.Portal>
				<DropdownMenu.Content class={menu} align="end" sideOffset={4}>
					<DropdownMenu.Item
						class={menuItem}
						onSelect={() => goto(ws(slug, `/errors/${project.id}?tab=settings`))}
					>
						{canWrite ? t('errors.project.edit') : t('errors.project.settings')}
					</DropdownMenu.Item>
					<DropdownMenu.Item class={menuItem} onSelect={() => (showDsn = true)}>
						{t('errors.project.show_dsn')}
					</DropdownMenu.Item>
					{#if canWrite}
						<DropdownMenu.Item class={menuItem} onSelect={() => (rotating = true)}>
							{t('errors.project.rotate')}
						</DropdownMenu.Item>
						<DropdownMenu.Item class="{menuItem} text-danger" onSelect={() => (deleting = true)}>
							{t('common.delete')}
						</DropdownMenu.Item>
					{/if}
				</DropdownMenu.Content>
			</DropdownMenu.Portal>
		</DropdownMenu.Root>
	</div>
	<div class="flex items-end gap-6">
		<a href={ws(slug, `/errors/${project.id}`)} class="group">
			<div
				class="text-2xl font-semibold tabular-nums {project.usage.unresolved
					? 'text-danger'
					: 'text-text-primary'}"
			>
				{num(project.usage.unresolved)}
			</div>
			<div class="text-xs text-text-tertiary group-hover:text-text-secondary">
				{tn('errors.project.open', project.usage.unresolved)}
			</div>
		</a>
		<div>
			<div class="text-sm tabular-nums">{num(project.usage.events)}</div>
			<div class="text-xs text-text-tertiary">{t('errors.project.stored')}</div>
		</div>
		<div>
			<div class="text-sm tabular-nums">{bytes(project.stored_bytes)}</div>
			<div class="text-xs text-text-tertiary">{t('errors.project.size')}</div>
		</div>
	</div>
</div>

<Modal bind:open={showDsn} wide title={t('errors.project.dsn_title', { name: project.name })}>
	<SetupGuide {slug} {project} canWrite={false} />
</Modal>
<ConfirmPassword
	bind:open={rotating}
	title={t('errors.rotate.title')}
	text={t('errors.rotate.text')}
	action="errors.rotate_key"
	target={project.id}
	submit={t('errors.rotate.submit')}
	onconfirm={handleRotate}
/>
<ConfirmPassword
	bind:open={deleting}
	title={t('errors.delete.title', { name: project.name })}
	text={t('errors.delete.text')}
	action="errors.delete"
	target={project.id}
	submit={t('errors.delete.submit')}
	onconfirm={handleDelete}
/>
