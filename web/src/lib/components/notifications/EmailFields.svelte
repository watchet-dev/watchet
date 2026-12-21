<script lang="ts">
	// Email fields (S15-MAIL-1, S15-UI-2): up to 10 recipients, separated by commas or new lines.
	import { t } from '#lib/i18n/index.svelte.js';
	import Field from '#lib/components/common/Field.svelte';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import type { ChannelDraft, ChannelErrors } from './channel.js';

	type Props = { draft: ChannelDraft; errors: ChannelErrors };
	let { draft = $bindable(), errors }: Props = $props();

	const example = 'ops@example.com\noncall@example.com';
</script>

<Field
	id="ch-to"
	label={t('notifications.field.to')}
	help={t('notifications.field.to_help')}
	error={errors.to}
>
	<Textarea
		id="ch-to"
		class="min-h-20 font-mono text-[0.8125rem]"
		bind:value={draft.to}
		required
		placeholder={example}
		aria-invalid={!!errors.to}
		aria-describedby={errors.to ? 'ch-to-error' : undefined}
	></Textarea>
</Field>
