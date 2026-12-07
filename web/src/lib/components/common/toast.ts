// Toasts (docs/design/app.md "Toasts") through svelte-sonner, rendered once by <Toaster /> in the
// app shell: success and info close after 5 s, errors stay until closed.
import { toast as sonner } from 'svelte-sonner';

export const toast = {
	success: (title: string, text?: string) => sonner.success(title, { description: text }),
	info: (title: string, text?: string) => sonner.info(title, { description: text }),
	error: (title: string, text?: string) =>
		sonner.error(title, { description: text, duration: Number.POSITIVE_INFINITY })
};
