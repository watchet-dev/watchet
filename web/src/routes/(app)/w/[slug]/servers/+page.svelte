<script lang="ts">
	import { page } from '$app/state';
	import ServersList from '#lib/components/servers/ServersList.svelte';

	const slug = $derived(page.params.slug ?? '');
</script>

{#key slug}<ServersList {slug} />{/key}
