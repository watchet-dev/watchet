<script lang="ts">
	// The "Group" field of the site, SSL target, server and heartbeat forms. '' means no group. It
	// shows nothing while the workspace has no groups, unless the item is already in one.
	import Field from '#lib/components/common/Field.svelte';
	import SelectInput from '#lib/components/common/SelectInput.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { sortGroups } from './sections.js';
	import { groupsOf, loadGroups } from './store.svelte.js';

	type Props = { slug: string; value: string; error?: string };
	let { slug, value = $bindable(), error }: Props = $props();

	$effect(() => {
		void loadGroups(slug).catch(() => undefined);
	});
	const groups = $derived(groupsOf(slug) ?? []);
	const options = $derived([
		{ value: '', label: t('groups.field.none') },
		...sortGroups(groups).map((g) => ({ value: g.id, label: g.name }))
	]);
</script>

{#if groups.length || value}
	<Field label={t('groups.field.label')} id="group-select" {error} optional>
		<SelectInput id="group-select" bind:value {options} invalid={!!error} />
	</Field>
{/if}
