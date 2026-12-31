// uPlot options for TimeChart, styled per docs/design/app.md "Charts (uPlot)": transparent canvas,
// horizontal grid only, no axis lines, 1.5 px series, area fill for a single series, dashed
// threshold line, gaps break the line and a value between two gaps is a dot.
import type uPlot from 'uplot';

export const CHART = ['#0091ff', '#29ea9e', '#9e77dc', '#d1649c', '#9d9f9d'];
const MUTED = '#858785';
const GRID = '#ffffff0f';
const WARNING = '#d47027';

/** The root font size over 16: 1.25 on wide screens (app.css scales the UI there), else 1. */
export function uiScale(): number {
	return parseFloat(getComputedStyle(document.documentElement).fontSize) / 16 || 1;
}

/** The axis font at the current UI scale, times `ratio` for a raw canvas context. */
export function chartFont(ratio = 1): string {
	return `${11 * uiScale() * ratio}px "JetBrains Mono", ui-monospace, monospace`;
}

export type ChartSeries = {
	label: string;
	values: (number | null)[];
	color: string;
	/** Drawn dashed: a line after the fifth repeats a color of the palette. */
	dashed?: boolean;
	/** Index of the series this one is the upper band of (drawn as a fill, not a line). */
	bandOf?: number;
};

export type Threshold = {
	value: number;
	label: string;
	/** The label at the left edge, so that two close lines do not write over each other. */
	left?: boolean;
};

export type ChartOpts = {
	width: number;
	height: number;
	series: ChartSeries[];
	fmt: (v: number) => string;
	yMax?: number;
	thresholds: Threshold[];
	onCursor: (u: uPlot) => void;
};

function areaFill(color: string) {
	return (u: uPlot) => {
		const g = u.ctx.createLinearGradient(0, u.bbox.top, 0, u.bbox.top + u.bbox.height);
		g.addColorStop(0, `${color}29`);
		g.addColorStop(1, `${color}00`);
		return g;
	};
}

function drawThreshold(th: Threshold) {
	return (u: uPlot) => {
		const y = u.valToPos(th.value, 'y', true);
		if (y < u.bbox.top || y > u.bbox.top + u.bbox.height) return;
		const ctx = u.ctx;
		ctx.save();
		ctx.strokeStyle = WARNING;
		ctx.lineWidth = devicePixelRatio;
		ctx.setLineDash([4 * devicePixelRatio, 4 * devicePixelRatio]);
		ctx.beginPath();
		ctx.moveTo(u.bbox.left, y);
		ctx.lineTo(u.bbox.left + u.bbox.width, y);
		ctx.stroke();
		ctx.setLineDash([]);
		ctx.fillStyle = WARNING;
		ctx.font = chartFont(devicePixelRatio);
		ctx.textAlign = th.left ? 'left' : 'right';
		ctx.fillText(th.label, u.bbox.left + (th.left ? 0 : u.bbox.width), y - 4 * devicePixelRatio);
		ctx.restore();
	};
}

/** Width of the value axis for its labels, before the UI scale: a character of the 11px font is 6.6px wide. */
export function axisWidth(labels: string[] | null): number {
	const longest = Math.max(0, ...(labels ?? []).map((l) => l.length));
	return Math.max(56, Math.ceil(longest * 6.6) + 8);
}

/** Indexes of the values with a gap on both sides: a line needs two points, so these are drawn as dots. */
export function lonePoints(values: ArrayLike<number | null | undefined>): number[] | null {
	const out: number[] = [];
	for (let i = 0; i < values.length; i++) {
		if (values[i] != null && values[i - 1] == null && values[i + 1] == null) out.push(i);
	}
	return out.length ? out : null;
}

/** Height of the strip above the plot area where the hover label sits. */
const HOVER_STRIP = 30;

export function chartOptions(o: ChartOpts): uPlot.Options {
	const lines = o.series.filter((s) => s.bandOf == null).length;
	const bands: uPlot.Band[] = [];
	const series: uPlot.Series[] = [{}];
	o.series.forEach((s, i) => {
		if (s.bandOf != null) {
			bands.push({ series: [i + 1, s.bandOf + 1], fill: `${s.color}24` });
			series.push({ label: s.label, stroke: 'transparent', width: 0, points: { show: false } });
			return;
		}
		series.push({
			label: s.label,
			stroke: s.color,
			width: 1.5,
			dash: s.dashed ? [6, 4] : undefined,
			fill: lines === 1 ? areaFill(s.color) : undefined,
			points: {
				show: false,
				filter: (u, si) => lonePoints(u.data[si]),
				size: 4,
				fill: s.color
			},
			spanGaps: false
		});
	});
	const axis = {
		stroke: MUTED,
		font: chartFont(),
		ticks: { show: false },
		border: { show: false }
	};
	return {
		width: o.width,
		height: o.height,
		series,
		bands,
		legend: { show: false },
		// The top strip holds the hover label (TimeChart), so it never covers a line.
		padding: [HOVER_STRIP, 8, 0, 0],
		cursor: {
			points: { size: 6, width: 2, stroke: '#080908' },
			drag: { x: false, y: false }
		},
		scales: {
			x: { time: true },
			y: { range: (_u, _min, max) => [0, o.yMax ?? (max > 0 ? max * 1.1 : 1)] }
		},
		axes: [
			{ ...axis, grid: { show: false } },
			{
				...axis,
				size: (_u, labels: string[] | null) => axisWidth(labels) * uiScale(),
				grid: { stroke: GRID, width: 1 },
				values: (_u, splits) => splits.map((v) => o.fmt(v)),
				splits: (_u, _ax, min, max) => [0, 1, 2, 3, 4].map((i) => min + ((max - min) * i) / 4)
			}
		],
		hooks: {
			draw: o.thresholds.map(drawThreshold),
			setCursor: [o.onCursor]
		}
	};
}

/** uPlot data: x in seconds, then one array per series. */
export const chartData = (ts: number[], series: ChartSeries[]): uPlot.AlignedData => [
	ts.map((t) => t / 1000),
	...series.map((s) => s.values)
];
