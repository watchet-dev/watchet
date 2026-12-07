// Toasts (docs/design/app.md, "Toasts"): success and info close after 5 s, errors stay.
export type ToastTone = 'success' | 'error' | 'info';
export type Toast = { id: number; tone: ToastTone; title: string; text?: string };

class Toasts {
	items = $state<Toast[]>([]);
	#next = 1;

	push(tone: ToastTone, title: string, text?: string) {
		const id = this.#next++;
		this.items = [...this.items, { id, tone, title, text }];
		if (tone !== 'error') setTimeout(() => this.dismiss(id), 5000);
	}
	dismiss(id: number) {
		this.items = this.items.filter((x) => x.id !== id);
	}
}

export const toasts = new Toasts();
export const toast = {
	success: (title: string, text?: string) => toasts.push('success', title, text),
	error: (title: string, text?: string) => toasts.push('error', title, text),
	info: (title: string, text?: string) => toasts.push('info', title, text)
};
