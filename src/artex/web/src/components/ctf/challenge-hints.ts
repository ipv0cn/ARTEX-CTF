import type { CtfChallenge, CtfHint } from "@/lib/types";

function hintFromUnknown(item: unknown): CtfHint | null {
  if (typeof item === "string") {
    const content = item.trim();
    return content ? { content } : null;
  }
  if (!item || typeof item !== "object") return null;
  const o = item as Record<string, unknown>;
  const content =
    typeof o.content === "string"
      ? o.content
      : typeof o.text === "string"
        ? o.text
        : typeof o.hint === "string"
          ? o.hint
          : "";
  const title = typeof o.title === "string" ? o.title : undefined;
  const cost = typeof o.cost === "number" ? o.cost : undefined;
  if (!content && !title) return null;
  return { title, content, cost };
}

// 后端将 hints 作为 DTO 字段返回（来自 metadata.hints）；同时兼容旧的
// metadata.hints 数据（ctfcli 导入时为对象数组或字符串数组）。
export function challengeHints(challenge: Pick<CtfChallenge, "hints" | "metadata"> | null | undefined): CtfHint[] {
  if (!challenge) return [];
  if (Array.isArray(challenge.hints) && challenge.hints.length > 0) return challenge.hints;
  const meta = challenge.metadata;
  if (!meta || typeof meta !== "object") return [];
  const raw = (meta as Record<string, unknown>).hints;
  if (!Array.isArray(raw)) return [];
  return raw.map(hintFromUnknown).filter((hint): hint is CtfHint => hint !== null);
}
