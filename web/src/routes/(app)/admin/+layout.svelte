<script lang="ts">
	// Hub admin pages: content only for admins; the hub enforces it anyway.
	import type { LayoutProps } from './$types';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import Shield from '@lucide/svelte/icons/shield';
	import EmptyState from '#lib/components/common/EmptyState.svelte';

	let { children }: LayoutProps = $props();
</script>

{#if auth.isAdmin}
	{@render children()}
{:else}
	<EmptyState icon={Shield} title={t('admin.only_title')} text={t('admin.only_text')} />
{/if}
