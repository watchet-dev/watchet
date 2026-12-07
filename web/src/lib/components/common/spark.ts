// SVG paths for Sparkline: one line path with gaps at null values and an area path under each run.
/** With `top` the scale is fixed to 0..top (shared across rows); otherwise min..max of the data. */
export function sparkPath(values: (number | null)[], w: number, h: number, top?: number) {
	const nums = values.filter((v): v is number => v !== null && Number.isFinite(v));
	if (nums.length === 0) return { line: '', area: '', last: null };
	const min = top != null ? 0 : Math.min(...nums);
	const max = top != null ? Math.max(top, 1) : Math.max(...nums);
	const span = max - min || 1;
	const pad = 1;
	const step = values.length > 1 ? w / (values.length - 1) : 0;
	const y = (v: number) => (pad + (h - 2 * pad) * (1 - (Math.min(v, max) - min) / span)).toFixed(1);
	let last: [number, number] | null = null;

	let line = '';
	let area = '';
	let run: string[] = [];
	let runStart = 0;
	const flush = (endX: number) => {
		if (run.length === 0) return;
		line += 'M' + run.join('L');
		area += `M${runStart.toFixed(1)},${h}L${run.join('L')}L${endX.toFixed(1)},${h}Z`;
		run = [];
	};
	values.forEach((v, i) => {
		const x = values.length > 1 ? i * step : w / 2;
		if (v === null || !Number.isFinite(v)) {
			flush((i - 1) * step);
			return;
		}
		if (run.length === 0) runStart = x;
		run.push(`${x.toFixed(1)},${y(v)}`);
		last = [x, Number(y(v))];
	});
	flush(values.length > 1 ? (values.length - 1) * step : w / 2);
	return { line, area, last };
}
