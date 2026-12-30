"use client";

import * as React from "react";

import Link from "next/link";

import {
  ActivityIcon,
  ArrowUpRightIcon,
  CircleCheckIcon,
  ClockIcon,
  FlagIcon,
  ListChecksIcon,
  PlusIcon,
  TargetIcon,
} from "lucide-react";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Progress } from "@/components/ui/progress";
import { api } from "@/lib/api";
import type { CtfChallenge, CtfFlagSubmission } from "@/lib/types";
import { cn } from "@/lib/utils";

import { CATEGORY_ORDER, CategoryBadge, categoryMeta, normalizeCategory } from "@/components/ctf/category-badge";
import { CtfChallengeStatusBadge, isCtfActiveStatus } from "@/components/ctf/ctf-status-badge";
import { challengeHref } from "@/components/ctf/links";
import { SystemResourcesCard } from "./_components/system-resources-card";

function isSolved(c: CtfChallenge): boolean {
  return c.status === "solved" || !!c.solved_at || c.flag_status === "solved";
}

function fmtRel(ts?: string): string {
  if (!ts) return "—";
  const ms = Date.now() - Date.parse(ts);
  if (!Number.isFinite(ms) || ms < 0) return "—";
  const s = Math.floor(ms / 1000);
  if (s < 60) return s + "s 前";
  const m = Math.floor(s / 60);
  if (m < 60) return m + "m 前";
  const h = Math.floor(m / 60);
  if (h < 24) return h + "h 前";
  return Math.floor(h / 24) + "d 前";
}

function fmtDateTime(ts?: string): string {
  if (!ts) return "—";
  const d = new Date(ts);
  if (Number.isNaN(d.getTime())) return ts;
  return d.toLocaleString();
}

interface RecentFlag {
  challengeId: number;
  challengeTitle: string;
  value: string | undefined;
  createdAt: string;
}

