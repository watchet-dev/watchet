<script lang="ts">
	// Name and slug of the workspace a new-workspace invite creates (S6-INV-3). The slug follows the
	// name until the person edits it.
	import { t } from '#lib/i18n/index.svelte.js';
	import { deriveSlug } from '#lib/utils/slug.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import Field from '#lib/components/common/Field.svelte';

	type Props = { name: string; slug: string; errors: Record<string, string> };
	let { name = $bindable(), slug = $bindable(), errors }: Props = $props();

	let edited = $state(false);

	function handleName(e: Event & { currentTarget: HTMLInputElement }) {
		name = e.currentTarget.value;
		if (!edited) slug = deriveSlug(name);
	}
	function handleSlug(e: Event & { currentTarget: HTMLInputElement }) {
		slug = e.currentTarget.value;
		edited = true;
	}
</script>

<Field id="ws-name" label={t('auth.invite.ws_name')} error={errors.workspace_name}>
	<Input
		id="ws-name"
		value={name}
		oninput={handleName}
		maxlength={80}
		required
		aria-invalid={errors.workspace_name ? 'true' : undefined}
	/>
</Field>
<Field
	id="ws-slug"
	label={t('auth.invite.ws_slug')}
	help={t('auth.invite.ws_slug_help')}
	error={errors.workspace_slug}
>
	<Input
		id="ws-slug"
		class="font-mono"
		value={slug}
		oninput={handleSlug}
		maxlength={40}
		required
		aria-invalid={errors.workspace_slug ? 'true' : undefined}
	/>
</Field>
