import { cn } from "@/lib/utils";

export interface CtfStatusMeta {
  key: string;
  label: string;
  badge: string;
  dot: string;
  pulse?: boolean;
}

const STATUS_META: Record<string, CtfStatusMeta> = {
  draft: {
    key: "draft",
    label: "草稿",
    badge: "border-zinc-500/30 bg-zinc-500/10 text-zinc-500",
    dot: "bg-zinc-400",
  },
  unsolved: {
    key: "unsolved",
    label: "未解",
    badge: "border-zinc-500/30 bg-zinc-500/10 text-zinc-500",
    dot: "bg-zinc-400",
  },
  queued: {
    key: "queued",
    label: "排队中",
    badge: "border-sky-500/30 bg-sky-500/10 text-sky-500",
    dot: "bg-sky-400",
  },
  running: {
    key: "running",
    label: "解题中…",
    badge: "border-blue-500/40 bg-blue-500/10 text-blue-500",
    dot: "bg-blue-500",
    pulse: true,
  },
  paused: {
    key: "paused",
    label: "已暂停",
    badge: "border-amber-500/30 bg-amber-500/10 text-amber-500",
    dot: "bg-amber-500",
  },
  solved: {
    key: "solved",
    label: "已解",
    badge: "border-emerald-500/30 bg-emerald-500/10 text-emerald-500",
    dot: "bg-emerald-500",
  },
  failed: {
    key: "failed",
    label: "失败",
    badge: "border-red-500/30 bg-red-500/10 text-red-500",
    dot: "bg-red-500",
  },
  timeout: {
    key: "timeout",
    label: "超时",
    badge: "border-red-500/30 bg-red-500/10 text-red-500",
    dot: "bg-red-500",
  },
  stopped: {
    key: "stopped",
    label: "已停止",
    badge: "border-red-500/30 bg-zinc-500/10 text-red-500",
    dot: "bg-red-400",
  },
  archived: {
    key: "archived",
    label: "已归档",
    badge: "border-zinc-600/30 bg-zinc-600/10 text-zinc-500",
    dot: "bg-zinc-600",
  },
};

export function ctfStatusMeta(status?: string | null): CtfStatusMeta {
  if (!status) return STATUS_META.unsolved;
  return STATUS_META[status] ?? STATUS_META.unsolved;
}

// 尝试状态映射：任务终态 failed + terminal_reason=user_stop/challenge_solved → 已停止；
// done/flag_accepted → 已解（docs/10 §1.3）。
export function attemptStatusMeta(status?: string | null, terminalReason?: string | null): CtfStatusMeta {
  if (terminalReason === "user_stop" || terminalReason === "challenge_solved") return STATUS_META.stopped;
  if (terminalReason === "flag_accepted") return STATUS_META.solved;
  if (status === "done") return STATUS_META.solved;
  if (status === "created" || status === "queued") return STATUS_META.queued;
  return ctfStatusMeta(status);
}

export const CTF_ACTIVE_STATUSES = new Set(["queued", "running", "paused"]);

export function isCtfActiveStatus(status?: string | null): boolean {
  return !!status && CTF_ACTIVE_STATUSES.has(status);
}

export function isTaskTerminal(status?: string | null): boolean {
  return status === "done" || status === "failed" || status === "timeout";
}

export function CtfStatusBadge({
  status,
  terminalReason,
  className,
  dot = true,
}: {
  status?: string | null;
  terminalReason?: string | null;
  className?: string;
  dot?: boolean;
}) {
  const meta = attemptStatusMeta(status, terminalReason);
  return (
    <span
      className={cn(
        "inline-flex shrink-0 items-center gap-1.5 rounded-md border px-2 py-0.5 text-xs font-medium whitespace-nowrap",
        meta.badge,
        className,
      )}
    >
      {dot && <span className={cn("size-1.5 shrink-0 rounded-full", meta.dot, meta.pulse && "animate-pulse")} />}
      {meta.label}
    </span>
  );
}

export function CtfChallengeStatusBadge({
  status,
  className,
  label,
}: {
  status?: string | null;
  className?: string;
  label?: string;
}) {
  const meta = ctfStatusMeta(status);
  return (
    <span
      className={cn(
        "inline-flex shrink-0 items-center gap-1.5 rounded-md border px-2 py-0.5 text-xs font-medium whitespace-nowrap",
        meta.badge,
        className,
      )}
    >
      <span className={cn("size-1.5 shrink-0 rounded-full", meta.dot, meta.pulse && "animate-pulse")} />
      {label ?? meta.label}
    </span>
  );
}
