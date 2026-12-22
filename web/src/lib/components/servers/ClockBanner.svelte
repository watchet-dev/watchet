<script lang="ts">
	// Banner of the server page while the hub discards the server's samples because its clock is wrong (S3-ING-11).
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { duration } from './format.js';

	type Props = { skew: number };
	let { skew }: Props = $props();
	const side = $derived(skew > 0 ? 'ahead' : 'behind');
</script>

<Alert.Root variant="warning">
	<Alert.Title>
		{t(`servers.clock.${side}`, { d: duration(Math.abs(skew)) })}
	</Alert.Title>
	<Alert.Description>{t('servers.clock.hint')}</Alert.Description>
</Alert.Root>
