// Restore commands of stage-5-backups.md §8 for a snapshot and a read token.
import type { ReadToken, Snapshot } from '#lib/api/types/backups.js';

export type Shell = 'bash' | 'powershell';
export type DbKind = 'postgres' | 'mysql' | 'sqlite';

/** The dump format follows the file the agent wrote: `<name>.dump`, `<name>.sql`, `<name>.sqlite`. */
export function dbKind(fileName: string): DbKind | null {
	if (fileName.endsWith('.dump')) return 'postgres';
	if (fileName.endsWith('.sql')) return 'mysql';
	if (fileName.endsWith('.sqlite') || fileName.endsWith('.db')) return 'sqlite';
	return null;
}

const bashQuote = (s: string) => `'${s.replaceAll("'", `'\\''`)}'`;
const psQuote = (s: string) => `'${s.replaceAll("'", "''")}'`;

/** The fetch step: environment and the `restic dump` of the snapshot's file. */
export function fetchCommands(shell: Shell, token: ReadToken, snap: Snapshot): string {
	const repo = `rest:${token.repo_url}`;
	const file = snap.file_name;
	if (shell === 'bash')
		return [
			`export RESTIC_REPOSITORY=${bashQuote(repo)}`,
			`export RESTIC_REST_USERNAME=${bashQuote(token.username)} RESTIC_REST_PASSWORD=${bashQuote(token.token)}`,
			`restic --no-lock dump ${snap.short_id} ${bashQuote('/' + file)} > ${bashQuote(file)}`
		].join('\n');
	return [
		`$env:RESTIC_REPOSITORY = ${psQuote(repo)}`,
		`$env:RESTIC_REST_USERNAME = ${psQuote(token.username)}; $env:RESTIC_REST_PASSWORD = ${psQuote(token.token)}`,
		`restic --no-lock dump ${snap.short_id} ${psQuote('/' + file)} --target ${psQuote(file)}`
	].join('\n');
}

/** The database step; the target names are placeholders the developer replaces. */
export function dbCommand(shell: Shell, kind: DbKind, fileName: string): string {
	if (kind === 'postgres') return `pg_restore -d <newdb> ${fileName}`;
	if (kind === 'mysql')
		// PowerShell has no `<` input redirection.
		return shell === 'bash'
			? `mysql <newdb> < ${fileName}`
			: `cmd.exe /c 'mysql <newdb> < ${fileName}'`;
	return shell === 'bash' ? `cp ${fileName} <path>` : `Copy-Item ${fileName} <path>`;
}

export const RESTIC_INSTALL = 'https://restic.readthedocs.io/en/stable/020_installation.html';
