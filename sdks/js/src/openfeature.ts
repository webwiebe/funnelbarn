// OpenFeature provider for the browser: `@funnelbarn/js/openfeature`.
//
// A separate entry point, so `/sdk.js` and `@funnelbarn/js` do not grow for
// sites without flags. It needs the OpenFeature web SDK (`@openfeature/web-sdk`)
// next to it and the same public ingest key the analytics SDK uses.
//
// The web SDK reads flags synchronously, so the provider answers from a
// per-page memory cache. A flag that is not cached yet answers the caller's
// default at once and loads in the background; the provider then emits
// PROVIDER_CONFIGURATION_CHANGED, which re-renders the OpenFeature React hooks.
// Name the flags a page needs in `flags` to have their values before the first
// render. Nothing is written to localStorage, sessionStorage or cookies.

import {
  ClientProviderEvents,
  ErrorCode,
  OpenFeatureEventEmitter,
  StandardResolutionReasons,
} from "@openfeature/web-sdk";
import type {
  EvaluationContext,
  JsonValue,
  Provider,
  ResolutionDetails,
} from "@openfeature/web-sdk";

export const DEFAULT_TIMEOUT_MS = 2000;

/** How long a failed lookup is remembered, so a render loop cannot hammer a server that is down. */
export const FAILURE_TTL_MS = 30_000;

export interface FunnelBarnProviderOptions {
  /** The public ingest key, the same one the analytics SDK uses. */
  apiKey: string;
  /** FunnelBarn base URL, for example https://funnelbarn.example.com */
  endpoint: string;
  /** Sent as x-funnelbarn-project, like the analytics SDK. */
  projectName?: string;
  /** Upper bound for one lookup in milliseconds. Default 2000. */
  timeoutMs?: number;
  /** Flags to load before the first render, each with the default the page uses for it. */
  flags?: Record<string, JsonValue>;
  /** "experiment" or "config": what a flag unknown to the server is registered as. */
  flagKind?: "experiment" | "config";
  /** Override fetch, for tests and unusual runtimes. */
  fetch?: typeof fetch;
}

interface Entry {
  value: unknown;
  variant?: string;
  reason: string;
  errorCode?: string;
  // Only failures expire; a resolved flag lives until the context changes.
  expires?: number;
}

interface WireResult {
  value?: unknown;
  variant?: string;
  reason?: string;
  error_code?: string;
}

type Kind = "boolean" | "string" | "number" | "object";

export class FunnelBarnProvider implements Provider {
  readonly metadata = { name: "FunnelBarn" } as const;
  readonly runsOn = "client" as const;
  readonly events = new OpenFeatureEventEmitter();

  private readonly endpoint: string;
  private readonly timeoutMs: number;
  private readonly fetchImpl: typeof fetch;
  private cache = new Map<string, Entry>();
  private inflight = new Set<string>();
  // Bumped on every context change so a lookup that started under the old
  // context cannot land in the new context's cache.
  private generation = 0;

  constructor(private readonly options: FunnelBarnProviderOptions) {
    this.endpoint = options.endpoint.replace(/\/+$/, "");
    this.timeoutMs = options.timeoutMs && options.timeoutMs > 0 ? options.timeoutMs : DEFAULT_TIMEOUT_MS;
    this.fetchImpl = options.fetch ?? ((...args) => globalThis.fetch(...args));
  }

  async initialize(context?: EvaluationContext): Promise<void> {
    await this.load(context ?? {});
  }

  async onContextChange(_old: EvaluationContext, next: EvaluationContext): Promise<void> {
    this.generation++;
    this.cache = new Map();
    this.inflight = new Set();
    await this.load(next);
  }

  async onClose(): Promise<void> {
    this.generation++;
    this.cache = new Map();
    this.inflight = new Set();
  }

  resolveBooleanEvaluation(flag: string, def: boolean, ctx: EvaluationContext): ResolutionDetails<boolean> {
    return this.resolve(flag, def, ctx, "boolean");
  }

  resolveStringEvaluation(flag: string, def: string, ctx: EvaluationContext): ResolutionDetails<string> {
    return this.resolve(flag, def, ctx, "string");
  }

  resolveNumberEvaluation(flag: string, def: number, ctx: EvaluationContext): ResolutionDetails<number> {
    return this.resolve(flag, def, ctx, "number");
  }

  resolveObjectEvaluation<T extends JsonValue>(flag: string, def: T, ctx: EvaluationContext): ResolutionDetails<T> {
    return this.resolve(flag, def, ctx, "object");
  }

