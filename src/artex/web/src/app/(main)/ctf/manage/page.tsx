"use client";

import * as React from "react";

import Link from "next/link";
import { useRouter } from "next/navigation";

import {
  ArchiveIcon,
  ChevronDownIcon,
  CircleAlertIcon,
  DatabaseIcon,
  HistoryIcon,
  PencilIcon,
  PlayIcon,
  PlusIcon,
  RefreshCwIcon,
  SearchIcon,
  Trash2Icon,
  UploadIcon,
  XIcon,
} from "lucide-react";
import { toast } from "sonner";

import { AttemptList } from "@/components/ctf/attempt-list";
import { CATEGORY_ORDER, CategoryBadge, categoryMeta, normalizeCategory } from "@/components/ctf/category-badge";
import { ChallengeImportDialog } from "@/components/ctf/challenge-import-dialog";
import { CtfChallengeStatusBadge, isCtfActiveStatus } from "@/components/ctf/ctf-status-badge";
import { challengeAttemptHref, challengeHref, editChallengeHref } from "@/components/ctf/links";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { api, CtfAttemptConflictError } from "@/lib/api";
import type { CtfAttemptSummary, CtfChallenge } from "@/lib/types";
import { cn } from "@/lib/utils";

const STATUS_OPTIONS = [
  { value: "all", label: "全部状态" },
  { value: "draft", label: "草稿" },
  { value: "unsolved", label: "未解" },
  { value: "running", label: "解题中" },
  { value: "paused", label: "已暂停" },
  { value: "solved", label: "已解" },
  { value: "failed", label: "失败/超时/停止" },
  { value: "archived", label: "已归档" },
];

function matchesStatus(c: CtfChallenge, filter: string): boolean {
  if (filter === "all") return true;
  if (filter === "running") return c.status === "running" || c.status === "queued";
  if (filter === "failed") return ["failed", "timeout", "stopped"].includes(c.status);
  if (filter === "solved") return c.status === "solved" || !!c.solved_at;
  return c.status === filter;
}

function fmtDateTime(ts?: string): string {
  if (!ts) return "—";
  const d = new Date(ts);
  if (Number.isNaN(d.getTime())) return ts;
  return d.toLocaleString();
}

function flagSummary(c: CtfChallenge): string {
  const solved = c.status === "solved" || !!c.solved_at || c.flag_status === "solved";
  if (solved) return "已通过";
  const required = c.required_flags ?? c.required_flag_count ?? 1;
  const got = c.got_flags ?? 0;
  if (c.flag_status === "partial" || (got > 0 && got < required)) return got + "/" + required;
  if (
    c.flag_configured ||
    (c.expected_flags ?? c.expected_flags_count ?? 0) > 0 ||
    (c.flag_status && c.flag_status !== "none")
  ) {
    return "已设置";
  }
  return "未设置";
}

