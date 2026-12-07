<script lang="ts">
	import { toneBg, toneText, type Tone } from './format.js';

	type Props = { tone: Tone; pulse?: boolean };
	let { tone, pulse = false }: Props = $props();
</script>

<!-- The halo takes currentColor, so the text color is the status color too. -->
<span
	class="inline-block size-2 shrink-0 rounded-full {toneBg[tone]} {toneText[tone]}"
	class:animate-pulse={pulse && (tone === 'danger' || tone === 'warning')}
	style="box-shadow: 0 0 0 3px color-mix(in srgb, currentColor 20%, transparent)"
></span>
