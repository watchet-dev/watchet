<script lang="ts">
	// Admin → Settings → Email (S15-UI-3): the SMTP form and, once a server is saved, the test email.
	import { api } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { SMTPSettings } from '#lib/api/types/admin.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import Skeleton from '#lib/components/common/Skeleton.svelte';
	import EmailForm from './EmailForm.svelte';
	import EmailTest from './EmailTest.svelte';

	const smtp = poll((signal) => api.get<SMTPSettings>('/hub/smtp', { signal }));
	$effect(() => smtp.start());
</script>

{#if smtp.error && !smtp.data}
	<ErrorState error={smtp.error} scope="admin.smtp" onretry={smtp.refresh} />
{:else if !smtp.data}
	<Skeleton rows={4} height={56} />
{:else}
	<EmailForm settings={smtp.data} onsaved={smtp.refresh} />
	{#if smtp.data.host}<EmailTest />{/if}
{/if}
