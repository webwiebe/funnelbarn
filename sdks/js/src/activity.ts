// What a visitor did on one page view: how far they scrolled, how long the page
// was visible and how often they clicked. It also reports links that leave the
// site and the use of forms. Nothing a visitor types is read.

export interface ActivityReport {
  scroll_depth?: number;
  visible_ms: number;
  clicks: number;
}

export interface PageActivityOptions {
  disableActivity?: boolean;
  disableClickOuts?: boolean;
  disableFormTracking?: boolean;
}

export type ActionName = "click_out" | "form_start" | "form_submit";

export interface PageActivityHooks {
  action: (name: ActionName, properties: Record<string, string>) => void;
  /** The page is about to be hidden or unloaded. */
  leave: () => void;
}

const MAX_VISIBLE_MS = 30 * 60 * 1000;
const MAX_LABEL = 200;
const SETTLE_MS = 2000;

export class PageActivity {
  private depth?: number;
  private visibleMs = 0;
  private visibleSince?: number;
  private clicks = 0;
  private started = new WeakSet<Element>();
  private sent?: ActivityReport;
  private settle?: ReturnType<typeof setTimeout>;

  constructor(
    private readonly options: PageActivityOptions,
    private readonly hooks: PageActivityHooks
  ) {
    this.resume();
    document.addEventListener("visibilitychange", () => {
      if (!document.hidden) return this.resume();
      this.measure();
      this.pause();
      this.hooks.leave();
    });
    window.addEventListener("beforeunload", () => {
      this.measure();
      this.hooks.leave();
    });
    window.addEventListener("scroll", () => this.measure(), { passive: true });
    document.addEventListener("click", (e) => this.onClick(e), true);
    // A middle click opens a link in a new tab and fires no click event.
    document.addEventListener("auxclick", (e) => {
      if ((e as MouseEvent).button === 1) this.onClick(e);
    }, true);
    document.addEventListener("focusin", (e) => this.onFocus(e), true);
    document.addEventListener("submit", (e) => this.onSubmit(e), true);
  }

  /** Start counting for a new page view. */
  reset(): void {
    this.depth = undefined;
    this.visibleMs = 0;
    this.visibleSince = undefined;
    this.clicks = 0;
    this.started = new WeakSet();
    this.sent = undefined;
    this.resume();
    // A visitor who never scrolls saw the first screen. It is measured once the
    // page has had time to render.
    if (this.settle !== undefined) clearTimeout(this.settle);
    this.settle = setTimeout(() => this.measure(), SETTLE_MS);
    (this.settle as { unref?: () => void }).unref?.();
  }

  /**
   * The counts so far, or undefined when too little happened since the last
   * report to send another.
   */
  unreported(): ActivityReport | undefined {
    if (this.options.disableActivity) return undefined;
    const running = this.visibleSince === undefined ? 0 : Date.now() - this.visibleSince;
    const now: ActivityReport = {
      visible_ms: Math.min(this.visibleMs + running, MAX_VISIBLE_MS),
      clicks: this.clicks,
    };
    if (this.depth !== undefined) now.scroll_depth = this.depth;
    const last = this.sent;
    if (
      last &&
      now.clicks === last.clicks &&
      now.visible_ms - last.visible_ms < 5000 &&
      (now.scroll_depth ?? 0) - (last.scroll_depth ?? 0) < 10
    ) {
      return undefined;
    }
    this.sent = now;
    return now;
  }

  private resume(): void {
    if (this.visibleSince === undefined && !document.hidden) this.visibleSince = Date.now();
  }

  private pause(): void {
    if (this.visibleSince === undefined) return;
    this.visibleMs += Date.now() - this.visibleSince;
    this.visibleSince = undefined;
  }

  private measure(): void {
    if (typeof document === "undefined") return;
    const root = document.documentElement;
    if (!root || !root.scrollHeight) return;
    const seen = Math.min(100, Math.round(((window.scrollY + root.clientHeight) / root.scrollHeight) * 100));
    this.depth = Math.max(this.depth ?? 0, seen);
  }

  private onClick(event: Event): void {
    this.clicks++;
    if (this.options.disableClickOuts) return;
    const link = (event.target as Element | null)?.closest?.("a[href]") as HTMLAnchorElement | null;
    const destination = link && leavesSite(link);
    if (destination) this.hooks.action("click_out", { destination: destination.slice(0, MAX_LABEL) });
  }

  private onFocus(event: Event): void {
    if (this.options.disableFormTracking) return;
    const field = event.target as Element | null;
    if (!field?.matches?.("input, select, textarea")) return;
    const form = field.closest("form");
    if (!form || this.started.has(form)) return;
    this.started.add(form);
    this.hooks.action("form_start", { form: formLabel(form) });
  }

  private onSubmit(event: Event): void {
    if (this.options.disableFormTracking) return;
    const form = event.target as Element | null;
    if (form?.matches?.("form")) this.hooks.action("form_submit", { form: formLabel(form) });
  }
}

// leavesSite gives where a link goes when it goes elsewhere: host and path for
// a web address, only the scheme for mail and phone links, so nobody's address
// or number is sent.
function leavesSite(link: HTMLAnchorElement): string {
  if (link.protocol === "mailto:" || link.protocol === "tel:") return link.protocol.slice(0, -1);
  if (link.protocol !== "http:" && link.protocol !== "https:") return "";
  const bare = (host: string) => host.replace(/^www\./, "");
  if (bare(link.hostname) === bare(window.location.hostname)) return "";
  return link.host + link.pathname;
}

// formLabel names a form by what the site's developer gave it. getAttribute is
// used because a field called "id" or "name" shadows the form's property.
function formLabel(form: Element): string {
  const given = form.getAttribute("id") || form.getAttribute("name");
  if (given) return given.slice(0, MAX_LABEL);
  const action = form.getAttribute("action");
  if (!action) return "form";
  return action.split(/[?#]/)[0].slice(0, MAX_LABEL) || "form";
}
