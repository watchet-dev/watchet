<script lang="ts">
	// Add/edit site sheet. Editing loads the full
	// site (the list has no body and headers). Field errors come inline from a 400 `validation`;
	// any other error (quota, rate limit) shows as an alert.
	import CircleAlert from '@lucide/svelte/icons/circle-alert';
	import Play from '@lucide/svelte/icons/play';
	import { api, ApiError, ws } from '#lib/api/http.js';
	import type { CheckResult, Site } from '#lib/api/types/sites.js';
	import Skeleton from '#lib/components/common/Skeleton.svelte';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Separator } from '#lib/components/ui/separator/index.js';
	import * as Sheet from '#lib/components/ui/sheet/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import CloseConfirm from '#lib/components/common/CloseConfirm.svelte';
	import { CloseGuard } from '#lib/components/common/closeGuard.svelte.js';
	import { requestIds } from '#lib/components/common/requestIds.js';
	import { changed } from '#lib/components/common/unsaved.js';
	import GroupSelect from '#lib/components/groups/GroupSelect.svelte';
	import SiteFormMain from './SiteFormMain.svelte';
	import SiteFormMore from './SiteFormMore.svelte';
	import TestResult from './TestResult.svelte';
	import { errorMessage } from '#lib/utils/errors.js';
	import { isHalfTyped } from '#lib/utils/time.js';
	import { siteFieldErrors } from './fields.js';
	import { emptyForm, formFromSite, toDraft, validate, type SiteForm } from './form.js';

	type Props = { open: boolean; slug: string; siteId?: string | null; onsaved: (s: Site) => void };
	let { open = $bindable(), slug, siteId = null, onsaved }: Props = $props();

	let form = $state<SiteForm>(emptyForm());
	let initial = $state.raw<SiteForm>(emptyForm());
	let errors = $state<Record<string, string>>({});
	let alert = $state<ApiError | null>(null);
	let loading = $state(false);
	/** The site to edit is not in the form yet, or could not be read: saving would replace it with defaults. */
	let unread = $state(false);
	let saving = $state(false);
	let testing = $state(false);
	let tested = $state<CheckResult | null>(null);
	let muteInput = $state<HTMLInputElement | null>(null);
	/** Ends with this opening: the sheet can close and open on another site before an answer comes. */
	let opening = new AbortController();
	let ridOf = requestIds();

	$effect(() => {
		if (!open) return;
		const ctrl = (opening = new AbortController());
		errors = {};
		alert = null;
		tested = null;
		loading = testing = false;
		ridOf = requestIds();
		form = emptyForm();
		initial = emptyForm();
		unread = !!siteId;
		if (siteId) void load(siteId, ctrl.signal);
		return () => ctrl.abort();
	});

	async function load(id: string, signal: AbortSignal) {
		loading = true;
		try {
			const site = await api.get<Site>(ws(slug, `/sites/${id}`), { signal });
			if (signal.aborted) return;
			unread = false;
			form = formFromSite(site);
			// A second call would give the header rows other ids and the untouched form would look changed.
			initial = $state.snapshot(form);
		} catch (e) {
			if (!signal.aborted) alert = e instanceof ApiError ? e : null;
		} finally {
			if (!signal.aborted) loading = false;
		}
	}

	const dirty = $derived(changed(initial, form));
	const guard = new CloseGuard(
		() => dirty,
		(v) => (open = v)
	);

	function check(): boolean {
		const local = validate(form);
		errors = Object.fromEntries(
			Object.entries(local).map(([k, v]) => [k, t(`sites.form.err.${v}`)])
		);
		if (isHalfTyped(muteInput, form.muted_until))
			errors.muted_until_ms = t('common.date_incomplete');
		return Object.keys(errors).length === 0;
	}

	function fail(e: unknown) {
		if (!(e instanceof ApiError)) throw e;
		if (e.code !== 'validation') {
			alert = e;
			return;
		}
		errors = siteFieldErrors(e, form.type);
	}

	async function handleTest() {
		if (!check()) return;
		const { signal } = opening;
		testing = true;
		alert = null;
		tested = null;
		try {
			const body = siteId ? { ...toDraft(form), site_id: siteId } : toDraft(form);
			const result = await api.post<CheckResult>(ws(slug, '/sites/test'), body, { signal });
			if (!signal.aborted) tested = result;
		} catch (e) {
			if (!signal.aborted) fail(e);
		} finally {
			if (!signal.aborted) testing = false;
		}
	}

	async function handleSubmit(ev: SubmitEvent) {
		ev.preventDefault();
		if (!check()) return;
		saving = true;
		alert = null;
		try {
			const draft = toDraft(form);
			const s = siteId
				? await api.patch<Site>(ws(slug, `/sites/${siteId}`), draft)
				: await api.post<Site>(ws(slug, '/sites'), { ...draft, rid: ridOf(draft) });
			open = false;
			onsaved(s);
		} catch (e) {
			fail(e);
		} finally {
			saving = false;
		}
	}
</script>

<Sheet.Root bind:open={() => open, guard.set}>
	<Sheet.Content
		class="w-[35rem] gap-0 sm:max-w-[35rem]"
		interactOutsideBehavior={saving ? 'ignore' : 'close'}
		escapeKeydownBehavior={saving ? 'ignore' : 'close'}
	>
		<Sheet.Header class="border-b border-line px-6 py-4">
			<Sheet.Title>{siteId ? t('sites.form.edit_title') : t('sites.form.add_title')}</Sheet.Title>
		</Sheet.Header>
		<form class="flex min-h-0 flex-1 flex-col" onsubmit={handleSubmit} novalidate>
			<div class="flex flex-1 flex-col gap-4 overflow-y-auto px-6 py-5">
				{#if alert}
					<Alert.Root variant="destructive">
						<CircleAlert />
						<Alert.Description>{errorMessage(alert, 'sites')}</Alert.Description>
					</Alert.Root>
				{/if}
				{#if loading}
					<Skeleton rows={4} height={56} />
				{:else if !unread}
					<SiteFormMain bind:form bind:errors editing={!!siteId} {slug} onfail={fail} />
					<GroupSelect {slug} bind:value={form.group_id} error={errors.group_id} />
					<Separator class="my-2" />
					<SiteFormMore bind:form bind:muteInput {errors} />
				{/if}
				{#if tested}<TestResult result={tested} />{/if}
			</div>
			<Sheet.Footer class="flex-row items-center border-t border-line px-6 py-4">
				<Button variant="outline" disabled={testing || unread} onclick={handleTest}>
					<Play />{testing ? t('sites.test.running') : t('sites.test.now')}
				</Button>
				<Button variant="ghost" class="ml-auto" disabled={saving} onclick={guard.request}>
					{t('common.cancel')}
				</Button>
				<Button type="submit" disabled={saving || unread}>
					{siteId ? t('common.save') : t('sites.add')}
				</Button>
			</Sheet.Footer>
		</form>
	</Sheet.Content>
	<CloseConfirm bind:open={guard.asking} onclose={guard.discard} />
</Sheet.Root>
