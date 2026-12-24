// Toasts (docs/design/app.md "Toasts") through svelte-sonner, rendered once by <Toaster /> in the
// app shell: success and info close after 5 s, errors stay until closed.
import { toast as sonner } from 'svelte-sonner';

export const toast = {
	success: (title: string, text?: string) => sonner.success(title, { description: text }),
	/** Success with a button that takes the action back; returns the id for `dismiss`. */
	undo: (title: string, label: string, onclick: () => void) =>
		sonner.success(title, { action: { label, onClick: onclick } }),
	info: (title: string, text?: string) => sonner.info(title, { description: text }),
	error: (title: string, text?: string) =>
		sonner.error(title, { description: text, duration: Number.POSITIVE_INFINITY }),
	dismiss: (id: string | number) => sonner.dismiss(id)
};
