<script lang="ts">
	// Edit a rule, or add a per-target override of a global rule (S1-API-4/5).
	import { untrack } from 'svelte';
	import CircleAlert from '@lucide/svelte/icons/circle-alert';
	import { api, ws } from '#lib/api/http.js';
	import type { Channel, Rule } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Button from '../overview/Button.svelte';
	import Dialog from './Dialog.svelte';
	import Field from './Field.svelte';
	import { kindLabel, sourceLabel } from './kinds.js';
	import {
		createRuleBody,
		draftOfRule,
		patchRuleBody,
		ruleErrors,
		type RuleErrors
	} from './rule.js';
	import RuleFields from './RuleFields.svelte';
	import { canTarget, type Targets } from './targets.svelte.js';
	import { selectCls } from './ui.js';

	type Props = {
		open: boolean;
		slug: string;
		rule: Rule | null;
		globals: Rule[];
		channels: Channel[];
		targets: Targets;
		onsaved: () => void;
	};
	let { open = $bindable(), slug, rule, globals, channels, targets, onsaved }: Props = $props();

	const bases = $derived(globals.filter((g) => canTarget(g.target_type)));
	let baseId = $state('');
	let targetId = $state('');
	const base = $derived(rule ?? bases.find((g) => g.id === baseId) ?? null);
	let draft = $state(draftOfRule(emptyRule()));
	let errors = $state<RuleErrors>({});
	let pending = $state(false);

	function emptyRule(): Rule {
		return {
			id: '',
			name: '',
			kind: '',
			target_type: '',
			target_id: '',
			threshold: 0,
			duration_s: 0,
			repeat_s: 0,
			enabled: true,
			global: true,
			mandatory: false,
			channel_ids: [],
			created: 0,
			updated: 0
		};
	}

	$effect(() => {
		if (!open) return;
		untrack(() => {
			errors = {};
			targetId = '';
			baseId = rule ? '' : (bases[0]?.id ?? '');
			const b = rule ?? bases[0];
			if (b) draft = draftOfRule(b);
		});
	});

	function handleBase(id: string) {
		baseId = id;
		targetId = '';
		const b = bases.find((g) => g.id === id);
		if (b) draft = draftOfRule(b);
	}

	$effect(() => {
		if (open && !rule && base) void targets.load(base.target_type).catch(() => {});
	});

	async function handleSave(e: SubmitEvent) {
		e.preventDefault();
		if (!base) return;
		pending = true;
		errors = {};
		try {
			if (rule) await api.patch(ws(slug, `/alert-rules/${rule.id}`), patchRuleBody(rule, draft));
			else {
				const name = draft.name.trim() === base.name ? '' : draft.name.trim();
				const label = targets.label(base.target_type, targetId) ?? targetId;
				const d = { ...draft, name: name || `${kindLabel(base.kind)} · ${label}` };
				await api.post(ws(slug, '/alert-rules'), createRuleBody(base, targetId, d));
			}
			onsaved();
			open = false;
		} catch (err) {
			errors = ruleErrors(err);
		} finally {
			pending = false;
		}
	}
</script>

<Dialog
	bind:open
	size="lg"
	title={rule
		? t('notifications.rule.edit', { kind: kindLabel(rule.kind) })
		: t('notifications.rule.add')}
	description={rule ? undefined : t('notifications.rule.add_text')}
>
	<form id="rule-form" onsubmit={handleSave} novalidate class="space-y-4">
		{#if errors.form}
			<p
				role="alert"
				class="flex items-center gap-2 rounded-lg border border-danger-edge bg-danger-tint px-4 py-3 text-[13px]"
			>
				<CircleAlert class="size-4 shrink-0 text-danger" />{errors.form}
			</p>
		{/if}
		{#if !rule}
			<div class="grid grid-cols-2 gap-4">
				<Field id="r-kind" label={t('notifications.field.kind')}>
					<select
						id="r-kind"
						class={selectCls}
						value={baseId}
						onchange={(e) => handleBase(e.currentTarget.value)}
					>
						{#each bases as g (g.id)}
							<option value={g.id}>{sourceLabel(g.target_type)}: {kindLabel(g.kind)}</option>
						{/each}
					</select>
				</Field>
				<Field id="r-target" label={t('notifications.field.target')} error={errors.target_id}>
					<select
						id="r-target"
						class={selectCls}
						bind:value={targetId}
						required
						aria-invalid={!!errors.target_id}
					>
						<option value="" disabled>{t('notifications.field.target_ph')}</option>
						{#each (base && targets.lists[base.target_type]) || [] as x (x.id)}
							<option value={x.id}>{x.label}</option>
						{/each}
					</select>
				</Field>
			</div>
		{/if}
		{#if base}
			<RuleFields
				bind:draft
				{errors}
				kind={base.kind}
				hasThreshold={base.threshold !== 0 ||
					(globals.find((g) => g.kind === base.kind)?.threshold ?? 0) !== 0}
				mandatory={base.mandatory}
				{channels}
			/>
		{/if}
	</form>
	{#snippet footer()}
		<Button variant="ghost" onclick={() => (open = false)}>{t('common.cancel')}</Button>
		<Button
			variant="primary"
			size="lg"
			type="submit"
			form="rule-form"
			{pending}
			disabled={!base || (!rule && !targetId)}
		>
			{t('common.save')}
		</Button>
	{/snippet}
</Dialog>
