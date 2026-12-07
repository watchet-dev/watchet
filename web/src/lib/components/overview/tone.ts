// Status tones of DESIGN.md "Status" as Tailwind classes, so dynamic classes stay visible to Tailwind.
export type Tone = 'success' | 'danger' | 'warning' | 'info' | 'neutral';

export const toneText: Record<Tone, string> = {
	success: 'text-success',
	danger: 'text-danger',
	warning: 'text-warning',
	info: 'text-info',
	neutral: 'text-text-tertiary'
};

export const toneBg: Record<Tone, string> = {
	success: 'bg-success',
	danger: 'bg-danger',
	warning: 'bg-warning',
	info: 'bg-info',
	neutral: 'bg-neutral'
};

export const toneBadge: Record<Tone, string> = {
	success: 'bg-success-tint border-success-edge text-success',
	danger: 'bg-danger-tint border-danger-edge text-danger',
	warning: 'bg-warning-tint border-warning-edge text-warning',
	info: 'bg-info-tint border-info-edge text-info',
	neutral: 'bg-neutral-tint border-neutral-edge text-text-tertiary'
};

/** Icon tile behind a status icon (tinted square). */
export const toneTile: Record<Tone, string> = {
	success: 'bg-success-tint text-success',
	danger: 'bg-danger-tint text-danger',
	warning: 'bg-warning-tint text-warning',
	info: 'bg-info-tint text-info',
	neutral: 'bg-neutral-tint text-text-tertiary'
};

export const severityTone = (s: string): Tone =>
	s === 'critical' ? 'danger' : s === 'warning' ? 'warning' : 'info';

/** Raw token values, for CSS that mixes the color (dot halos). Mirrors app.css. */
export const toneHex: Record<Tone, string> = {
	success: '#00aa6f',
	danger: '#dc655f',
	warning: '#d47027',
	info: '#3a93e6',
	neutral: '#686968'
};
