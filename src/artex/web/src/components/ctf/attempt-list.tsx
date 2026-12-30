"use client";

import * as React from "react";

import { HistoryIcon, LoaderCircleIcon, RotateCcwIcon } from "lucide-react";

import { Button } from "@/components/ui/button";
import type { CtfAttemptSummary } from "@/lib/types";
import { cn } from "@/lib/utils";

import { CtfStatusBadge } from "./ctf-status-badge";

function fmtDateTime(ts?: string): string {
  if (!ts) return "—";
  const d = new Date(ts);
  if (Number.isNaN(d.getTime())) return ts;
  return d.toLocaleString();
}

function fmtDuration(start?: string, end?: string): string {
  if (!start) return "—";
  const s = new Date(start).getTime();
  if (!Number.isFinite(s)) return "—";
  const e = end ? new Date(end).getTime() : Date.now();
  const ms = Math.max(0, (Number.isFinite(e) ? e : Date.now()) - s);
  const m = Math.floor(ms / 60000);
  if (m < 1) return `${Math.floor(ms / 1000)}s`;
  if (m < 60) return `${m}m`;
  const h = Math.floor(m / 60);
  return `${h}h ${m % 60}m`;
}

function fmtTokens(n?: number): string {
  if (!n) return "—";
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1000) return `${(n / 1000).toFixed(1)}k`;
  return String(n);
}

function resultText(attempt: CtfAttemptSummary): string {
  if (attempt.terminal_reason === "flag_accepted") return "Flag 已通过";
  if (attempt.terminal_reason === "user_stop") return "用户停止";
  if (attempt.terminal_reason === "challenge_solved") return "同题已解，自动停止";
  if (attempt.status === "done") return "Flag 已通过";
  if (attempt.status === "failed") return "失败";
  if (attempt.status === "timeout") return "超时";
  if (attempt.status === "paused") return "已暂停";
  if (attempt.status === "running") return "解题中";
  if (attempt.status === "queued" || attempt.status === "created") return "排队中";
  return "—";
}

export function AttemptList({
  attempts,
  currentTaskId,
  onSelect,
  onRetry,
  retrying = false,
  canRetry = false,
  className,
}: {
  attempts: CtfAttemptSummary[];
  currentTaskId?: string;
  onSelect?: (taskId: string) => void;
  onRetry?: (attempt?: CtfAttemptSummary) => void;
  retrying?: boolean;
  canRetry?: boolean;
  className?: string;
}) {
  const sorted = React.useMemo(
    () => [...attempts].sort((a, b) => (b.attempt_no ?? 0) - (a.attempt_no ?? 0)),
    [attempts],
  );

  return (
    <div className={cn("flex flex-col gap-2", className)}>
      <div className="flex items-center gap-1.5 text-xs font-medium text-muted-foreground">
        <HistoryIcon className="size-3.5" /> 尝试历史
        <span className="ml-auto font-normal">{sorted.length} 次</span>
      </div>
      {sorted.length === 0 ? (
        <div className="rounded-lg border border-dashed py-5 text-center text-xs text-muted-foreground">
          尚无尝试记录
        </div>
      ) : (
        <div className="flex flex-col gap-1.5">
          {sorted.map((attempt) => {
            const selected = attempt.task_id === currentTaskId;
            return (
              <div
                key={attempt.task_id}
                className={cn(
                  "flex flex-wrap items-center gap-x-2 gap-y-1 rounded-lg border px-2.5 py-2 text-xs transition-colors",
                  selected ? "border-primary/50 bg-primary/5" : "bg-muted/20",
                )}
              >
                <button
                  type="button"
                  className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-1 text-left"
                  onClick={() => onSelect?.(attempt.task_id)}
                >
                  <span className="font-mono font-semibold">#{attempt.attempt_no}</span>
                  <CtfStatusBadge status={attempt.status} terminalReason={attempt.terminal_reason} />
                  <span className="text-muted-foreground">{resultText(attempt)}</span>
                  <span className="text-[10px] text-muted-foreground">
                    {fmtDuration(attempt.started_at ?? attempt.created_at, attempt.completed_at)}
                    {attempt.tokens !== undefined ? " · " + fmtTokens(attempt.tokens) + " tok" : ""}
                  </span>
                  <span className="w-full text-[10px] text-muted-foreground">
                    {fmtDateTime(attempt.started_at ?? attempt.created_at)}
                    {attempt.completed_at ? ` → ${fmtDateTime(attempt.completed_at)}` : ""}
                  </span>
                </button>
                <div className="flex shrink-0 items-center gap-1">
                  {selected && <span className="text-[10px] text-primary">当前</span>}
                  {canRetry && selected && (attempt.status === "failed" || attempt.status === "timeout") && (
                    <Button size="xs" variant="outline" disabled={retrying} onClick={() => onRetry?.(attempt)}>
                      {retrying ? <LoaderCircleIcon className="animate-spin" /> : <RotateCcwIcon />}
                      重试
                    </Button>
                  )}
                </div>
              </div>
            );
          })}
        </div>
      )}
      {canRetry && onRetry && sorted.length > 0 && !sorted.some((a) => a.task_id === currentTaskId) && (
        <Button size="xs" variant="outline" className="self-start" disabled={retrying} onClick={() => onRetry()}>
          {retrying ? <LoaderCircleIcon className="animate-spin" /> : <RotateCcwIcon />}
          重试
        </Button>
      )}
    </div>
  );
}
