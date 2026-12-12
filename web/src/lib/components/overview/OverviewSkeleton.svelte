<script lang="ts">
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
</script>

<div class="grid grid-cols-[minmax(0,1fr)_21.25rem] gap-6">
	<div class="space-y-6">
		<Skeleton class="h-24 rounded-xl" />
		<Skeleton class="h-80 rounded-xl" />
	</div>
	<div class="space-y-6">
		<Skeleton class="h-44 rounded-xl" />
		<Skeleton class="h-44 rounded-xl" />
		<Skeleton class="h-36 rounded-xl" />
	</div>
</div>
