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
