// How the hub's bot states read in Admin (S9-UI-3): a conflict or a refused token is a problem.
import type { HubBot } from '#lib/api/types/admin.js';
import type { Tone } from '#lib/components/common/styles.js';

export const botTone: Record<HubBot['state'], Tone> = {
	off: 'neutral',
	starting: 'info',
	ok: 'success',
	conflict: 'danger',
	unauthorized: 'danger',
	unreachable: 'warning'
};

/** States that come with a hint on what to do. */
export const botHelp: Partial<Record<HubBot['state'], string>> = {
	conflict: 'admin.bot.help.conflict',
	unauthorized: 'admin.bot.help.unauthorized',
	unreachable: 'admin.bot.help.unreachable'
};
