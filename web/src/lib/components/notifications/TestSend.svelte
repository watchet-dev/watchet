<script lang="ts">
	// "Send test" with the result inline; rate limited by the hub (10 per minute).
	import CircleCheck from '@lucide/svelte/icons/circle-check';
	import CircleX from '@lucide/svelte/icons/circle-x';
	import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
	import { api } from '#lib/api/http.js';
	import type { ChannelTest } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { deliveryError } from './deliveryErrors.js';
	import { alertsPath } from './scope.js';

	type Props = {
		slug: string | null;
		channelId: string;
		size?: 'sm' | 'default';
		/** The hub sent or tried to: the status of the channel changed. */
		ontested?: () => void;
	};
	let { slug, channelId, size = 'sm', ontested }: Props = $props();

	let pending = $state(false);
	// The raw outcome; its text is chosen at render, so it follows a language switch.
	let result = $state<{ ok: boolean; error: string; failure?: unknown } | null>(null);
	const text = $derived(
		!result
			? ''
			: result.failure
				? errorMessage(result.failure)
				: result.error || !result.ok
					? deliveryError(result.error)
					: t('notifications.test.ok')
	);
	// An error of a sent message is a note, such as an address the mail server refused.
	const tone = $derived(
		!result?.ok ? 'text-danger' : result.error ? 'text-warning' : 'text-success'
	);

	async function handleTest() {
		pending = true;
		result = null;
		try {
			const r = await api.post<ChannelTest>(alertsPath(slug, `/channels/${channelId}/test`));
			result = { ok: r.ok, error: r.error ?? '' };
			ontested?.();
		} catch (e) {
			result = { ok: false, error: '', failure: e };
		} finally {
			pending = false;
		}
	}
</script>

<span class="inline-flex min-w-0 items-center gap-2">
	<Button variant="outline" {size} loading={pending} onclick={handleTest}>
		{t('notifications.test.send')}
	</Button>
	{#if result}
		<span role="status" class="inline-flex min-w-0 items-center gap-1 text-xs {tone}" title={text}>
			{#if !result.ok}<CircleX class="size-3.5 shrink-0" />
			{:else if result.error}<TriangleAlert class="size-3.5 shrink-0" />
			{:else}<CircleCheck class="size-3.5 shrink-0" />{/if}
			<span class="truncate">{text}</span>
		</span>
	{/if}
</span>
