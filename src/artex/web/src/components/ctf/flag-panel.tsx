"use client";

import * as React from "react";

import {
  CircleAlertIcon,
  CircleCheckIcon,
  CircleXIcon,
  ClockIcon,
  CopyIcon,
  FlagIcon,
  LoaderCircleIcon,
  ShieldCheckIcon,
} from "lucide-react";

import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import type { CtfChallenge, CtfFlagSubmission } from "@/lib/types";
import { cn, copyText } from "@/lib/utils";

function fmtDateTime(ts?: string | number): string {
  if (!ts) return "—";
  const d = typeof ts === "number" ? new Date(ts * 1000) : new Date(ts);
  if (Number.isNaN(d.getTime())) return String(ts);
  return d.toLocaleString();
}

function verdictMeta(verdict: string): { label: string; className: string; icon: React.ElementType } {
  if (verdict === "accepted") {
    return {
      label: "accepted",
      className: "border-emerald-500/30 bg-emerald-500/10 text-emerald-500",
      icon: CircleCheckIcon,
    };
  }
  if (verdict === "unverified") {
    return {
      label: "unverified",
      className: "border-amber-500/30 bg-amber-500/10 text-amber-600 dark:text-amber-400",
      icon: CircleAlertIcon,
    };
  }
  return {
    label: verdict === "rejected" ? "rejected" : verdict || "未知",
    className: "border-red-500/30 bg-red-500/10 text-red-500",
    icon: CircleXIcon,
  };
}

function shortHash(value?: string): string {
  if (!value) return "—";
  return value.length > 20 ? `${value.slice(0, 12)}…` : value;
}

