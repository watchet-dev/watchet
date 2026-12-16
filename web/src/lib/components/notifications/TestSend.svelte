<script lang="ts">
	// "Send test" with the result inline; rate limited by the hub (10 per minute).
	import CircleCheck from '@lucide/svelte/icons/circle-check';
	import CircleX from '@lucide/svelte/icons/circle-x';
	import { api } from '#lib/api/http.js';
	import type { ChannelTest } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { deliveryError } from './deliveryErrors.js';
	import { alertsPath } from './scope.js';

	type Props = { slug: string | null; channelId: string; size?: 'sm' | 'default' };
	let { slug, channelId, size = 'sm' }: Props = $props();

	let pending = $state(false);
	let result = $state<{ ok: boolean; text: string } | null>(null);

	async function handleTest() {
		pending = true;
		result = null;
		try {
			const r = await api.post<ChannelTest>(alertsPath(slug, `/channels/${channelId}/test`));
			result = { ok: r.ok, text: r.ok ? t('notifications.test.ok') : deliveryError(r.error ?? '') };
		} catch (e) {
			result = { ok: false, text: errorMessage(e) };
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
		<span
			role="status"
			class="inline-flex min-w-0 items-center gap-1 text-xs {result.ok
				? 'text-success'
				: 'text-danger'}"
			title={result.text}
		>
			{#if result.ok}<CircleCheck class="size-3.5 shrink-0" />{:else}<CircleX
					class="size-3.5 shrink-0"
				/>{/if}
			<span class="truncate">{result.text}</span>
		</span>
	{/if}
</span>
