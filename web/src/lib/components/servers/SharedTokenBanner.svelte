<script lang="ts">
	// Banner of the server page while two running agents use the server's token, usually on a cloned machine (S1-GW-15).
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
</script>

<Alert.Root variant="warning">
	<Alert.Title>{t('servers.shared_token.title')}</Alert.Title>
	<Alert.Description>{t('servers.shared_token.hint')}</Alert.Description>
</Alert.Root>
