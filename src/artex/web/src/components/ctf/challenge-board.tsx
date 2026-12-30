"use client";

import * as React from "react";

import Link from "next/link";
import { useRouter } from "next/navigation";

import {
  ArrowDownWideNarrowIcon,
  CircleAlertIcon,
  FlagIcon,
  type LucideIcon,
  PlusIcon,
  RefreshCwIcon,
  SearchIcon,
  UploadIcon,
  XIcon,
} from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { api, CtfAttemptConflictError } from "@/lib/api";
import type { CtfChallenge } from "@/lib/types";
import { cn } from "@/lib/utils";

import { CATEGORY_ORDER, categoryMeta, normalizeCategory } from "./category-badge";
import { ChallengeCard } from "./challenge-card";
import { ChallengeImportDialog } from "./challenge-import-dialog";
import { CtfChallengeStatusBadge, isCtfActiveStatus } from "./ctf-status-badge";
import { challengeAttemptHref } from "./links";

const STATUS_FILTERS = [
  { value: "all", label: "全部状态" },
  { value: "unsolved", label: "未解" },
  { value: "active", label: "解题中" },
  { value: "solved", label: "已解" },
  { value: "failed", label: "失败/停止" },
];

const SORT_OPTIONS = [
  { value: "default", label: "默认排序" },
  { value: "points", label: "分值降序" },
  { value: "status", label: "状态优先" },
];

const STATUS_WEIGHT: Record<string, number> = {
  running: 0,
  queued: 1,
  paused: 2,
  failed: 3,
  timeout: 4,
  stopped: 5,
  unsolved: 6,
  draft: 7,
  solved: 8,
  archived: 9,
};

function matchesStatus(challenge: CtfChallenge, filter: string): boolean {
  if (filter === "all") return true;
  if (filter === "unsolved") return challenge.status === "unsolved" || challenge.status === "draft";
  if (filter === "active") return isCtfActiveStatus(challenge.status);
  if (filter === "solved") return challenge.status === "solved" || !!challenge.solved_at;
  if (filter === "failed") return ["failed", "timeout", "stopped"].includes(challenge.status);
  return true;
}

function matchesSearch(challenge: CtfChallenge, q: string): boolean {
  if (!q) return true;
  const needle = q.trim().toLowerCase();
  if (!needle) return true;
  const haystack = [
    challenge.title,
    challenge.category,
    String(challenge.id),
    ...(challenge.tags ?? []),
    ...(challenge.topics ?? []),
    challenge.source_event ?? "",
  ]
    .join(" ")
    .toLowerCase();
  return haystack.includes(needle);
}

