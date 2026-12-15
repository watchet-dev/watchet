<script lang="ts">
	// One section of the admin settings: its own fields; Save sends only the changed ones
	// (PATCH /settings). URL changes need a confirm token `settings.urls` [global] (S0-SET-2).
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
	import { diff, groupFields, toDraft, type Draft, type FieldDef } from './settingsFields.js';

	type Props = {
		settings: HubSettings;
		defs: FieldDef[];
		/** Ask for the password before saving (URL fields). */
		needsConfirm?: boolean;
		/** `rows`: compact rows in cards, one card per field group; `stack`: full-width fields. */
		layout?: 'stack' | 'rows';
		onsaved: (s: HubSettings) => void;
		children?: Snippet;
	};
	let {
		settings,
		defs,
		needsConfirm = false,
		layout = 'stack',
		onsaved,
		children
	}: Props = $props();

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

	const changed = $derived(Object.keys(diff(settings, defs, draft).body).length > 0);

	async function send(body: Record<string, string | number>, token?: string) {
		const s = await api.patch<HubSettings>('/settings', body, { confirm: token });
		hubErrors = {};
		draft = toDraft(s, defs);
		onsaved(s);
		toast.success(t('admin.set.saved'));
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
		if (needsConfirm) {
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

{#if needsConfirm}
	<ConfirmDialog
		bind:open={confirmOpen}
		title={t('admin.set.urls_confirm_title')}
		description={t('admin.set.urls_confirm_text')}
		confirmLabel={t('common.save')}
		tone="primary"
		confirmAction={{ action: 'settings.urls', target: 'global' }}
		scope="settings"
		onconfirm={(token: string | undefined) => send(diff(settings, defs, draft).body, token)}
	/>
{/if}
