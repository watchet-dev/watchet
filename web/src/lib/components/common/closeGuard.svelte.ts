// Asks before a dialog or sheet whose form holds unsaved input closes (docs/design/app.md "Dialogs").
// Escape, a click outside and the close button reach `set` through the root's `bind:open`; Cancel
// calls `request`. A successful submit writes `open` itself and closes without asking.
export class CloseGuard {
	/** The confirmation ("Close the form?") is open. */
	asking = $state(false);
	readonly #dirty: () => boolean;
	readonly #setOpen: (open: boolean) => void;

	constructor(dirty: () => boolean, setOpen: (open: boolean) => void) {
		this.#dirty = dirty;
		this.#setOpen = setOpen;
	}

	/** Closes at once when nothing changed, otherwise opens the confirmation. */
	request = () => {
		if (this.#dirty()) this.asking = true;
		else this.#setOpen(false);
	};

	/** The setter of the dialog root's `bind:open`. */
	set = (open: boolean) => (open ? this.#setOpen(true) : this.request());

	/** "Close" in the confirmation: the form closes and its input is dropped. */
	discard = () => {
		this.asking = false;
		this.#setOpen(false);
	};
}
