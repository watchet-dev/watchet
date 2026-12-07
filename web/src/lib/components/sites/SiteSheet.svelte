<script lang="ts">
	// Add/edit site sheet (docs/spec/stage-2-sites.md, UI "Add/edit site"). Editing loads the full
	// site (the list has no body and headers). Field errors come inline from a 400 `validation`;
	// any other error (quota, rate limit) shows as an alert.
	import { Dialog } from 'bits-ui';
	import Play from '@lucide/svelte/icons/play';
	import X from '@lucide/svelte/icons/x';
	import { api, ApiError, ws } from '#lib/api/http.js';
	import type { CheckResult, Site } from '#lib/api/types/sites.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ErrorCallout from './ErrorCallout.svelte';
	import SiteFormMain from './SiteFormMain.svelte';
	import SiteFormMore from './SiteFormMore.svelte';
	import TestResult from './TestResult.svelte';
	import Skeleton from './Skeleton.svelte';
	import { fieldErrors } from './errors.js';
	import { emptyForm, formFromSite, toDraft, validate, type SiteForm } from './form.js';
	import { btn, iconBtn } from './ui.js';

	type Props = { open: boolean; slug: string; siteId?: string | null; onsaved: (s: Site) => void };
	let { open = $bindable(), slug, siteId = null, onsaved }: Props = $props();

	let form = $state<SiteForm>(emptyForm());
	let errors = $state<Record<string, string>>({});
	let alert = $state<ApiError | null>(null);
	let loading = $state(false);
	let saving = $state(false);
	let testing = $state(false);
	let tested = $state<CheckResult | null>(null);

	$effect(() => {
		if (!open) return;
		errors = {};
		alert = null;
		tested = null;
		form = emptyForm();
		if (siteId) void load(siteId);
	});

	async function load(id: string) {
		loading = true;
		try {
			form = formFromSite(await api.get<Site>(ws(slug, `/sites/${id}`)));
		} catch (e) {
			alert = e instanceof ApiError ? e : null;
		} finally {
			loading = false;
		}
	}

	function check(): boolean {
		const local = validate(form);
		errors = Object.fromEntries(
			Object.entries(local).map(([k, v]) => [k, t(`sites.form.err.${v}`)])
		);
		return Object.keys(local).length === 0;
	}

	function fail(e: unknown) {
		if (!(e instanceof ApiError)) throw e;
		if (e.code === 'validation') errors = fieldErrors(e);
		else alert = e;
	}

	async function handleTest() {
		if (!check()) return;
		testing = true;
		alert = null;
		tested = null;
		try {
			const body = siteId ? { ...toDraft(form), site_id: siteId } : toDraft(form);
			tested = await api.post<CheckResult>(ws(slug, '/sites/test'), body);
		} catch (e) {
			fail(e);
		} finally {
			testing = false;
		}
	}

	async function handleSubmit(ev: SubmitEvent) {
		ev.preventDefault();
		if (!check()) return;
		saving = true;
		alert = null;
		try {
			const s = siteId
				? await api.patch<Site>(ws(slug, `/sites/${siteId}`), toDraft(form))
				: await api.post<Site>(ws(slug, '/sites'), toDraft(form));
			open = false;
			onsaved(s);
		} catch (e) {
			fail(e);
		} finally {
			saving = false;
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Portal>
		<Dialog.Overlay class="fixed inset-0 z-50 bg-backdrop" />
		<Dialog.Content
			class="fixed inset-y-0 right-0 z-50 flex w-[560px] max-w-full flex-col border-l border-border-default bg-surface-raised shadow-2xl shadow-black/50"
		>
			<div class="flex items-center gap-3 border-b border-line px-6 py-4">
				<Dialog.Title class="text-[15px] font-semibold">
					{siteId ? t('sites.form.edit_title') : t('sites.form.add_title')}
				</Dialog.Title>
				<Dialog.Close class={iconBtn('md', 'ml-auto')} aria-label={t('common.cancel')}>
					<X class="size-4" />
				</Dialog.Close>
			</div>
			<form class="flex min-h-0 flex-1 flex-col" onsubmit={handleSubmit} novalidate>
				<div class="flex flex-1 flex-col gap-4 overflow-y-auto px-6 py-5">
					{#if alert}<ErrorCallout error={alert} />{/if}
					{#if loading}
						{#each [0, 1, 2, 3] as i (i)}<Skeleton class="h-14" />{/each}
					{:else}
						<SiteFormMain bind:form {errors} />
						<div class="my-2 border-t border-line"></div>
						<SiteFormMore bind:form {errors} />
					{/if}
					{#if tested}<TestResult result={tested} />{/if}
				</div>
				<div class="flex items-center gap-2 border-t border-line px-6 py-4">
					<button
						type="button"
						class={btn('secondary')}
						disabled={testing || loading}
						onclick={handleTest}
					>
						<Play class="size-3.5" />{testing ? t('sites.test.running') : t('sites.test.now')}
					</button>
					<Dialog.Close type="button" class={btn('ghost', 'md', 'ml-auto')}>
						{t('common.cancel')}
					</Dialog.Close>
					<button type="submit" class={btn('primary', 'lg')} disabled={saving || loading}>
						{siteId ? t('common.save') : t('sites.add')}
					</button>
				</div>
			</form>
		</Dialog.Content>
	</Dialog.Portal>
</Dialog.Root>