export function ChallengeBoard() {
  const router = useRouter();
  const [challenges, setChallenges] = React.useState<CtfChallenge[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [error, setError] = React.useState<string | null>(null);
  const [query, setQuery] = React.useState("");
  const [statusFilter, setStatusFilter] = React.useState("all");
  const [category, setCategory] = React.useState("all");
  const [hideSolved, setHideSolved] = React.useState(false);
  const [sort, setSort] = React.useState("default");
  const [startingId, setStartingId] = React.useState<number | null>(null);
  const [importOpen, setImportOpen] = React.useState(false);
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

  // 有活跃 attempt 时 5s 轮询；页面聚焦与操作后再刷新。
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

  const visible = React.useMemo(() => {
    return challenges.filter((c) => {
      if (c.status === "archived" || c.state === "archived") return false;
      if (hideSolved && (c.status === "solved" || !!c.solved_at || c.flag_status === "solved")) return false;
      if (!matchesSearch(c, query)) return false;
      if (!matchesStatus(c, statusFilter)) return false;
      return true;
    });
  }, [challenges, hideSolved, query, statusFilter]);

  const countsByCategory = React.useMemo(() => {
    const counts: Record<string, number> = {};
    for (const c of visible) {
      const key = normalizeCategory(c.category);
      counts[key] = (counts[key] ?? 0) + 1;
    }
    return counts;
  }, [visible]);

  const cards = React.useMemo(() => {
    const list = visible.filter((c) => category === "all" || normalizeCategory(c.category) === category);
    const pointsOf = (c: CtfChallenge) => c.points ?? 0;
    return [...list].sort((a, b) => {
      if (sort === "points") return pointsOf(b) - pointsOf(a) || a.id - b.id;
      if (sort === "status") {
        const wa = STATUS_WEIGHT[a.status] ?? 50;
        const wb = STATUS_WEIGHT[b.status] ?? 50;
        return wa - wb || pointsOf(b) - pointsOf(a) || a.id - b.id;
      }
      const ca = CATEGORY_ORDER.indexOf(normalizeCategory(a.category));
      const cb = CATEGORY_ORDER.indexOf(normalizeCategory(b.category));
      return (ca < 0 ? 99 : ca) - (cb < 0 ? 99 : cb) || pointsOf(b) - pointsOf(a) || a.id - b.id;
    });
  }, [visible, category, sort]);

  async function start(challenge: CtfChallenge) {
    setStartingId(challenge.id);
    try {
      const res = await api.ctfStartAttempt(challenge.id);
      toast.success(res.attempt_no ? `已创建尝试 #${res.attempt_no}` : "已创建尝试");
      router.push(challengeAttemptHref(challenge.id, res.task_id));
    } catch (e) {
      if (e instanceof CtfAttemptConflictError && e.activeTaskId) {
        toast.info("该题已有活跃尝试，正在跳转…");
        router.push(challengeAttemptHref(challenge.id, e.activeTaskId));
      } else {
        toast.error(`开始解题失败：${(e as Error).message}`);
        void load();
      }
    } finally {
      setStartingId(null);
    }
  }

  return (
    <div className="flex flex-1 flex-col gap-4 pb-8">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="text-lg font-semibold tracking-tight">题单</h1>
          <p className="text-xs text-muted-foreground">按类别筛选题目，开始解题后进入工作台跟踪状态与 Flag。</p>
        </div>
        <div className="flex items-center gap-2">
          <Button variant="outline" size="sm" onClick={() => setImportOpen(true)}>
            <UploadIcon /> 导入
          </Button>
          <Button size="sm" asChild>
            <Link href="/ctf/new">
              <PlusIcon /> 新建题目
            </Link>
          </Button>
        </div>
      </div>

      <Card className="flex flex-col gap-3 p-3">
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative w-full sm:max-w-xs">
            <SearchIcon className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="搜索题名 / 标签 / 题号"
              className="pl-8"
            />
            {query && (
              <button
                type="button"
                aria-label="清除搜索"
                onClick={() => setQuery("")}
                className="absolute top-1/2 right-2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
              >
                <XIcon className="size-4" />
              </button>
            )}
          </div>
          <Select value={statusFilter} onValueChange={setStatusFilter}>
            <SelectTrigger className="w-[140px]">
              <SelectValue placeholder="状态" />
            </SelectTrigger>
            <SelectContent>
              {STATUS_FILTERS.map((s) => (
                <SelectItem key={s.value} value={s.value}>
                  {s.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Select value={sort} onValueChange={setSort}>
            <SelectTrigger className="w-[140px]">
              <ArrowDownWideNarrowIcon className="size-3.5 text-muted-foreground" />
              <SelectValue placeholder="排序" />
            </SelectTrigger>
            <SelectContent>
              {SORT_OPTIONS.map((s) => (
                <SelectItem key={s.value} value={s.value}>
                  {s.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <div className="ml-auto flex cursor-pointer items-center gap-2 text-xs text-muted-foreground">
            <Switch checked={hideSolved} onCheckedChange={setHideSolved} aria-label="隐藏已解" />
            <FlagIcon className="size-3.5" /> 隐藏已解
          </div>
          <Button variant="ghost" size="icon-sm" onClick={() => void load()} title="刷新">
            <RefreshCwIcon className={cn(hasActive && "animate-spin [animation-duration:3s]")} />
          </Button>
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            onClick={() => setCategory("all")}
            className={cn(
              "inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 text-xs font-medium transition-colors",
              category === "all"
                ? "border-primary bg-primary/10 text-foreground"
                : "border-transparent bg-muted/50 text-muted-foreground hover:bg-muted",
            )}
          >
            全部
            <span className="font-mono text-[10px] tabular-nums opacity-70">{visible.length}</span>
          </button>
          {CATEGORY_ORDER.map((key) => {
            const meta = categoryMeta(key);
            const Icon: LucideIcon = meta.icon;
            const count = countsByCategory[key] ?? 0;
            return (
              <button
                key={key}
                type="button"
                onClick={() => setCategory(key)}
                className={cn(
                  "inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 text-xs font-medium transition-colors",
                  category === key
                    ? cn("border-current", meta.text, meta.bg)
                    : "border-transparent bg-muted/50 text-muted-foreground hover:bg-muted",
                )}
              >
                <Icon className="size-3.5" />
                {meta.label}
                <span className="font-mono text-[10px] tabular-nums opacity-70">{count}</span>
              </button>
            );
          })}
        </div>
      </Card>

      {error && (
        <div className="flex items-center gap-2 rounded-md border border-red-500/30 bg-red-500/10 px-3 py-2 text-xs text-red-500">
          <CircleAlertIcon className="size-4 shrink-0" />
          <span className="flex-1">加载题目失败：{error}</span>
          <Button size="xs" variant="outline" onClick={() => void load()}>
            重试
          </Button>
        </div>
      )}

      {loading ? (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-4">
          {Array.from({ length: 6 }).map((_, i) => (
            <Skeleton key={i} className="h-[196px] rounded-xl" />
          ))}
        </div>
      ) : cards.length === 0 ? (
        <div className="flex flex-col items-center justify-center gap-3 rounded-xl border border-dashed py-16 text-center">
          <FlagIcon className="size-9 text-muted-foreground/40" />
          <div className="text-sm font-medium">{challenges.length === 0 ? "还没有题目" : "没有匹配的题目"}</div>
          <div className="text-xs text-muted-foreground">
            {challenges.length === 0
              ? "新建一道题或导入 challenge.yml / challenge.json。"
              : "调整搜索 / 状态 / 类别筛选，或关闭“隐藏已解”。"}
          </div>
          {challenges.length === 0 && (
            <div className="flex gap-2">
              <Button size="sm" variant="outline" onClick={() => setImportOpen(true)}>
                <UploadIcon /> 导入题目
              </Button>
              <Button size="sm" asChild>
                <Link href="/ctf/new">
                  <PlusIcon /> 新建题目
                </Link>
              </Button>
            </div>
          )}
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-4">
          {cards.map((challenge) => (
            <ChallengeCard
              key={challenge.id}
              challenge={challenge}
              onStart={start}
              starting={startingId === challenge.id}
            />
          ))}
        </div>
      )}

      {statusFilter !== "all" && (
        <div className="flex items-center gap-2 text-[11px] text-muted-foreground">
          当前筛选：
          <CtfChallengeStatusBadge
            status={statusFilter === "active" ? "running" : statusFilter}
            label={STATUS_FILTERS.find((s) => s.value === statusFilter)?.label}
          />
        </div>
      )}

      <ChallengeImportDialog open={importOpen} onOpenChange={setImportOpen} onImported={() => void load()} />
    </div>
  );
}
