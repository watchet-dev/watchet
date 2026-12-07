// Input recipe per DESIGN.md "Form controls": canvas fill, strong edge, 4 px radius, 32 px high;
// focus ring edge plus a 3 px halo; an invalid control keeps the danger edge and a danger halo.
// Shared by Input, Textarea, NativeSelect and the Select trigger.
export const inputBase =
	'w-full min-w-0 rounded-sm border border-border-strong bg-canvas text-sm text-text-primary transition-colors duration-100 outline-none placeholder:text-text-muted hover:border-border-hover focus-visible:border-focus-ring focus-visible:shadow-[0_0_0_3px_var(--color-focus-halo)] disabled:pointer-events-none disabled:opacity-40 aria-invalid:border-danger aria-invalid:hover:border-danger aria-invalid:focus-visible:shadow-[0_0_0_3px_var(--color-danger-halo)]';

export const inputClass = `${inputBase} h-8 px-2.5`;
