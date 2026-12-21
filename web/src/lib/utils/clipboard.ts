// navigator.clipboard exists only in secure contexts (HTTPS, localhost). A hub opened over plain HTTP
// (a LAN or Tailscale address) lacks it, so copying falls back to a hidden textarea and execCommand,
// the only copy path browsers still allow there. The textarea goes inside the open dialog, if any: a
// dialog's focus trap pulls focus back from anything outside it, which drops the selection, and
// execCommand then copies nothing.
export async function copyText(text: string): Promise<void> {
	if (window.isSecureContext && navigator.clipboard) {
		await navigator.clipboard.writeText(text);
		return;
	}
	const previous = document.activeElement instanceof HTMLElement ? document.activeElement : null;
	const area = document.createElement('textarea');
	area.value = text;
	area.setAttribute('readonly', '');
	area.style.position = 'fixed';
	area.style.opacity = '0';
	(previous?.closest('[role="dialog"]') ?? document.body).append(area);
	area.focus({ preventScroll: true });
	area.select();
	try {
		if (!document.execCommand('copy')) throw new Error('copy failed');
	} finally {
		area.remove();
		previous?.focus({ preventScroll: true });
	}
}
