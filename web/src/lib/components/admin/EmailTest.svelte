<script lang="ts">
	// Send test email (S15-SMTP-2, S15-UI-3): the test notification to one address through the
	// saved settings; the result shows inline, known mail errors translated.
	import CircleCheck from '@lucide/svelte/icons/circle-check';
	import CircleX from '@lucide/svelte/icons/circle-x';
	import { api } from '#lib/api/http.js';
	import type { ChannelTest } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Field from '#lib/components/common/Field.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { deliveryError } from '#lib/components/notifications/deliveryErrors.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { smtpErrors } from './smtp.js';

	let to = $state(auth.me?.user.email ?? '');
	let pending = $state(false);
	// The raw outcome; its text is chosen at render, so it follows a language switch.
	let result = $state<{ ok: boolean; error: string; failure?: unknown } | null>(null);
	const text = $derived(
		!result
			? ''
			: result.ok
				? t('admin.smtp.test_ok')
				: result.failure
					? (smtpErrors(result.failure).form ?? '')
					: deliveryError(result.error)
	);

	async function handleTest(e: SubmitEvent) {
		e.preventDefault();
		pending = true;
		result = null;
		try {
			const r = await api.post<ChannelTest>('/hub/smtp/test', { to: to.trim() });
			result = { ok: r.ok, error: r.error ?? '' };
		} catch (err) {
			result = { ok: false, error: '', failure: err };
		} finally {
			pending = false;
		}
	}
</script>

<form class="mt-6 space-y-2 border-t border-line pt-5" onsubmit={handleTest} novalidate>
	<Field id="smtp-test-to" label={t('admin.smtp.test_to')} help={t('admin.smtp.test_help')}>
		<div class="flex gap-3">
			<Input
				id="smtp-test-to"
				type="email"
				class="max-w-[20rem]"
				bind:value={to}
				maxlength={254}
				placeholder="you@example.com"
			/>
			<Button type="submit" variant="outline" loading={pending} disabled={!to.trim()}>
				{t('admin.smtp.test')}
			</Button>
		</div>
	</Field>
	{#if result}
		<p
			role="status"
			class="flex items-start gap-1.5 text-[0.8125rem] {result.ok ? 'text-success' : 'text-danger'}"
		>
			{#if result.ok}<CircleCheck class="mt-0.5 size-4 shrink-0" />{:else}<CircleX
					class="mt-0.5 size-4 shrink-0"
				/>{/if}
			<span class="break-words">{text}</span>
		</p>
	{/if}
</form>
