// The one-line result of "Check now" from the sites list (status code, latency, error).
import type { CheckResult } from '#lib/api/types/sites.js';
import { reasonText } from './conditions.js';
import { latency } from './format.js';

export function checkDetail(r: CheckResult): string {
	const parts: string[] = [];
	if (r.status_code) parts.push(`HTTP ${r.status_code}`);
	if (r.latency_ms != null) parts.push(latency(r.latency_ms));
	if (r.error) parts.push(reasonText(r.error));
	return parts.join(' · ');
}
