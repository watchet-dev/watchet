// Restore commands for a snapshot and a read token (docs/backups.md, "Restore a dump").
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
	// A write-ahead log left by the app would be replayed over the restored file. The PowerShell pattern is silent about
	// files that do not exist and shows an error for one that cannot be removed, as `rm -f` does.
	return shell === 'bash'
		? `rm -f <path>-wal <path>-shm <path>-journal\ncp ${fileName} <path>`
		: `Remove-Item <path>-* -Include *-wal, *-shm, *-journal\nCopy-Item ${fileName} <path>`;
}

/**
 * The "as of" time a restore starts with (S5-TOK-5). A present snapshot reads the live repository.
 * One whose file is gone is readable only through a point-in-time token: its files were all in
 * place by the time the hub got the agent's report, so the default is the next whole minute (the
 * date-time input has minutes only).
 */
export const defaultAsOf = (s: Snapshot): number | null =>
	s.present ? null : Math.ceil(s.received_ms / 60_000) * 60_000;

export const RESTIC_INSTALL = 'https://restic.readthedocs.io/en/stable/020_installation.html';
