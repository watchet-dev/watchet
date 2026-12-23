<script lang="ts">
	// What visitors of status pages read about the window (S21-WIN-1); its name is never shown to them.
	import Field from '#lib/components/common/Field.svelte';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { t } from '#lib/i18n/index.svelte.js';

	type Props = { id: string; value: string; error?: string };
	let { id, value = $bindable(), error }: Props = $props();
</script>

<Field
	label={t('maintenance.form.public_text')}
	{id}
	optional
	help={t('maintenance.form.public_text_help')}
	{error}
>
	<Textarea {id} rows={2} maxlength={500} aria-invalid={!!error} bind:value />
</Field>