export default function DashboardPage() {
  const [challenges, setChallenges] = React.useState<CtfChallenge[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [error, setError] = React.useState<string | null>(null);
  const [recentFlags, setRecentFlags] = React.useState<RecentFlag[]>([]);
  const loadingRef = React.useRef(false);

  const load = React.useCallback(async () => {
    if (loadingRef.current) return;
    loadingRef.current = true;
    try {
      const resp = await api.ctfChallenges({ limit: 500 });
      setChallenges(resp.items);
      setError(null);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      loadingRef.current = false;
      setLoading(false);
    }
  }, []);

  React.useEffect(() => {
    void load();
  }, [load]);

  const hasActive = React.useMemo(
    () => challenges.some((c) => isCtfActiveStatus(c.status) || !!c.active_task_id),
    [challenges],
  );
  const activeRef = React.useRef(hasActive);
  activeRef.current = hasActive;

  React.useEffect(() => {
    const tick = () => {
      if (activeRef.current) void load();
    };
    const timer = setInterval(tick, 5000);
    const onFocus = () => void load();
    window.addEventListener("focus", onFocus);
    return () => {
      clearInterval(timer);
      window.removeEventListener("focus", onFocus);
    };
  }, [load]);

  const visible = React.useMemo(
    () => challenges.filter((c) => c.status !== "archived" && c.state !== "archived"),
    [challenges],
  );
  const solvedList = React.useMemo(
    () =>
      visible
        .filter(isSolved)
        .sort((a, b) => Date.parse(b.solved_at ?? b.updated_at ?? "") - Date.parse(a.solved_at ?? a.updated_at ?? "")),
    [visible],
  );
  const activeList = React.useMemo(
    () =>
      visible
        .filter((c) => isCtfActiveStatus(c.status) || !!c.active_task_id)
        .sort((a, b) => Date.parse(b.updated_at ?? "") - Date.parse(a.updated_at ?? "")),
    [visible],
  );
  const unsolvedList = React.useMemo(
    () =>
      visible
        .filter((c) => !isSolved(c) && !isCtfActiveStatus(c.status))
        .sort((a, b) => Date.parse(b.updated_at ?? "") - Date.parse(a.updated_at ?? "")),
    [visible],
  );
  const draftCount = visible.filter((c) => c.status === "draft" || c.state === "draft").length;
  const solvedCount = solvedList.length;
  const totalCount = visible.length;
  const activeCount = activeList.length;
  const unsolvedCount = unsolvedList.length;

  const categoryCounts = React.useMemo(() => {
    const counts: Record<string, number> = {};
    for (const c of visible) {
      const key = normalizeCategory(c.category);
      counts[key] = (counts[key] ?? 0) + 1;
    }
    return counts;
  }, [visible]);
  const maxCategory = Math.max(1, ...Object.values(categoryCounts));

  const solvedKey = React.useMemo(
    () =>
      solvedList
        .slice(0, 3)
        .map((c) => c.id + ":" + (c.solved_at ?? ""))
        .join(","),
    [solvedList],
  );

  React.useEffect(() => {
    let alive = true;
    const targets = solvedList.slice(0, 3);
    if (targets.length === 0) {
      setRecentFlags([]);
      return;
    }
    Promise.all(
      targets.map(async (c) => {
        try {
          const subs: CtfFlagSubmission[] = await api.ctfSubmissions(c.id);
          const accepted = subs
            .filter((s) => s.verdict === "accepted")
            .sort((a, b) => Date.parse(b.created_at) - Date.parse(a.created_at))[0];
          if (!accepted) return null;
          return {
            challengeId: c.id,
            challengeTitle: c.title,
            value: accepted.value,
            createdAt: accepted.created_at,
          } satisfies RecentFlag;
        } catch {
          return null;
        }
      }),
    ).then((rows) => {
      if (!alive) return;
      const list = rows.filter((r): r is RecentFlag => r !== null);
      list.sort((a, b) => Date.parse(b.createdAt) - Date.parse(a.createdAt));
      setRecentFlags(list);
    });
    return () => {
      alive = false;
    };
    // solvedKey 是 solvedList 前 3 个的稳定签名，避免每次轮询重复拉取。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [solvedKey]);

  const latestFlag = recentFlags[0];
  const solvedPct = totalCount > 0 ? Math.round((solvedCount / totalCount) * 100) : 0;

  const recentList = React.useMemo(() => {
    const combined = [...solvedList, ...activeList, ...unsolvedList];
    const seen = new Set<number>();
    const out: CtfChallenge[] = [];
    for (const c of combined) {
      if (!seen.has(c.id)) {
        seen.add(c.id);
        out.push(c);
      }
      if (out.length >= 8) break;
    }
    return out;
  }, [solvedList, activeList, unsolvedList]);

  return (
    <div className="flex flex-1 flex-col gap-4 pb-8">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="text-lg font-semibold tracking-tight">CTF 概览</h1>
          <p className="text-xs text-muted-foreground">题目进度、类别分布与最近通过的 Flag</p>
        </div>
        <div className="flex items-center gap-2">
          <Button size="sm" variant="outline" asChild>
            <Link href="/ctf">
              <ListChecksIcon /> 题单
            </Link>
          </Button>
          <Button size="sm" asChild>
            <Link href="/ctf/new">
              <PlusIcon /> 新建题目
            </Link>
          </Button>
        </div>
      </div>

      {error && (
        <div className="flex items-center gap-2 rounded-md border border-red-500/30 bg-red-500/10 px-3 py-2 text-xs text-red-500">
          <span className="flex-1">加载 CTF 数据失败：{error}</span>
          <Button size="xs" variant="outline" onClick={() => void load()}>
            重试
          </Button>
        </div>
      )}

      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Card className="gap-1">
          <CardHeader className="pb-0">
            <div className="flex items-center gap-1.5 text-[10px] text-muted-foreground">
              <CircleCheckIcon className="size-3" /> 已解 / 总题数
            </div>
            <div className="flex items-baseline gap-1.5">
              <span className="text-2xl font-semibold tabular-nums">{solvedCount}</span>
              <span className="text-sm text-muted-foreground">/ {totalCount}</span>
            </div>
          </CardHeader>
          <CardContent className="flex flex-col gap-1.5">
            <Progress value={solvedPct} className="h-1.5" />
            <span className="text-[10px] text-muted-foreground">
              {solvedPct}% 已解{draftCount > 0 ? " · 草稿 " + draftCount : ""}
            </span>
          </CardContent>
        </Card>

        <Card className="gap-1">
          <CardHeader className="pb-0">
            <div className="flex items-center gap-1.5 text-[10px] text-muted-foreground">
              <ActivityIcon className="size-3" /> 解题中
            </div>
            <div className="text-2xl font-semibold tabular-nums">{activeCount}</div>
          </CardHeader>
          <CardContent className="text-[10px] text-muted-foreground">
            {activeCount > 0 ? "运行 / 排队 / 暂停的活跃尝试" : "当前没有活跃尝试"}
          </CardContent>
        </Card>

        <Card className="gap-1">
          <CardHeader className="pb-0">
            <div className="flex items-center gap-1.5 text-[10px] text-muted-foreground">
              <ClockIcon className="size-3" /> 未解
            </div>
            <div className="text-2xl font-semibold tabular-nums">{unsolvedCount}</div>
          </CardHeader>
          <CardContent className="text-[10px] text-muted-foreground">
            {unsolvedCount > 0 ? "可开始或重试的题目" : "没有待解题目"}
          </CardContent>
        </Card>

        <Card className="gap-1">
          <CardHeader className="pb-0">
            <div className="flex items-center gap-1.5 text-[10px] text-muted-foreground">
              <FlagIcon className="size-3" /> 最近通过的 Flag
            </div>
            <div className="truncate text-sm font-semibold" title={latestFlag?.value ?? undefined}>
              {latestFlag?.value ?? (solvedCount > 0 ? "已通过（flag 不回显）" : "—")}
            </div>
          </CardHeader>
          <CardContent className="text-[10px] text-muted-foreground">
            {latestFlag ? latestFlag.challengeTitle + " · " + fmtRel(latestFlag.createdAt) : "尚无已解题目"}
          </CardContent>
        </Card>
      </div>

      <SystemResourcesCard />

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-[minmax(0,5fr)_minmax(0,7fr)]">
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-sm">
              <TargetIcon className="size-4" /> 类别分布
            </CardTitle>
          </CardHeader>
          <CardContent className="flex flex-col gap-2.5">
            {totalCount === 0 ? (
              <div className="rounded-md border border-dashed py-8 text-center text-xs text-muted-foreground">
                还没有题目。新建或导入题目后这里会显示类别分布。
              </div>
            ) : (
              CATEGORY_ORDER.map((key) => {
                const meta = categoryMeta(key);
                const count = categoryCounts[key] ?? 0;
                return (
                  <div key={key} className="flex items-center gap-2 text-xs">
                    <span className={cn("w-20 shrink-0 font-medium", meta.text)}>{meta.label}</span>
                    <div className="h-2 flex-1 overflow-hidden rounded-full bg-muted">
                      <div
                        className={cn("h-full rounded-full transition-all", meta.bar)}
                        style={{ width: (count / maxCategory) * 100 + "%" }}
                      />
                    </div>
                    <span className="w-6 shrink-0 text-right font-mono tabular-nums text-muted-foreground">
                      {count}
                    </span>
                  </div>
                );
              })
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="flex-row items-center justify-between">
            <CardTitle className="flex items-center gap-2 text-sm">
              <ListChecksIcon className="size-4" /> 最近解题
            </CardTitle>
            <Button size="xs" variant="ghost" asChild>
              <Link href="/ctf">
                全部题目 <ArrowUpRightIcon />
              </Link>
            </Button>
          </CardHeader>
          <CardContent>
            {loading ? (
              <div className="py-8 text-center text-xs text-muted-foreground">加载中…</div>
            ) : recentList.length === 0 ? (
              <div className="rounded-md border border-dashed py-8 text-center text-xs text-muted-foreground">
                暂无题目，去题单开始第一道题。
              </div>
            ) : (
              <div className="flex flex-col gap-1.5">
                {recentList.map((c) => (
                  <Link
                    key={c.id}
                    href={challengeHref(c.id)}
                    className="flex flex-wrap items-center gap-x-2 gap-y-1 rounded-md border bg-muted/20 px-2.5 py-2 text-xs transition-colors hover:bg-muted/50"
                  >
                    <CategoryBadge category={c.category} />
                    <span className="min-w-0 flex-1 truncate font-medium" title={c.title}>
                      {c.title}
                    </span>
                    <span className="font-mono text-[10px] text-muted-foreground">{c.points ?? 0} pts</span>
                    <CtfChallengeStatusBadge status={c.status} />
                    <span className="w-full text-[10px] text-muted-foreground sm:w-auto">
                      {isSolved(c)
                        ? "通过于 " + fmtDateTime(c.solved_at)
                        : "更新于 " + fmtRel(c.updated_at)}
                    </span>
                  </Link>
                ))}
              </div>
            )}
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-sm">
            <FlagIcon className="size-4" /> 最近通过的 Flag
          </CardTitle>
        </CardHeader>
        <CardContent>
          {recentFlags.length === 0 ? (
            <div className="rounded-md border border-dashed py-8 text-center text-xs text-muted-foreground">
              尚无通过的 flag。Flag 通过后任务会立即停止，记录会显示在这里。
            </div>
          ) : (
            <div className="flex flex-col gap-1.5">
              {recentFlags.map((f) => (
                <div
                  key={f.challengeId + ":" + f.createdAt}
                  className="flex flex-wrap items-center gap-2 rounded-md border border-emerald-500/30 bg-emerald-500/5 px-2.5 py-2 text-xs"
                >
                  <CircleCheckIcon className="size-3.5 shrink-0 text-emerald-500" />
                  <code className="min-w-0 break-all font-mono font-semibold text-emerald-600 dark:text-emerald-400">
                    {f.value ?? "flag 已通过（不回显）"}
                  </code>
                  <Link
                    href={challengeHref(f.challengeId)}
                    className="ml-auto shrink-0 text-muted-foreground hover:text-foreground hover:underline"
                  >
                    {f.challengeTitle}
                  </Link>
                  <span className="shrink-0 text-[10px] text-muted-foreground">{fmtDateTime(f.createdAt)}</span>
                </div>
              ))}
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
