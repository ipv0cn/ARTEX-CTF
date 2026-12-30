"use client";

import Link from "next/link";

import { EyeIcon, FlagIcon, MessageSquareIcon, PlayIcon, SquarePenIcon } from "lucide-react";

import { Button } from "@/components/ui/button";
import type { CtfChallenge } from "@/lib/types";
import { cn } from "@/lib/utils";

import { CategoryBadge, categoryMeta } from "./category-badge";
import { CtfChallengeStatusBadge, isCtfActiveStatus } from "./ctf-status-badge";
import { challengeHref, conversationTaskHref, editChallengeHref } from "./links";

function fmtRel(ts?: string | number): string {
  if (!ts) return "";
  const ms = Date.now() - (typeof ts === "number" ? ts * 1000 : Date.parse(ts));
  if (!Number.isFinite(ms) || ms < 0) return "";
  const s = Math.floor(ms / 1000);
  if (s < 60) return `${s}s 前`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m 前`;
  const h = Math.floor(m / 60);
  if (h < 24) return `${h}h 前`;
  return `${Math.floor(h / 24)}d 前`;
}

function fmtDateTime(ts?: string): string {
  if (!ts) return "";
  const d = new Date(ts);
  if (Number.isNaN(d.getTime())) return ts;
  return d.toLocaleString();
}

function flagBadge(challenge: CtfChallenge): { label: string; className: string } {
  const got = challenge.got_flags ?? 0;
  const required = challenge.required_flags ?? challenge.required_flag_count ?? 1;
  const solved = challenge.status === "solved" || !!challenge.solved_at || challenge.flag_status === "solved";
  if (solved) {
    return {
      label: required > 1 ? `Flag ${Math.max(got, required)}/${required}` : "Flag 已通过",
      className: "border-emerald-500/30 bg-emerald-500/10 text-emerald-500",
    };
  }
  if (challenge.flag_status === "partial" || (got > 0 && got < required)) {
    return {
      label: `Flag ${got}/${required}`,
      className: "border-amber-500/30 bg-amber-500/10 text-amber-500",
    };
  }
  return {
    label: "Flag 未解",
    className: "border-zinc-500/30 bg-zinc-500/10 text-zinc-500",
  };
}

export function ChallengeCard({
  challenge,
  onStart,
  starting = false,
}: {
  challenge: CtfChallenge;
  onStart?: (challenge: CtfChallenge) => void;
  starting?: boolean;
}) {
  const meta = categoryMeta(challenge.category);
  const solved = challenge.status === "solved" || !!challenge.solved_at || challenge.flag_status === "solved";
  const active = isCtfActiveStatus(challenge.status) || !!challenge.active_task_id;
  const draft = challenge.status === "draft" || challenge.state === "draft";
  const archived = challenge.status === "archived" || challenge.state === "archived";
  const canStart = !solved && !active && !draft && !archived;
  const attempts = challenge.attempts_count ?? challenge.attempts_summary?.length ?? 0;
  const sortedAttempts = [...(challenge.attempts_summary ?? [])].sort(
    (a, b) => (a.attempt_no ?? 0) - (b.attempt_no ?? 0),
  );
  const lastAttempt = sortedAttempts[sortedAttempts.length - 1];
  const flag = flagBadge(challenge);
  const sessionTaskId = challenge.active_task_id ?? lastAttempt?.task_id;
  const sessionHref = sessionTaskId ? conversationTaskHref(sessionTaskId) : null;

  return (
    <div
      className={cn(
        "group relative flex cursor-pointer flex-col overflow-hidden rounded-xl border bg-card transition-all outline-none",
        "hover:border-foreground/20 hover:shadow-md focus-visible:ring-2 focus-visible:ring-ring/50",
        solved && "opacity-65 hover:opacity-100",
        active && "border-blue-500/40",
      )}
    >
      <div className={cn("h-1 w-full shrink-0", meta.bar)} />
      {challenge.status === "running" && (
        <div className="h-0.5 w-full overflow-hidden bg-blue-500/15">
          <div className="h-full w-1/3 animate-pulse rounded-full bg-blue-500" />
        </div>
      )}

      <div className="flex flex-1 flex-col gap-3 p-3.5">
        <div className="flex items-start justify-between gap-2">
          <div className="flex min-w-0 items-center gap-2">
            <CategoryBadge category={challenge.category} />
            <span className="shrink-0 rounded-md border bg-muted/40 px-1.5 py-0.5 font-mono text-[11px] font-semibold tabular-nums text-muted-foreground">
              {challenge.points ?? 0} pts
            </span>
          </div>
          {solved && (
            <span className="flex size-6 shrink-0 items-center justify-center rounded-full bg-emerald-500/15 text-emerald-500">
              <FlagIcon className="size-3.5" />
            </span>
          )}
        </div>

        <div className="min-w-0">
          <Link
            href={challengeHref(challenge.id)}
            className="truncate text-sm font-semibold tracking-tight after:absolute after:inset-0 after:content-[''] hover:underline"
            title={challenge.title}
          >
            {challenge.title || "未命名题目"}
          </Link>
          <div className="mt-1 flex flex-wrap items-center gap-1.5">
            <CtfChallengeStatusBadge status={challenge.status} />
            <span
              className={cn(
                "inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-[11px] font-medium",
                flag.className,
              )}
            >
              <FlagIcon className="size-3" />
              {flag.label}
            </span>
          </div>
        </div>

        <div className="mt-auto flex min-h-4 flex-wrap items-center gap-x-2 gap-y-0.5 text-[10px] text-muted-foreground">
          {attempts > 0 && <span>尝试 {attempts} 次</span>}
          {lastAttempt?.completed_at && <span>最近 {fmtRel(lastAttempt.completed_at)}</span>}
          {!lastAttempt?.completed_at && challenge.updated_at && <span>更新 {fmtRel(challenge.updated_at)}</span>}
          {attempts === 0 && !challenge.updated_at && <span>尚无尝试</span>}
        </div>

        <div className="relative z-10 flex items-center gap-2">
          {canStart ? (
            <Button size="sm" className="min-w-0 flex-1" disabled={starting} onClick={() => onStart?.(challenge)}>
              <PlayIcon />
              {starting ? "创建中…" : "开始解题"}
            </Button>
          ) : draft ? (
            <Button size="sm" variant="outline" className="min-w-0 flex-1" asChild>
              <Link href={editChallengeHref(challenge.id)}>
                <SquarePenIcon />
                编辑草稿
              </Link>
            </Button>
          ) : (
            <Button
              size="sm"
              variant={solved ? "outline" : "secondary"}
              className="min-w-0 flex-1"
              asChild
            >
              <Link href={challengeHref(challenge.id)}>
                <EyeIcon />
                查看
              </Link>
            </Button>
          )}
          {sessionHref && (
            <Button size="sm" variant="outline" asChild title="查看该题的协同会话">
              <Link href={sessionHref} onClick={(e) => e.stopPropagation()}>
                <MessageSquareIcon />
                会话
              </Link>
            </Button>
          )}
        </div>
      </div>
      {lastAttempt?.status && (
        <span className="sr-only">
          {fmtDateTime(lastAttempt.completed_at ?? lastAttempt.started_at ?? lastAttempt.created_at)}
        </span>
      )}
    </div>
  );
}
