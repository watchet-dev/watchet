// The user's sidebar menu (S0-NAV-1): kept in the account, applied at once and saved in the background.
import type { NavLayout } from '#lib/api/types/core.js';
import { toast } from '#lib/components/common/toast.js';
import { STANDARD, withHidden } from '#lib/components/layout/nav-layout.js';
import { t } from '#lib/i18n/index.svelte.js';
import { errorMessage } from '#lib/utils/errors.js';
import { latest } from '#lib/utils/latest.js';
import { auth } from './auth.svelte.js';

class NavMenu {
	/** What the hub does not have yet; dropped when it is saved or refused, which shows the stored menu. */
	#unsaved = $state.raw<NavLayout | null>(null);
	/** Messages about changes the hub does not have yet; a failed save closes them. */
	#undos: (string | number)[] = [];
	layout = $derived<NavLayout>(this.#unsaved ?? auth.me?.user.nav ?? STANDARD);

	#send = latest(
		(nav: NavLayout) => auth.setNav(nav),
		(error) => {
			this.#unsaved = null;
			if (error) {
				this.#undos.forEach(toast.dismiss);
				toast.error(t('shell.nav.save_failed'), errorMessage(error));
			}
			this.#undos = [];
		}
	);

	save(layout: NavLayout) {
		this.#unsaved = layout;
		this.#send(layout);
	}

	/** Saves a change with a message that can take it back. */
	saveWithUndo(layout: NavLayout, text: string, undo: () => void) {
		this.save(layout);
		this.#undos.push(toast.undo(text, t('shell.nav.undo'), undo));
	}

	setHidden(id: string, hidden: boolean) {
		this.save(withHidden(this.layout, id, hidden));
	}
}

export const navMenu = new NavMenu();
