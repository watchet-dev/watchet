<script lang="ts">
	// Hub admin pages: content only for admins; the hub enforces it anyway.
	import type { LayoutProps } from './$types';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import Shield from '@lucide/svelte/icons/shield';
	import Empty from '#lib/components/settings/Empty.svelte';
	import Toaster from '#lib/components/settings/Toaster.svelte';

	let { children }: LayoutProps = $props();
</script>

{#if auth.isAdmin}
	{@render children()}
	<Toaster />
{:else}
	<Empty icon={Shield} title={t('admin.only_title')} text={t('admin.only_text')} />
{/if}
