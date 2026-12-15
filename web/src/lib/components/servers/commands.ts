// The command list of a server (stage-1b route 84, S1-API-13), filtered by state or by command name.
import { ws } from '#lib/api/http.js';

export type CommandFilter = { state?: string; name?: string };

export function commandsPath(slug: string, id: string, f: CommandFilter): string {
	const q = new URLSearchParams();
	if (f.state) q.set('state', f.state);
	if (f.name) q.set('name', f.name);
	const s = q.toString();
	return ws(slug, `/servers/${encodeURIComponent(id)}/commands`) + (s ? `?${s}` : '');
}
