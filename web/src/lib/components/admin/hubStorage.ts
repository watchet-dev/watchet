// The hub bucket and the move to it in Admin → Backup storage (S14-API-6, S14-UI-1).
import type { HubBackupStorage, HubMove } from '#lib/api/types/admin.js';
import { movePercent, versioningKey } from '#lib/components/backups/targets.js';
import { t } from '#lib/i18n/index.svelte.js';
import { formatBytes } from '#lib/utils/bytes.js';
import { formatDateTime } from '#lib/utils/time.js';

type Row = { label: string; value: string; mono?: boolean };

/** Percent of the repository being copied: by bytes, by files when no byte total is known. */
export function moveCurrentPercent(c: NonNullable<HubMove['current']>): number {
	return c.bytes_total > 0
		? movePercent(c.bytes_done, c.bytes_total)
		: movePercent(c.files_done, c.files_total);
}

/** Extra rows of the backup storage card: the hub bucket, then the move when there is one. */
export function hubStorageRows(s: HubBackupStorage): Row[] {
	const rows: Row[] = [];
	const b = s.hub_bucket;
	if (b) {
		rows.push(
			{ label: t('admin.sys.bucket'), value: `${b.endpoint} / ${b.bucket}`, mono: true },
			{ label: t('admin.sys.bucket_prefix'), value: b.prefix || '—', mono: true },
			{ label: t('admin.sys.bucket_region'), value: b.region || '—', mono: true },
			{
				label: t('admin.sys.bucket_versioning'),
				value: t(`backups.target.versioning_${versioningKey(b.versioning)}`)
			},
			{
				label: t('admin.sys.bucket_lock'),
				value: b.lock_mode
					? t('admin.sys.bucket_lock_value', { mode: b.lock_mode, days: b.lock_days })
					: t('admin.sys.none')
			},
			{
				label: t('admin.sys.bucket_status'),
				value: b.error || (b.ok ? t('admin.sys.ok') : t('admin.sys.bucket_failed'))
			}
		);
	}
	const m = s.move;
	if (m) {
		rows.push({ label: t('admin.sys.move_left'), value: String(m.repos_left) });
		const c = m.current;
		if (c)
			rows.push({
				label: t('admin.sys.move_current'),
				value: t('admin.sys.move_value', {
					repo: `${c.workspace_slug} / ${c.server_name}`,
					phase: t(`admin.sys.move_phase.${c.phase}`),
					pct: moveCurrentPercent(c),
					files: `${c.files_done}/${c.files_total}`,
					bytes: `${formatBytes(c.bytes_done)} / ${formatBytes(c.bytes_total)}`
				})
			});
		if (m.error)
			rows.push({
				label: t('admin.sys.move_error'),
				value: m.error_ms != null ? `${m.error} (${formatDateTime(m.error_ms)})` : m.error
			});
	}
	return rows;
}
