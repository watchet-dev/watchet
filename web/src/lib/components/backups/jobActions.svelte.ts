// Run now and the enabled toggle, shared by the list row and the job page.
import type { Job } from '#lib/api/types/backups.js';
import { t } from '#lib/i18n/index.svelte.js';
import { patchJob, runNow } from './data.js';
import { jobName, requestId } from './format.js';
import { errorMessage } from '#lib/utils/errors.js';

export function useJobActions(
	slug: () => string,
	onChanged: () => void,
	onNotice: (text: string, ok: boolean) => void
) {
	let running = $state(false);
	let busy = $state(false);
	// One key per click: a retry of the same click (network error) is not a second run.
	let key = '';

	return {
		get running() {
			return running;
		},
		get busy() {
			return busy;
		},
		async run(job: Job) {
			running = true;
			try {
				key ||= requestId();
				await runNow(slug(), job.id, key);
				key = '';
				onNotice(t('backups.run_started', { name: jobName(job) }), true);
				onChanged();
			} catch (e) {
				onNotice(errorMessage(e, 'backups'), false);
			} finally {
				running = false;
			}
		},
		async setEnabled(job: Job, enabled: boolean) {
			busy = true;
			try {
				await patchJob(slug(), job.id, { enabled });
				onChanged();
			} catch (e) {
				onNotice(errorMessage(e, 'backups'), false);
			} finally {
				busy = false;
			}
		}
	};
}
