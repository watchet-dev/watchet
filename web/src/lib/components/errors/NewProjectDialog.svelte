<script lang="ts">
	// Add project (spec 4.11): name, platform, allowed origins, rate limit. After save the same dialog
	// shows the DSN, the SDK snippets and "Send test event".
	import NumberInput from '#lib/components/common/NumberInput.svelte';
	import { goto } from '$app/navigation';
	import { api, ws } from '#lib/api/http.js';
	import type { Platform, ProjectDetail } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { fieldErr } from './format.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { lines } from './logic.js';
	import Modal from '#lib/components/common/Modal.svelte';
	import { requestIds } from '#lib/components/common/requestIds.js';
	import { changed } from '#lib/components/common/unsaved.js';
	import PlatformPicker from './PlatformPicker.svelte';
	import SetupGuide from './SetupGuide.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { label } from '#lib/components/common/styles.js';

	type Props = { open: boolean; slug: string; oncreated: () => void };
	let { open = $bindable(), slug, oncreated }: Props = $props();

	let name = $state('');
	let platform = $state<Platform>('laravel');
	let origins = $state('');
	let rate = $state(60);
	let busy = $state(false);
	let err = $state<unknown>(null);
	let created = $state<ProjectDetail | null>(null);
	let ridOf = requestIds();
	const opened = { name: '', platform: 'laravel', origins: '', rate: 60 };
	const dirty = $derived(!created && changed(opened, { name, platform, origins, rate }));

	$effect(() => {
		if (open) {
			name = '';
			platform = 'laravel';
			origins = '';
			rate = 60;
			err = null;
			created = null;
			ridOf = requestIds();
		}
	});

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		err = null;
		try {
			const draft = {
				name: name.trim(),
				platform,
				allowed_origins: lines(origins),
				rate_limit_per_min: rate
			};
			created = await api.post<ProjectDetail>(ws(slug, '/errors/projects'), {
				...draft,
				rid: ridOf(draft)
			});
			oncreated();
		} catch (e) {
			err = e;
		} finally {
			busy = false;
		}
	}
</script>

<Modal
	bind:open
	size={created ? 'lg' : 'md'}
	{dirty}
	title={created ? t('errors.new.done_title', { name: created.name }) : t('errors.new.title')}
	description={created ? t('errors.new.done_text') : undefined}
>
	{#if created}
		<SetupGuide {slug} project={created} canWrite />
	{:else}
		<form id="new-error-project" class="space-y-4" onsubmit={handleSubmit}>
			<div>
				<label class={label} for="ep-name">{t('errors.field.name')}</label>
				<Input
					id="ep-name"
					required
					maxlength={80}
					bind:value={name}
					aria-invalid={!!fieldErr(err, 'name')}
				/>
			</div>
			<div>
				<span class={label}>{t('errors.field.platform')}</span>
				<PlatformPicker bind:value={platform} />
			</div>
			<div>
				<label class={label} for="ep-origins">{t('errors.field.origins')}</label>
				<Textarea
					id="ep-origins"
					class="font-mono text-xs"
					placeholder="https://shop.example.com"
					bind:value={origins}
					aria-invalid={!!fieldErr(err, 'allowed_origins')}
				></Textarea>
				<p class="mt-1.5 text-xs text-text-tertiary">{t('errors.field.origins.help')}</p>
			</div>
			<div>
				<label class={label} for="ep-rate">{t('errors.field.rate')}</label>
				<NumberInput id="ep-rate" min="1" max="600" class="w-32" bind:value={rate} />
				<p class="mt-1.5 text-xs text-text-tertiary">{t('errors.field.rate.help')}</p>
			</div>
			{#if err}<p class="text-sm text-danger">{errorMessage(err, 'errors')}</p>{/if}
		</form>
	{/if}
	{#snippet footer(close)}
		{#if created}
			<Button onclick={() => created && goto(ws(slug, `/errors/${created.id}`))}>
				{t('errors.new.open')}
			</Button>
		{:else}
			<Button variant="outline" onclick={close}>
				{t('common.cancel')}
			</Button>
			<Button type="submit" form="new-error-project" disabled={busy}>
				{t('errors.new.submit')}
			</Button>
		{/if}
	{/snippet}
</Modal>