export default function CtfManagePage() {
  const router = useRouter();
  const [challenges, setChallenges] = React.useState<CtfChallenge[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [error, setError] = React.useState<string | null>(null);
  const [query, setQuery] = React.useState("");
  const [categoryFilter, setCategoryFilter] = React.useState("all");
  const [statusFilter, setStatusFilter] = React.useState("all");
  const [importOpen, setImportOpen] = React.useState(false);
  const [startingId, setStartingId] = React.useState<number | null>(null);
  const [archivingId, setArchivingId] = React.useState<number | null>(null);
  const [selected, setSelected] = React.useState<Set<number>>(new Set());
  const [deleteTarget, setDeleteTarget] = React.useState<CtfChallenge | null>(null);
  const [deleting, setDeleting] = React.useState(false);
  const [expandedId, setExpandedId] = React.useState<number | null>(null);
  const [attemptCache, setAttemptCache] = React.useState<Record<number, CtfAttemptSummary[]>>({});
  const [loadingAttempts, setLoadingAttempts] = React.useState<number | null>(null);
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
    const timer = setInterval(() => {
      if (activeRef.current) void load();
    }, 5000);
    const onFocus = () => void load();
    window.addEventListener("focus", onFocus);
    return () => {
      clearInterval(timer);
      window.removeEventListener("focus", onFocus);
    };
  }, [load]);

  const filtered = React.useMemo(() => {
    const needle = query.trim().toLowerCase();
    return challenges.filter((c) => {
      if (!matchesStatus(c, statusFilter)) return false;
      if (categoryFilter !== "all" && normalizeCategory(c.category) !== categoryFilter) return false;
      if (!needle) return true;
      return [c.title, String(c.id), c.category, ...(c.tags ?? []), c.source_event ?? ""]
        .join(" ")
        .toLowerCase()
        .includes(needle);
    });
  }, [challenges, query, statusFilter, categoryFilter]);

  const selectable = filtered.filter((c) => c.status !== "archived" && c.state !== "archived");
  const allSelected = selectable.length > 0 && selectable.every((c) => selected.has(c.id));
  const someSelected = selectable.some((c) => selected.has(c.id));

  function toggleSelected(id: number, checked: boolean) {
    setSelected((prev) => {
      const next = new Set(prev);
      if (checked) next.add(id);
      else next.delete(id);
      return next;
    });
  }

  function toggleAll(checked: boolean) {
    setSelected((prev) => {
      const next = new Set(prev);
      for (const c of selectable) {
        if (checked) next.add(c.id);
        else next.delete(c.id);
      }
      return next;
    });
  }

  async function start(challenge: CtfChallenge) {
    setStartingId(challenge.id);
    try {
      const res = await api.ctfStartAttempt(challenge.id);
      toast.success(res.attempt_no ? "已创建尝试 #" + res.attempt_no : "已创建尝试");
      router.push(challengeAttemptHref(challenge.id, res.task_id));
    } catch (e) {
      if (e instanceof CtfAttemptConflictError && e.activeTaskId) {
        toast.info("该题已有活跃尝试，正在跳转…");
        router.push(challengeAttemptHref(challenge.id, e.activeTaskId));
      } else {
        toast.error("开始解题失败：" + (e as Error).message);
        void load();
      }
    } finally {
      setStartingId(null);
    }
  }

  async function archive(challenge: CtfChallenge) {
    setArchivingId(challenge.id);
    try {
      await api.ctfArchive(challenge.id);
      toast.success("已归档：" + challenge.title);
      await load();
    } catch (e) {
      toast.error("归档失败：" + (e as Error).message);
    } finally {
      setArchivingId(null);
    }
  }

  async function archiveSelected() {
    const ids = [...selected].filter((id) => selectable.some((c) => c.id === id));
    if (ids.length === 0) return;
    setArchivingId(-1);
    try {
      const results = await Promise.allSettled(ids.map((id) => api.ctfArchive(id)));
      const ok = results.filter((r) => r.status === "fulfilled").length;
      const failed = results.length - ok;
      toast.success("批量归档完成：成功 " + ok + (failed ? "，失败 " + failed : ""));
      setSelected(new Set());
      await load();
    } finally {
      setArchivingId(null);
    }
  }

  async function confirmDelete() {
    if (!deleteTarget) return;
    setDeleting(true);
    try {
      await api.ctfDelete(deleteTarget.id);
      toast.success("已删除草稿：" + deleteTarget.title);
      setDeleteTarget(null);
      await load();
    } catch (e) {
      toast.error("删除失败：" + (e as Error).message);
    } finally {
      setDeleting(false);
    }
  }

  async function toggleExpand(challenge: CtfChallenge) {
    if (expandedId === challenge.id) {
      setExpandedId(null);
      return;
    }
    setExpandedId(challenge.id);
    if (!attemptCache[challenge.id]) {
      setLoadingAttempts(challenge.id);
      try {
        const attempts = await api.ctfAttempts(challenge.id);
        setAttemptCache((prev) => ({ ...prev, [challenge.id]: attempts }));
      } catch (e) {
        toast.error("加载尝试历史失败：" + (e as Error).message);
      } finally {
        setLoadingAttempts(null);
      }
    }
  }

  const columns = 10;

  return (
    <div className="flex flex-1 flex-col gap-4 pb-8">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="text-lg font-semibold tracking-tight">题库管理</h1>
          <p className="text-xs text-muted-foreground">新增、导入、编辑、归档题目；预期 flag 可选，只存哈希、不回显。</p>
        </div>
        <div className="flex items-center gap-2">
          <Button variant="outline" size="sm" onClick={() => setImportOpen(true)}>
            <UploadIcon /> 导入
          </Button>
          <Button size="sm" asChild>
            <Link href="/ctf/new">
              <PlusIcon /> 新建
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
              placeholder="搜索题名 / 题号 / 标签"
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
          <Select value={categoryFilter} onValueChange={setCategoryFilter}>
            <SelectTrigger className="w-[140px]">
              <SelectValue placeholder="类别" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">全部类别</SelectItem>
              {CATEGORY_ORDER.map((key) => (
                <SelectItem key={key} value={key}>
                  {categoryMeta(key).label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Select value={statusFilter} onValueChange={setStatusFilter}>
            <SelectTrigger className="w-[150px]">
              <SelectValue placeholder="状态" />
            </SelectTrigger>
            <SelectContent>
              {STATUS_OPTIONS.map((s) => (
                <SelectItem key={s.value} value={s.value}>
                  {s.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Button
            variant="outline"
            size="sm"
            disabled={selected.size === 0 || archivingId === -1}
            onClick={() => void archiveSelected()}
            className="ml-auto"
          >
            <ArchiveIcon /> 批量归档{selected.size > 0 ? " (" + selected.size + ")" : ""}
          </Button>
          <Button variant="ghost" size="icon-sm" onClick={() => void load()} title="刷新">
            <RefreshCwIcon className={cn(hasActive && "animate-spin [animation-duration:3s]")} />
          </Button>
        </div>
        <div className="text-[11px] text-muted-foreground">
          共 {challenges.length} 题 · 当前筛选 {filtered.length} 题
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

      <Card className="overflow-hidden p-0">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="w-10">
                <Checkbox
                  checked={allSelected ? true : someSelected ? "indeterminate" : false}
                  onCheckedChange={(checked) => toggleAll(checked === true)}
                  aria-label="选择全部"
                />
              </TableHead>
              <TableHead className="w-14 font-mono">ID</TableHead>
              <TableHead>题名</TableHead>
              <TableHead>题类</TableHead>
              <TableHead className="text-right">分值</TableHead>
              <TableHead>Flag</TableHead>
              <TableHead className="text-right">尝试</TableHead>
              <TableHead>状态</TableHead>
              <TableHead>来源</TableHead>
              <TableHead>更新时间</TableHead>
              <TableHead className="text-right">操作</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {loading ? (
              <TableRow>
                <TableCell colSpan={columns} className="py-12 text-center text-xs text-muted-foreground">
                  加载中…
                </TableCell>
              </TableRow>
            ) : filtered.length === 0 ? (
              <TableRow>
                <TableCell colSpan={columns} className="py-12 text-center text-xs text-muted-foreground">
                  <DatabaseIcon className="mx-auto mb-2 size-7 opacity-40" />
                  没有匹配的题目
                </TableCell>
              </TableRow>
            ) : (
              filtered.map((challenge) => {
                const solved =
                  challenge.status === "solved" || !!challenge.solved_at || challenge.flag_status === "solved";
                const active = isCtfActiveStatus(challenge.status) || !!challenge.active_task_id;
                const draft = challenge.status === "draft" || challenge.state === "draft";
                const archived = challenge.status === "archived" || challenge.state === "archived";
                const canStart = !solved && !active && !draft && !archived;
                const expanded = expandedId === challenge.id;
                const attempts = attemptCache[challenge.id] ?? challenge.attempts_summary ?? [];
                return (
                  <React.Fragment key={challenge.id}>
                    <TableRow className={cn(solved && "opacity-70", expanded && "border-b-0 bg-muted/20")}>
                      <TableCell>
                        <Checkbox
                          checked={selected.has(challenge.id)}
                          disabled={archived}
                          onCheckedChange={(checked) => toggleSelected(challenge.id, checked === true)}
                          aria-label={"选择题目 " + challenge.title}
                        />
                      </TableCell>
                      <TableCell className="font-mono text-xs text-muted-foreground">{challenge.id}</TableCell>
                      <TableCell className="max-w-[280px]">
                        <div className="flex items-center gap-1.5">
                          <Button
                            size="icon-xs"
                            variant="ghost"
                            onClick={() => void toggleExpand(challenge)}
                            title="展开最近尝试"
                          >
                            <ChevronDownIcon className={cn("transition-transform", expanded && "rotate-180")} />
                          </Button>
                          <Link
                            href={challengeHref(challenge.id)}
                            className="min-w-0 truncate font-medium hover:underline"
                            title={challenge.title}
                          >
                            {challenge.title}
                          </Link>
                        </div>
                      </TableCell>
                      <TableCell>
                        <CategoryBadge category={challenge.category} />
                      </TableCell>
                      <TableCell className="text-right font-mono text-xs">{challenge.points ?? 0}</TableCell>
                      <TableCell className="text-xs">{flagSummary(challenge)}</TableCell>
                      <TableCell className="text-right font-mono text-xs">{challenge.attempts_count ?? 0}</TableCell>
                      <TableCell>
                        <CtfChallengeStatusBadge status={challenge.status} />
                      </TableCell>
                      <TableCell className="text-xs text-muted-foreground">
                        {challenge.source_format || "manual"}
                      </TableCell>
                      <TableCell className="text-xs text-muted-foreground">
                        {fmtDateTime(challenge.updated_at)}
                      </TableCell>
                      <TableCell>
                        <div className="flex items-center justify-end gap-1">
                          {canStart && (
                            <Button
                              size="xs"
                              variant="outline"
                              disabled={startingId === challenge.id}
                              onClick={() => void start(challenge)}
                            >
                              <PlayIcon /> 开始
                            </Button>
                          )}
                          <Button size="icon-xs" variant="ghost" asChild title="编辑">
                            <Link href={editChallengeHref(challenge.id)}>
                              <PencilIcon />
                            </Link>
                          </Button>
                          {!archived && (
                            <Button
                              size="icon-xs"
                              variant="ghost"
                              disabled={archivingId === challenge.id}
                              onClick={() => void archive(challenge)}
                              title="归档"
                            >
                              <ArchiveIcon />
                            </Button>
                          )}
                          {draft && (
                            <Button
                              size="icon-xs"
                              variant="ghost"
                              onClick={() => setDeleteTarget(challenge)}
                              title="删除（仅草稿）"
                            >
                              <Trash2Icon />
                            </Button>
                          )}
                        </div>
                      </TableCell>
                    </TableRow>
                    {expanded && (
                      <TableRow className="bg-muted/10 hover:bg-muted/10">
                        <TableCell colSpan={columns} className="px-4 py-3">
                          {loadingAttempts === challenge.id ? (
                            <div className="text-xs text-muted-foreground">加载尝试历史…</div>
                          ) : (
                            <AttemptList
                              attempts={attempts}
                              currentTaskId={challenge.active_task_id}
                              onSelect={(taskId) => router.push(challengeAttemptHref(challenge.id, taskId))}
                              canRetry={false}
                            />
                          )}
                        </TableCell>
                      </TableRow>
                    )}
                  </React.Fragment>
                );
              })
            )}
          </TableBody>
        </Table>
      </Card>

      <div className="flex items-center gap-1.5 text-[11px] text-muted-foreground">
        <HistoryIcon className="size-3.5" />
        删除仅限草稿；已用题目请归档以保留尝试与提交记录。
      </div>

      <ChallengeImportDialog open={importOpen} onOpenChange={setImportOpen} onImported={() => void load()} />

      <AlertDialog open={!!deleteTarget} onOpenChange={(open) => !open && setDeleteTarget(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>删除草稿题目</AlertDialogTitle>
            <AlertDialogDescription>
              将永久删除「{deleteTarget?.title ?? ""}」及其附件与预期 flag，操作不可恢复。
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>取消</AlertDialogCancel>
            <AlertDialogAction disabled={deleting} onClick={() => void confirmDelete()}>
              {deleting ? "删除中…" : "确认删除"}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
