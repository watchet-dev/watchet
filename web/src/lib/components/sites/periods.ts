// Periods the user can pick for the uptime bars and the latency sparklines, within the hub's
// bounds: `days` 1–90 (route 99, S2-API-19), `hours` 1–168 (S2-API-10).

export const BAR_RANGES = ['7d', '30d', '90d'] as const;
export type BarRange = (typeof BAR_RANGES)[number];
export const barDays: Record<BarRange, number> = { '7d': 7, '30d': 30, '90d': 90 };

export const TREND_RANGES = ['24h', '7d'] as const;
export type TrendRange = (typeof TREND_RANGES)[number];
export const trendHours: Record<TrendRange, number> = { '24h': 24, '7d': 168 };