export function FlagPanel({
  challenge,
  submissions,
  onVerify,
  verifyingId,
  className,
}: {
  challenge: CtfChallenge;
  submissions: CtfFlagSubmission[];
  onVerify?: (submission: CtfFlagSubmission) => void | Promise<void>;
  verifyingId?: number | null;
  className?: string;
}) {
  const solved = challenge.status === "solved" || !!challenge.solved_at || challenge.flag_status === "solved";
  const required = challenge.required_flags ?? challenge.required_flag_count ?? 1;
  const accepted = submissions.filter((s) => s.verdict === "accepted");
  const got = challenge.got_flags ?? accepted.length;
  const expected = challenge.expected_flags ?? challenge.expected_flags_count;
  const hasExpectedFlags = (expected ?? 0) > 0 || !!challenge.flag_configured;
  const sorted = React.useMemo(
    () => [...submissions].sort((a, b) => Date.parse(b.created_at) - Date.parse(a.created_at)),
    [submissions],
  );
  const acceptedValues = accepted.map((s) => s.value).filter((v): v is string => !!v);
  const [copiedKey, setCopiedKey] = React.useState<string | null>(null);

  async function copyFlag(value: string, key: string) {
    const ok = await copyText(value);
    if (!ok) {
      toast.error("复制失败");
      return;
    }
    setCopiedKey(key);
    toast.success("已复制 flag");
    window.setTimeout(() => setCopiedKey((current) => (current === key ? null : current)), 1500);
  }

  return (
    <Card className={cn("gap-3", className)}>
      <CardHeader className="pb-0">
        <CardTitle className="flex items-center gap-2 text-sm">
          <ShieldCheckIcon className="size-4" /> Flag
          <span className="ml-auto font-mono text-[11px] font-normal text-muted-foreground">
            {solved
              ? `已获取 ${got}`
              : hasExpectedFlags
                ? `已获取 ${got} / ${required}`
                : "无预期 flag · 待人工确认"}
          </span>
        </CardTitle>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        {solved && (
          <div className="rounded-lg border border-emerald-500/40 bg-emerald-500/10 px-3 py-3">
            <div className="flex items-center gap-2 text-sm font-semibold text-emerald-600 dark:text-emerald-400">
              <CircleCheckIcon className="size-4" /> Flag 已通过
            </div>
            <div className="mt-1 text-xs text-emerald-700/80 dark:text-emerald-300/80">Flag 已通过，任务已停止</div>
            {acceptedValues.length > 0 && (
              <div className="mt-2.5 flex flex-col gap-1.5">
                {acceptedValues.map((value, idx) => {
                  const key = `accepted-${idx}`;
                  const copied = copiedKey === key;
                  return (
                    <div
                      key={`${value}-${idx}`}
                      className="flex items-start gap-2 rounded-md bg-emerald-500/10 px-2.5 py-2"
                    >
                      <code className="min-w-0 flex-1 break-all font-mono text-xs font-semibold leading-relaxed text-emerald-700 dark:text-emerald-300">
                        {value}
                      </code>
                      <Button
                        size="xs"
                        variant="outline"
                        className="shrink-0"
                        title="复制 flag"
                        aria-label="复制 flag"
                        onClick={() => void copyFlag(value, key)}
                      >
                        {copied ? <CircleCheckIcon className="size-3" /> : <CopyIcon className="size-3" />}
                        {copied ? "已复制" : "复制"}
                      </Button>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        )}

        {!solved && (
          <div className="rounded-lg border bg-muted/30 px-3 py-2 text-xs text-muted-foreground">
            尚未通过。Flag 校验与“通过即停”由服务端判定，界面只展示结果。
            {hasExpectedFlags ? (
              <span className="ml-1">
                已设置 {expected !== undefined && expected > 0 ? expected : "?"} 个预期 flag（不回显）。
              </span>
            ) : (
              <span className="mt-1 block text-amber-600 dark:text-amber-400">
                未设置预期 flag：Agent 提交的候选 flag 会进入「待确认」，请在下方人工确认。
              </span>
            )}
          </div>
        )}

        <div>
          <div className="mb-1.5 flex items-center gap-1.5 text-xs font-medium text-muted-foreground">
            <FlagIcon className="size-3.5" /> 提交历史
            <span className="ml-auto font-normal">{sorted.length} 条</span>
          </div>
          {sorted.length === 0 ? (
            <div className="rounded-lg border border-dashed py-6 text-center text-xs text-muted-foreground">
              尚无 flag 提交记录
            </div>
          ) : (
            <div className="flex flex-col gap-1.5">
              {sorted.map((sub) => {
                const meta = verdictMeta(sub.verdict);
                const Icon = meta.icon;
                return (
                  <div
                    key={sub.id}
                    className={cn(
                      "flex flex-col gap-1.5 rounded-md border px-2.5 py-2 text-xs",
                      sub.verdict === "accepted"
                        ? "border-emerald-500/30 bg-emerald-500/5"
                        : sub.verdict === "unverified"
                          ? "border-amber-500/30 bg-amber-500/5"
                          : "bg-muted/20",
                    )}
                  >
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span
                        className={cn(
                          "inline-flex items-center gap-1 rounded border px-1.5 py-0.5 text-[10px] font-medium",
                          meta.className,
                        )}
                      >
                        <Icon className="size-3" /> {meta.label}
                      </span>
                      <span className="min-w-0 truncate text-[10px] text-muted-foreground">
                        {sub.source || "unknown"}
                        {sub.worker ? ` · ${sub.worker}` : ""}
                      </span>
                      <span className="ml-auto inline-flex shrink-0 items-center gap-1 text-[10px] text-muted-foreground">
                        <ClockIcon className="size-3" /> {fmtDateTime(sub.created_at)}
                      </span>
                    </div>
                    <div className="flex items-start gap-2">
                      <code
                        className={cn(
                          "min-w-0 flex-1 break-all font-mono leading-relaxed",
                          sub.verdict === "accepted" && "font-semibold text-emerald-600 dark:text-emerald-400",
                        )}
                      >
                        {sub.value ?? shortHash(sub.value_sha256)}
                      </code>
                      {sub.value && (
                        <Button
                          size="xs"
                          variant="outline"
                          className="shrink-0"
                          title="复制 flag"
                          aria-label="复制 flag"
                          onClick={() => void copyFlag(sub.value as string, `sub-${sub.id}`)}
                        >
                          {copiedKey === `sub-${sub.id}` ? (
                            <CircleCheckIcon className="size-3" />
                          ) : (
                            <CopyIcon className="size-3" />
                          )}
                          {copiedKey === `sub-${sub.id}` ? "已复制" : "复制"}
                        </Button>
                      )}
                    </div>
                    {sub.verdict === "unverified" && (
                      <div className="flex justify-end">
                        <Button
                          size="xs"
                          variant="outline"
                          disabled={verifyingId === sub.id}
                          onClick={() => void onVerify?.(sub)}
                        >
                          {verifyingId === sub.id ? (
                            <LoaderCircleIcon className="size-3 animate-spin" />
                          ) : (
                            <ShieldCheckIcon className="size-3" />
                          )}
                          人工确认
                        </Button>
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          )}
        </div>
      </CardContent>
    </Card>
  );
}
