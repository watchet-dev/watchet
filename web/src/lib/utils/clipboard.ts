// navigator.clipboard exists only in secure contexts (HTTPS, localhost). A hub opened over plain HTTP
// (a LAN or Tailscale address) lacks it, so copying falls back to a hidden textarea and execCommand,
// the only copy path browsers still allow there.
export async function copyText(text: string): Promise<void> {
	if (window.isSecureContext && navigator.clipboard) {
		await navigator.clipboard.writeText(text);
		return;
	}
	const area = document.createElement('textarea');
	area.value = text;
	area.setAttribute('readonly', '');
	area.style.position = 'fixed';
	area.style.opacity = '0';
	document.body.append(area);
	area.select();
	try {
		if (!document.execCommand('copy')) throw new Error('copy failed');
	} finally {
		area.remove();
	}
}
