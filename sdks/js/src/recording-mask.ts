import { withoutQuery } from "./helpers.js";

// What a session recording shows of what a visitor types. Everything is masked
// unless a site names the field.

// An element an editor turns into typed text: contenteditable="" or "true",
// but not contenteditable="false". rrweb masks the text under a match.
export const CONTENTEDITABLE_SELECTOR =
  '[contenteditable]:not([contenteditable="false"]), [contenteditable]:not([contenteditable="false"]) *';

/**
 * Returns the maskInputFn for rrweb: a field whose name is listed shows its
 * value, every other field shows one asterisk per character.
 */
export function inputMasker(unmask: string[] | undefined): (text: string, element: HTMLElement) => string {
  const names = new Set(unmask ?? []);
  return (text, element) => {
    const name = element.getAttribute("name");
    if (name && names.has(name)) return text;
    return "*".repeat(text.length);
  };
}

const RRWEB_META_EVENT = 4;

/**
 * Returns the rrweb event with the page address of a Meta event cut at the
 * query string. Other events pass through untouched.
 */
export function withoutQueryInEvent(event: unknown, strip = true): unknown {
  const e = event as { type?: number; data?: { href?: unknown } };
  if (!strip || e?.type !== RRWEB_META_EVENT || typeof e.data?.href !== "string") return event;
  return { ...e, data: { ...e.data, href: withoutQuery(e.data.href) } };
}

/**
 * The rrweb options that mask what a visitor types: every field by default,
 * the ones a site names excepted, and the text of contenteditable elements.
 */
export function maskOptions(unmask: string[] | undefined) {
  return {
    maskAllInputs: true,
    maskInputFn: inputMasker(unmask),
    maskTextSelector: CONTENTEDITABLE_SELECTOR,
  };
}
