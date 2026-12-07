<script lang="ts">
	// Rotate key and delete project, both behind a password confirm (routes 120, 121).
	import { goto } from '$app/navigation';
	import { api, ws } from '#lib/api/http.js';
	import type { ProjectDetail } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ConfirmPassword from './ConfirmPassword.svelte';
	import { btn, card } from './ui.js';

	type Props = { slug: string; project: ProjectDetail; onrotated: (p: ProjectDetail) => void };
	let { slug, project, onrotated }: Props = $props();

	let rotating = $state(false);
	let deleting = $state(false);
	const path = $derived(ws(slug, `/errors/projects/${project.id}`));

	async function handleRotate(token: string) {
		onrotated(await api.post<ProjectDetail>(`${path}/rotate-key`, undefined, { confirm: token }));
	}
	async function handleDelete(token: string) {
		await api.del(path, { confirm: token });
		await goto(ws(slug, '/errors'));
	}
</script>

<section class="{card} divide-y divide-border-subtle">
	<div class="flex items-center gap-4 p-5">
		<div class="min-w-0 flex-1">
			<h2 class="font-semibold">{t('errors.rotate.title')}</h2>
			<p class="text-sm text-text-secondary">{t('errors.rotate.text')}</p>
		</div>
		<button type="button" class={btn('secondary')} onclick={() => (rotating = true)}>
			{t('errors.rotate.submit')}
		</button>
	</div>
	<div class="flex items-center gap-4 p-5">
		<div class="min-w-0 flex-1">
			<h2 class="font-semibold">{t('errors.delete.title', { name: project.name })}</h2>
			<p class="text-sm text-text-secondary">{t('errors.delete.text')}</p>
		</div>
		<button type="button" class={btn('danger')} onclick={() => (deleting = true)}>
			{t('errors.delete.submit')}
		</button>
	</div>
</section>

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
