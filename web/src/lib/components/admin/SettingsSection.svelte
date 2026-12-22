<script lang="ts">
	// One section of the admin settings: its own fields; Save sends only the changed ones
	// (PATCH /settings). A change of the URLs or the network check targets, and a limit
	// that deletes history or archives, need a confirm token (S0-SET-2, S0-SET-5, S1-NET-5).
	import { untrack, type Snippet } from 'svelte';
	import { api } from '#lib/api/http.js';
	import type { HubSettings } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import { toast } from '#lib/components/common/toast.js';
	import { errorMessage, fieldErrors, fieldMessage } from '#lib/utils/errors.js';
	import SettingsField from './SettingsField.svelte';
	import { card } from '#lib/components/common/styles.js';
	import {
		confirmFor,
		diff,
		groupFields,
		toDraft,
		type ConfirmAction,
		type Draft,
		type FieldDef
	} from './settingsFields.js';

	type Props = {
		settings: HubSettings;
		defs: FieldDef[];
		/** `rows`: compact rows in cards, one card per field group; `stack`: full-width fields. */
		layout?: 'stack' | 'rows';
		onsaved: (s: HubSettings) => void;
		children?: Snippet;
	};
	let { settings, defs, layout = 'stack', onsaved, children }: Props = $props();

	const shown = $derived(defs.filter((f) => settings[f.key] !== undefined));
	// The draft starts from the loaded row and is replaced by every row this section saves; a save
	// of another section changes only that section's fields, so this draft stays valid.
	let draft = $state<Draft>(untrack(() => toDraft(settings, defs)));
	// Client checks keep their codes, so the message follows a language switch; hub errors arrive as text.
	let codes = $state<Record<string, string>>({});
	let hubErrors = $state<Record<string, string>>({});
	const errors = $derived({
		...hubErrors,
		...Object.fromEntries(
			Object.entries(codes).map(([k, c]) => [k, fieldMessage(c, '', 'settings')])
		)
	});
	let message = $state<string>();
	let busy = $state(false);
	let confirmOpen = $state(false);
	let confirmAction = $state<ConfirmAction>('settings.urls');
	const CONFIRM_TEXTS: Record<ConfirmAction, string> = {
		'settings.urls': 'admin.set.urls_confirm',
		'settings.netcheck': 'admin.set.netcheck_confirm',
		'settings.retention': 'admin.set.retention_confirm'
	};

	const changed = $derived(Object.keys(diff(settings, defs, draft).body).length > 0);

	async function send(body: Record<string, string | number>, token?: string) {
		const s = await api.patch<HubSettings>('/settings', body, { confirm: token });
		hubErrors = {};
		draft = toDraft(s, defs);
		onsaved(s);
		toast.success(t('admin.set.saved'));
	}

	// A refused field is shown on the field, so the dialog closes; any other failure stays in the dialog.
	async function handleConfirmed(token: string | undefined) {
		try {
			await send(diff(settings, defs, draft).body, token);
		} catch (err) {
			const fields = fieldErrors(err, 'settings');
			if (!Object.keys(fields).length) throw err;
			hubErrors = fields;
		}
	}

	function handleCancel() {
		draft = toDraft(settings, defs);
		codes = {};
		hubErrors = {};
		message = undefined;
	}

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		const r = diff(settings, defs, draft);
		codes = r.errors;
		hubErrors = {};
		message = undefined;
		if (Object.keys(codes).length || !Object.keys(r.body).length) return;
		const action = confirmFor(r.body, settings);
		if (action) {
			confirmAction = action;
			confirmOpen = true;
			return;
		}
		busy = true;
		try {
			await send(r.body);
		} catch (err) {
			hubErrors = fieldErrors(err, 'settings');
			if (!Object.keys(hubErrors).length) message = errorMessage(err, 'settings');
		} finally {
			busy = false;
		}
	}
</script>

<form class="flex flex-col gap-4" onsubmit={handleSubmit} novalidate>
	{#if layout === 'rows'}
		{#each groupFields(shown) as g (g.defs[0].key)}
			<div>
				{#if g.group}
					<h3 class="mb-2 text-[0.8125rem] font-medium text-text-secondary">
						{t(`admin.set.g.${g.group}`)}
					</h3>
				{/if}
				<div class="{card} divide-y divide-border-subtle">
					{#each g.defs as f (f.key)}
						<SettingsField row def={f} bind:value={draft[f.key]} error={errors[f.key]} {settings} />
					{/each}
				</div>
			</div>
		{/each}
	{:else}
		{#each shown as f (f.key)}
			<SettingsField def={f} bind:value={draft[f.key]} error={errors[f.key]} {settings} />
		{/each}
	{/if}
	{@render children?.()}
	{#if message}<Callout tone="danger">{message}</Callout>{/if}
	<!-- The actions appear once something changed, so untouched sections stay quiet. -->
	{#if changed || busy}
		<div class="flex justify-end gap-2">
			<Button variant="ghost" disabled={busy} onclick={handleCancel}>
				{t('common.cancel')}
			</Button>
			<Button type="submit" loading={busy}>{t('common.save')}</Button>
		</div>
	{/if}
</form>

<ConfirmDialog
	bind:open={confirmOpen}
	title={t(`${CONFIRM_TEXTS[confirmAction]}_title`)}
	description={t(`${CONFIRM_TEXTS[confirmAction]}_text`)}
	confirmLabel={t('common.save')}
	tone={confirmAction === 'settings.retention' ? 'danger' : 'primary'}
	confirmAction={{ action: confirmAction, target: 'global' }}
	scope="settings"
	onconfirm={handleConfirmed}
/>
