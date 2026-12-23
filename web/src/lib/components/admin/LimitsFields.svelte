<script lang="ts">
	// The fields of a workspace's limits: one number per registered quota (0 blocks creating more),
	// and the private-targets switch with its warning once it differs from the saved state.
	import type { WorkspaceLimits } from '#lib/api/types/admin.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import NumberInput from '#lib/components/common/NumberInput.svelte';
	import SwitchField from '#lib/components/common/SwitchField.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { draftOfNum, numOfDraft } from '#lib/utils/stepper.js';
	import { GIB_QUOTA, isQuota } from '#lib/components/common/quotas.js';
	import { limitMax, limitNames, type LimitsDraft } from './limits.js';

	type Props = {
		current: WorkspaceLimits;
		draft: LimitsDraft;
		/** Field errors by quota name. */
		errors: Record<string, string>;
	};
	let { current, draft = $bindable(), errors }: Props = $props();

	const label = (n: string) => (isQuota(n) ? t(`common.quota.${n}`) : n);
	const unit = (n: string) => (n === GIB_QUOTA ? t('common.quota.gib') : undefined);
</script>

<div class="grid grid-cols-2 gap-4">
	{#each limitNames(current) as n (n)}
		<Field id="limit-{n}" label={label(n)} error={errors[n]}>
			<NumberInput
				id="limit-{n}"
				min={0}
				max={limitMax(n)}
				step={1}
				unit={unit(n)}
				bind:value={() => numOfDraft(draft.limits[n]), (v) => (draft.limits[n] = draftOfNum(v))}
				aria-invalid={errors[n] ? 'true' : undefined}
				aria-describedby={errors[n] ? `limit-${n}-error` : undefined}
			/>
		</Field>
	{/each}
</div>
<p class="text-xs text-text-tertiary">{t('admin.ws.limits_help')}</p>
<SwitchField
	bind:checked={draft.allow_private_targets}
	label={t('admin.ws.private_label')}
	hint={t('admin.ws.private_hint')}
/>
<SwitchField
	bind:checked={draft.allow_hub_storage}
	label={t('admin.ws.hub_storage_label')}
	hint={t('admin.ws.hub_storage_hint')}
/>
{#if draft.allow_private_targets !== current.allow_private_targets}
	<Callout tone={draft.allow_private_targets ? 'warning' : 'info'}>
		{draft.allow_private_targets
			? t('admin.ws.confirm.private_on_text')
			: t('admin.ws.confirm.private_off_text')}
	</Callout>
{/if}
