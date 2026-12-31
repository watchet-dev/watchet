<script lang="ts">
	// Drawer with the history of one container (S25-CH-5). With the history of the server off it says so, and still
	// draws what an earlier time left.
	import { ws } from '#lib/api/http.js';
	import type { Container, Server } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import Sheet from '#lib/components/common/Sheet.svelte';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import ContainerCharts from './ContainerCharts.svelte';
	import RangePicker from './RangePicker.svelte';
	import { DEFAULT_VIEW, type View } from './range.js';

	type Props = { open: boolean; slug: string; server: Server; container: Container };
	let { open = $bindable(), slug, server, container }: Props = $props();

	let view = $state<View>(DEFAULT_VIEW);
</script>

<Sheet bind:open title={container.name} description={container.image}>
	<div class="space-y-4">
		{#if !server.docker_history}
			<Alert.Root>
				<Alert.Description>{t('servers.containers.history_off')}</Alert.Description>
				{#if auth.can(slug, 'servers.manage')}
					<Button
						class="mt-2 w-fit"
						size="sm"
						variant="outline"
						href={ws(slug, `/servers/${server.id}?tab=settings`)}
						onclick={() => (open = false)}
					>
						{t('servers.containers.history_settings')}
					</Button>
				{/if}
			</Alert.Root>
		{/if}
		<RangePicker bind:view />
		{#key view}
			<ContainerCharts {slug} id={server.id} {container} {view} recording={server.docker_history} />
		{/key}
	</div>
</Sheet>
