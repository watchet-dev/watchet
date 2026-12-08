// Per-browser preferences (stage-0 spec, "Theme": localStorage with try/catch). Dark only, so no
// theme here. Density is exposed as `<html data-density>` for pages that tighten their rows.
export type Density = 'comfortable' | 'compact';

const KEY = 'wt_prefs';

type Stored = {
	lastWorkspace: string | null;
	density: Density;
	sidebarCollapsed: boolean;
	/** Newest overview notice the user collapsed; a newer one shows the notices again. */
	noticesSeen: string | null;
};

function read(): Stored {
	const base: Stored = {
		lastWorkspace: null,
		density: 'comfortable',
		sidebarCollapsed: false,
		noticesSeen: null
	};
	try {
		const raw = localStorage.getItem(KEY);
		if (!raw) return base;
		const v = JSON.parse(raw) as Partial<Stored>;
		return {
			lastWorkspace: typeof v.lastWorkspace === 'string' ? v.lastWorkspace : null,
			density: v.density === 'compact' ? 'compact' : 'comfortable',
			sidebarCollapsed: v.sidebarCollapsed === true,
			noticesSeen: typeof v.noticesSeen === 'string' ? v.noticesSeen : null
		};
	} catch {
		return base;
	}
}

class Prefs {
	#s = read();
	lastWorkspace = $state<string | null>(this.#s.lastWorkspace);
	density = $state<Density>(this.#s.density);
	sidebarCollapsed = $state(this.#s.sidebarCollapsed);
	noticesSeen = $state<string | null>(this.#s.noticesSeen);

	constructor() {
		this.#apply();
	}

	setLastWorkspace(slug: string | null) {
		if (this.lastWorkspace === slug) return;
		this.lastWorkspace = slug;
		this.#save();
	}
	setDensity(d: Density) {
		this.density = d;
		this.#apply();
		this.#save();
	}
	toggleSidebar() {
		this.sidebarCollapsed = !this.sidebarCollapsed;
		this.#save();
	}
	setNoticesSeen(id: string | null) {
		this.noticesSeen = id;
		this.#save();
	}

	#apply() {
		document.documentElement.dataset.density = this.density;
	}
	#save() {
		try {
			localStorage.setItem(
				KEY,
				JSON.stringify({
					lastWorkspace: this.lastWorkspace,
					density: this.density,
					sidebarCollapsed: this.sidebarCollapsed,
					noticesSeen: this.noticesSeen
				})
			);
		} catch {
			/* private mode */
		}
	}
}

export const prefs = new Prefs();
