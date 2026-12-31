import type { FactObservationScope } from "@/lib/types";

export const MAX_WAIVER_REASON_LEN = 500;

export type ParsedFactScope = {
  scope: FactObservationScope | null;
  warning: string | null;
};

/**
 * Safely extracts `observation_scope` and `scope_warning` from a serialized fact node payload.
 * Never throws on malformed or non-JSON payloads.
 */
export function parseFactScope(payload?: string): ParsedFactScope {
  if (!payload?.trim()) return { scope: null, warning: null };
  let parsed: unknown;
  try {
    parsed = JSON.parse(payload);
  } catch {
    return { scope: null, warning: null };
  }
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
    return { scope: null, warning: null };
  }
  const obj = parsed as Record<string, unknown>;
  const rawWarning = obj.scope_warning;
  const explicitWarning = typeof rawWarning === "string" && rawWarning.trim() ? rawWarning.trim() : null;
  const outcome = typeof obj.outcome === "string" ? obj.outcome.trim().toLowerCase() : "";

  const rawScope = obj.observation_scope;
  let scope: FactObservationScope | null = null;
  if (rawScope && typeof rawScope === "object" && !Array.isArray(rawScope)) {
    const s = rawScope as Record<string, unknown>;
    const candidate: FactObservationScope = {};
    if (typeof s.host === "string" && s.host.trim()) candidate.host = s.host.trim();
    if (typeof s.path === "string" && s.path.trim()) candidate.path = s.path.trim();
    if (typeof s.method === "string" && s.method.trim()) candidate.method = s.method.trim().toUpperCase();
    if (typeof s.actor === "string" && s.actor.trim()) candidate.actor = s.actor.trim();
    if (
      typeof s.status_code === "number" &&
      Number.isInteger(s.status_code) &&
      s.status_code >= 100 &&
      s.status_code <= 599
    ) {
      candidate.status_code = s.status_code;
    }
    if (Array.isArray(s.untested_dimensions)) {
      const dims = s.untested_dimensions
        .filter((d): d is string => typeof d === "string" && d.trim().length > 0)
        .map((d) => d.trim());
      if (dims.length > 0) candidate.untested_dimensions = dims;
    }
    const hasAny =
      candidate.host !== undefined ||
      candidate.path !== undefined ||
      candidate.method !== undefined ||
      candidate.actor !== undefined ||
      candidate.status_code !== undefined ||
      Boolean(candidate.untested_dimensions?.length);
    if (hasAny) scope = candidate;
  }

  let warning = explicitWarning;
  if (!warning && outcome === "negative") {
    const hasActor = Boolean(scope?.actor);
    const hasMethod = Boolean(scope?.method);
    if (!hasActor && !hasMethod) {
      warning = "unscoped_negative: actor and method not recorded (other identities/methods remain untested)";
    } else if (!hasActor) {
      warning = "unscoped_negative: actor not recorded (other identities/roles remain untested)";
    } else if (!hasMethod) {
      warning = "unscoped_negative: method not recorded (other methods remain untested)";
    }
  }
  return { scope, warning };
}

/**
 * Formats concise chips summarizing an observation scope for display on fact rows.
 */
export function formatFactScopeChips(scope: FactObservationScope): string[] {
  const chips: string[] = [];
  const target = [scope.method, scope.host && scope.path ? `${scope.host}${scope.path}` : (scope.path ?? scope.host)]
    .filter(Boolean)
    .join(" ");
  if (target) chips.push(target);
  if (scope.actor) chips.push(`actor=${scope.actor}`);
  if (scope.status_code !== undefined) chips.push(`HTTP ${scope.status_code}`);
  if (scope.untested_dimensions && scope.untested_dimensions.length > 0) {
    chips.push(`untested: ${scope.untested_dimensions.join(", ")}`);
  }
  return chips;
}

/**
 * Reports whether an operator waiver reason satisfies backend bounds (non-empty, <= 500 runes).
 */
export function canSubmitWaiver(reason: string): boolean {
  const trimmed = reason.trim();
  return trimmed.length > 0 && Array.from(trimmed).length <= MAX_WAIVER_REASON_LEN;
}
