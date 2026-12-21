// The pending storage changes of every workspace (S14-API-5), one poll for the admin menu's count and
// the Backup storage page, so an approval or a cancel on the page updates the count at once. The admin
// layout owns it: it starts the poll and the page only reads and refreshes it.
import { poll } from '#lib/api/poll.svelte.js';
import { listPendingTargets } from './backupTargets.js';

export const pendingTargets = poll((signal) => listPendingTargets(signal), 30_000);
