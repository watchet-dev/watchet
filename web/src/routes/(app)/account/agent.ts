// A readable "Browser on OS" from a User-Agent string; the raw string when nothing matches.

// Checked in order: Edge and Opera also carry "Chrome", Chrome also carries "Safari".
const BROWSERS: [RegExp, string][] = [
	[/Edg\//, 'Edge'],
	[/OPR\//, 'Opera'],
	[/Firefox\//, 'Firefox'],
	[/Chrome\//, 'Chrome'],
	[/Safari\//, 'Safari']
];
// Android before Linux, iPhone/iPad before Mac OS (iOS agents say "like Mac OS X").
const SYSTEMS: [RegExp, string][] = [
	[/Android/, 'Android'],
	[/iPhone|iPad/, 'iOS'],
	[/Windows/, 'Windows'],
	[/Mac OS X|Macintosh/, 'macOS'],
	[/Linux/, 'Linux']
];

export function describeAgent(ua: string): string {
	const b = BROWSERS.find(([re]) => re.test(ua))?.[1];
	const os = SYSTEMS.find(([re]) => re.test(ua))?.[1];
	if (b && os) return `${b} · ${os}`;
	return b ?? os ?? (ua || '—');
}
