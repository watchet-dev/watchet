<script lang="ts">
	import { page } from '$app/state';
	import ServerPage from '#lib/components/servers/ServerPage.svelte';

	const slug = $derived(page.params.slug ?? '');
	const id = $derived(page.params.id ?? '');
</script>

{#key `${slug}/${id}`}<ServerPage {slug} {id} />{/key}
