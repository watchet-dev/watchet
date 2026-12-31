<script lang="ts">
	// "As of" time of a read token (S5-API-6, S5-TOK-5): the token then sees the repository as it was
	// at that time, trash included, so files uploaded later (by a compromised server) do not count.
	// Required for a snapshot whose file is gone, which only such a token can still read.
	import Field from '#lib/components/common/Field.svelte';
	import { Input } from '#lib/components/ui/input/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { toLocalInput, zoneName } from '#lib/utils/time.js';

	type Props = {
		value: string;
		required: boolean;
		error: string;
		/** The input: a half-typed date leaves `value` empty and shows only in its `validity`. */
		input?: HTMLInputElement | null;
	};
	let { value = $bindable(), required, error, input = $bindable(null) }: Props = $props();
	const max = toLocalInput(Date.now());
</script>

<Field
	label={t('backups.restore.as_of')}
	optional={!required}
	help="{t(required ? 'backups.restore.as_of_missing' : 'backups.restore.as_of_help')} {t(
		'common.zone.yours',
		{ zone: zoneName() }
	)}"
	{error}
	class="mb-4"
>
	{#snippet children(id: string)}
		<Input
			{id}
			type="datetime-local"
			{max}
			aria-invalid={!!error}
			aria-describedby={error ? `${id}-error` : undefined}
			bind:value
			bind:ref={() => input, (el) => (input = el)}
		/>
	{/snippet}
</Field>
