<script lang="ts">
	// A developer's permission keys grouped by area (S6-PERM-1). A key the actor does not hold is
	// disabled and keeps its state: nobody grants or takes away more than they have (S6-PERM-4).
	import type { Permission } from '#lib/api/types/core.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import CheckboxField from '#lib/components/common/CheckboxField.svelte';
	import { PERMISSION_GROUPS, toggle } from './permissions.js';

	type Props = { value: Permission[]; allowed: Permission[]; disabled?: boolean };
	let { value = $bindable(), allowed, disabled = false }: Props = $props();
</script>

<fieldset class="flex flex-col gap-4" {disabled}>
	<legend class="mb-1 text-sm font-medium text-text-primary">{t('settings.perm.title')}</legend>
	{#each PERMISSION_GROUPS as group (group.id)}
		<div class="flex flex-col gap-2">
			<div class="text-xs font-medium tracking-wide text-text-tertiary uppercase">
				{t(`settings.perm.group.${group.id}`)}
			</div>
			{#each group.keys as key (key)}
				<CheckboxField
					bind:checked={
						() => value.includes(key), (on: boolean) => (value = toggle(value, key, on))
					}
					label={t(`settings.perm.${key}`)}
					disabled={disabled || !allowed.includes(key)}
				/>
			{/each}
		</div>
	{/each}
</fieldset>