  // Loads the named flags for a context. A failure is cached as that flag's
  // answer and never rejects: FunnelBarn being down must not fail the page.
  private async load(ctx: EvaluationContext): Promise<void> {
    const flags = this.options.flags ?? {};
    await Promise.all(Object.entries(flags).map(([flag, def]) => this.fetchFlag(flag, def, ctx, false)));
  }

  private resolve<T>(flag: string, def: T, ctx: EvaluationContext, kind: Kind): ResolutionDetails<T> {
    const key = cacheKey(flag, ctx);
    const entry = this.cache.get(key);
    if (!entry || (entry.expires !== undefined && entry.expires <= Date.now())) {
      void this.fetchFlag(flag, def, ctx, true);
      return { value: def, reason: StandardResolutionReasons.DEFAULT };
    }
    if (entry.errorCode) {
      return { value: def, reason: StandardResolutionReasons.ERROR, errorCode: asErrorCode(entry.errorCode) };
    }
    if (!matches(entry.value, kind)) {
      return {
        value: def,
        reason: StandardResolutionReasons.ERROR,
        errorCode: ErrorCode.TYPE_MISMATCH,
        errorMessage: `flag ${flag} is not a ${kind}`,
      };
    }
    return { value: entry.value as T, variant: entry.variant, reason: entry.reason };
  }

  // One lookup per flag and context at a time; the server records the exposure
  // for each lookup, so a page evaluating the same flag many times causes one.
  private async fetchFlag(flag: string, def: unknown, ctx: EvaluationContext, announce: boolean): Promise<void> {
    const key = cacheKey(flag, ctx);
    if (this.inflight.has(key)) return;
    this.inflight.add(key);
    const generation = this.generation;

    const entry = await this.request(flag, def, ctx);
    if (generation !== this.generation) return;

    this.inflight.delete(key);
    this.cache.set(key, entry);
    if (announce) this.events.emit(ClientProviderEvents.ConfigurationChanged, { flagsChanged: [flag] });
  }

  private async request(flag: string, def: unknown, ctx: EvaluationContext): Promise<Entry> {
    const failed = (errorCode: string): Entry => ({
      value: def,
      reason: StandardResolutionReasons.ERROR,
      errorCode,
      expires: Date.now() + FAILURE_TTL_MS,
    });

    const headers: Record<string, string> = {
      "Content-Type": "application/json",
      "x-funnelbarn-api-key": this.options.apiKey,
    };
    if (this.options.projectName) headers["x-funnelbarn-project"] = this.options.projectName;

    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), this.timeoutMs);
    try {
      const response = await this.fetchImpl(`${this.endpoint}/api/v1/evaluate`, {
        method: "POST",
        headers,
        signal: controller.signal,
        // Nothing is kept by the browser for this call.
        credentials: "omit",
        body: JSON.stringify({
          flag_key: flag,
          default_value: def,
          context: ctx,
          kind: this.options.flagKind ?? "",
        }),
      });
      if (!response.ok) return failed(ErrorCode.GENERAL);
      return toEntry((await response.json()) as WireResult, def, failed);
    } catch {
      // A timeout, a network failure and a body that is not JSON all end here.
      return failed(ErrorCode.GENERAL);
    } finally {
      clearTimeout(timer);
    }
  }
}

function toEntry(wire: WireResult, def: unknown, failed: (code: string) => Entry): Entry {
  if (!wire || wire.reason === "ERROR" || !wire.reason) {
    return failed(wire?.error_code === "FLAG_NOT_FOUND" ? ErrorCode.FLAG_NOT_FOUND : ErrorCode.GENERAL);
  }
  return { value: wire.value === undefined ? def : wire.value, variant: wire.variant, reason: wire.reason };
}

function asErrorCode(code: string): ErrorCode {
  return code === ErrorCode.FLAG_NOT_FOUND ? ErrorCode.FLAG_NOT_FOUND : ErrorCode.GENERAL;
}

function matches(value: unknown, kind: Kind): boolean {
  if (kind === "object") return typeof value === "object" && value !== null;
  return typeof value === kind;
}

// The context is part of the key: targeting and bucketing read it, so two
// contexts can resolve to different variants.
function cacheKey(flag: string, ctx: EvaluationContext): string {
  return `${flag}\u001f${stable(ctx)}`;
}

function stable(value: unknown): string {
  if (value === null || typeof value !== "object") return JSON.stringify(value) ?? "null";
  if (Array.isArray(value)) return `[${value.map(stable).join(",")}]`;
  const object = value as Record<string, unknown>;
  const keys = Object.keys(object).sort();
  return `{${keys.map((k) => `${JSON.stringify(k)}:${stable(object[k])}`).join(",")}}`;
}
