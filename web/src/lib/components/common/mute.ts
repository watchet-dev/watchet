// Mute of a monitored object (a site, a server, an errors project): its incidents are recorded but
// not notified until `muted_until_ms`.

/** Whether the mute is still ahead of `now`. */
export const isMuted = (until: number | null, now = Date.now()) => until != null && until > now;
