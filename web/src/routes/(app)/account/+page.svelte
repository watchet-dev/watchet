<script lang="ts">
	// Account (stage-0 spec, `/account` row): Profile, Sessions, Appearance. Dark only, so no theme.
	import { t } from '#lib/i18n/index.svelte.js';
	import PageHeader from '#lib/components/common/PageHeader.svelte';
	import Profile from './Profile.svelte';
	import Password from './Password.svelte';
	import Sessions from './Sessions.svelte';
	import Appearance from './Appearance.svelte';
</script>

<PageHeader title={t('account.title')} subtitle={t('account.subtitle')} />

<div class="grid max-w-[47.5rem] gap-5">
	<Profile />
	<Password />
	<Sessions />
	<Appearance />
</div>
