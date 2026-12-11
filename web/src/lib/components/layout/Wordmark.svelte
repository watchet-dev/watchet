<script lang="ts">
	import type { ClassValue } from 'svelte/elements';

	// The wordmark of docs/brand/watchet-wordmark.svg: the logo's W, its right arm raised into a pulse line
	// over "atchet". Coordinates are logo units, 193.06 per em (cap height 0.72em = 139 units); the letter
	// positions were measured in Manrope 700 with -0.02em tracking. compact shows the logo itself
	// (docs/brand/watchet-logo.svg) for the collapsed sidebar.
	let { compact = false, class: className }: { compact?: boolean; class?: ClassValue } = $props();

	const id = $props.id();
	const mark =
		'M16 46H34C47 46 53 46 60 46C70 46 75 54 79 65C91 98 93 145 108 145C120 145 134 54 148 -2C153 -22 159 -31 168 -30C179 -29 184 -10 188 10C197 63 198 151 214 151C230 151 246 100 258 40C264 10 274 -10 296 -10H302V6H298C284 6 278 18 274 42C262 110 244 185 213 185C193 185 179 162 171 87C167 50 165 19 160 29C150 57 132 181 103 181C74 181 67 106 50 76C44 65 39 62 28 62H16A8 8 0 0 1 16 46Z';
	const logo =
		'M16 46H34C47 46 53 46 60 46C70 46 75 54 79 65C91 98 93 145 108 145C120 145 134 54 148 -2C153 -22 159 -31 168 -30C179 -29 184 -10 188 10C197 63 198 151 214 151C230 151 249 106 263 69C270 50 281 46 300 46H324A8 8 0 0 1 324 62H302C291 62 286 65 282 78C270 121 244 185 213 185C193 185 179 162 171 87C167 50 165 19 160 29C150 57 132 181 103 181C74 181 67 106 50 76C44 65 39 62 28 62H16A8 8 0 0 1 16 46Z';
	const pulse = 'M298 -2H394.6L416.6 -52L438.6 24L454.6 -2H712.4L734.4 -52L756.4 24L772.4 -2H934.4';
</script>

<span class={['inline-flex', className]}>
	<svg
		viewBox={compact ? '8 -32 324 218' : '8 -64 932 249'}
		class="h-[1.29em] w-auto overflow-visible"
		style:aspect-ratio={compact ? '324 / 218' : '932 / 249'}
		role="img"
		aria-label="Watchet"
	>
		<defs>
			<linearGradient id="{id}-mark" x1="0" y1="0" x2="340" y2="0" gradientUnits="userSpaceOnUse">
				<stop offset="0" stop-color="#29ea9e" />
				<stop offset="0.1676" stop-color="#29ea9e" />
				<stop offset="0.3029" stop-color="#0091ff" />
				<stop offset="0.3471" stop-color="#0091ff" />
				<stop offset="0.4441" stop-color="#ff5a5f" />
				<stop offset="0.5324" stop-color="#ff5a5f" />
				<stop offset="0.6353" stop-color="#f08a3c" />
				<stop offset="0.6912" stop-color="#f08a3c" />
				<stop offset="0.8294" stop-color="#29ea9e" />
				<stop offset="1" stop-color="#29ea9e" />
			</linearGradient>
			<linearGradient
				id="{id}-pulse"
				x1="298"
				y1="0"
				x2="934.4"
				y2="0"
				gradientUnits="userSpaceOnUse"
			>
				<stop offset="0" stop-color="#29ea9e" />
				<stop offset="0.6" stop-color="#29ea9e" />
				<stop offset="1" stop-color="#29ea9e" stop-opacity="0" />
			</linearGradient>
		</defs>
		{#if compact}
			<path d={logo} fill="url(#{id}-mark)" />
		{:else}
			<path d={mark} fill="url(#{id}-mark)" />
			<path
				d={pulse}
				fill="none"
				stroke="url(#{id}-pulse)"
				stroke-width="16"
				stroke-linejoin="round"
			/>
			<text
				x="284"
				y="185"
				font-size="193.06"
				font-weight="700"
				letter-spacing="-3.86"
				fill="currentColor"
				aria-hidden="true"
			>
				atchet
			</text>
		{/if}
	</svg>
</span>
