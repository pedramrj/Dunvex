// Numbers as they come from any keyboard: Persian and Arabic ones type digits of their own.

/** A text with its Persian and Arabic digits as 0-9. */
export const latinDigits = (s: string) => s
  .replace(/[۰-۹]/g, (d) => String(d.charCodeAt(0) - 0x06f0))
  .replace(/[٠-٩]/g, (d) => String(d.charCodeAt(0) - 0x0660));

/** The digits of what was typed or pasted (0-9), at most max of them. */
export const digits = (s: string, max?: number) => latinDigits(s).replace(/\D/g, "").slice(0, max);
