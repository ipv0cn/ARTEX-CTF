"use client";

import * as React from "react";

import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";

import {
  ArrowLeftIcon,
  CircleAlertIcon,
  CircleCheckIcon,
  CopyIcon,
  DownloadIcon,
  ExternalLinkIcon,
  FileTextIcon,
  FlagIcon,
  HistoryIcon,
  LoaderCircleIcon,
  MessageSquareIcon,
  PauseIcon,
  PencilIcon,
  PlayIcon,
  RefreshCwIcon,
  SendIcon,
  ShieldCheckIcon,
  SquareIcon,
  TimerIcon,
} from "lucide-react";
import { toast } from "sonner";

import { ExplorationGraph } from "@/components/exploration-graph";
import { Markdown } from "@/components/markdown";
import { Transcript } from "@/components/transcript";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { ScrollArea } from "@/components/ui/scroll-area";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { api, CtfAttemptConflictError } from "@/lib/api";
import type {
  Activity,
  CtfAttemptSummary,
  CtfChallenge,
  CtfFlagSubmission,
  Edge,
  Task,
  TaskLLMResolutions,
  TaskNode,
} from "@/lib/types";
import { copyText } from "@/lib/utils";

import { AttemptList } from "./attempt-list";
import { CategoryBadge, CategoryIcon } from "./category-badge";
import { challengeHints } from "./challenge-hints";
import { CtfStatusBadge, isCtfActiveStatus, isTaskTerminal } from "./ctf-status-badge";
import { FlagPanel } from "./flag-panel";
import { conversationTaskHref, editChallengeHref } from "./links";

function fmtDuration(start?: string, end?: string): string {
  if (!start) return "—";
  const s = new Date(start).getTime();
  if (!Number.isFinite(s)) return "—";
  const e = end ? new Date(end).getTime() : Date.now();
  const ms = Math.max(0, (Number.isFinite(e) ? e : Date.now()) - s);
  const m = Math.floor(ms / 60000);
  if (m < 1) return Math.floor(ms / 1000) + "s";
  if (m < 60) return m + "m";
  const h = Math.floor(m / 60);
  return h + "h " + (m % 60) + "m";
}

function fmtTokens(n?: number): string {
  if (!n) return "0";
  if (n >= 1_000_000) return (n / 1_000_000).toFixed(1) + "M";
  if (n >= 1000) return (n / 1000).toFixed(1) + "k";
  return String(n);
}

function fmtBytes(n: number): string {
  if (n >= 1 << 20) return (n / (1 << 20)).toFixed(1) + " MB";
  if (n >= 1 << 10) return (n / (1 << 10)).toFixed(1) + " KB";
  return n + " B";
}

function useLatestRef<T>(value: T) {
  const ref = React.useRef(value);
  ref.current = value;
  return ref;
}

function TaskTreeTab({ taskId, active }: { taskId: string; active: boolean }) {
  const [nodes, setNodes] = React.useState<TaskNode[]>([]);
  const [edges, setEdges] = React.useState<Edge[]>([]);
  const [error, setError] = React.useState<string | null>(null);
  const sigRef = React.useRef("");

  React.useEffect(() => {
    let cancelled = false;
    sigRef.current = "";
    const load = () => {
      api
        .explorationGraph(taskId)
        .then((g) => {
          if (cancelled) return;
          const ns = g.nodes ?? [];
          const es = g.edges ?? [];
          const sig = JSON.stringify([
            ns.map((n) => [n.id, n.type, n.state, n.priority, n.payload]),
            es.map((e) => [e.src, e.dst, e.rel]),
          ]);
          if (sig === sigRef.current) return;
          sigRef.current = sig;
          setNodes(ns);
          setEdges(es);
          setError(null);
        })
        .catch((e) => {
          if (!cancelled) setError((e as Error).message);
        });
    };
    load();
    const timer = active ? setInterval(load, 5000) : null;
    return () => {
      cancelled = true;
      if (timer) clearInterval(timer);
    };
  }, [taskId, active]);

  if (error) {
    return (
      <div className="flex h-full items-center justify-center rounded-md border border-red-500/30 bg-red-500/10 px-3 py-2 text-xs text-red-500">
        任务树加载失败：{error}
      </div>
    );
  }
  if (nodes.length === 0) {
    return (
      <div className="flex h-full flex-col items-center justify-center gap-2 rounded-lg border border-dashed text-xs text-muted-foreground">
        <HistoryIcon className="size-7 opacity-40" />
        暂无任务树节点
      </div>
    );
  }
  return (
    <div className="h-full min-h-0 overflow-hidden rounded-lg border">
      <ExplorationGraph nodes={nodes} edges={edges} className="h-full" />
    </div>
  );
}

function TranscriptTab({ taskId, active }: { taskId: string; active: boolean }) {
  const [items, setItems] = React.useState<Activity[]>([]);
  const [error, setError] = React.useState<string | null>(null);

  React.useEffect(() => {
    let cancelled = false;
    const load = () => {
      api
        .activity(taskId, { limit: 200 })
        .then((r) => {
          if (cancelled) return;
          setItems([...r.items].sort((a, b) => a.seq - b.seq));
          setError(null);
        })
        .catch((e) => {
          if (!cancelled) setError((e as Error).message);
        });
    };
    load();
    const timer = active ? setInterval(load, 4000) : null;
    return () => {
      cancelled = true;
      if (timer) clearInterval(timer);
    };
  }, [taskId, active]);

  if (error) {
    return (
      <div className="flex h-full items-center justify-center rounded-md border border-red-500/30 bg-red-500/10 px-3 py-2 text-xs text-red-500">
        对话加载失败：{error}
      </div>
    );
  }
  if (items.length === 0) {
    return (
      <div className="flex h-full flex-col items-center justify-center gap-2 rounded-lg border border-dashed text-xs text-muted-foreground">
        <MessageSquareIcon className="size-7 opacity-40" />
        尚无对话记录
      </div>
    );
  }
  return (
    <ScrollArea className="h-full rounded-lg border bg-muted/10 p-2">
      <Transcript activity={items} live={active} taskId={taskId} />
    </ScrollArea>
  );
}

function ReportTab({ taskId }: { taskId: string }) {
  const [report, setReport] = React.useState("");
  const [loading, setLoading] = React.useState(true);
  const [copied, setCopied] = React.useState(false);

  React.useEffect(() => {
    let alive = true;
    setLoading(true);
    api
      .report(taskId)
      .then((text) => {
        if (alive) setReport(text);
      })
      .catch(() => {
        if (alive) setReport("");
      })
      .finally(() => {
        if (alive) setLoading(false);
      });
    return () => {
      alive = false;
    };
  }, [taskId]);

  async function copy() {
    if (!report) return;
    const ok = await copyText(report);
    if (ok) {
      setCopied(true);
      toast.success("已复制报告");
      setTimeout(() => setCopied(false), 1500);
    } else {
      toast.error("复制失败");
    }
  }

  if (loading) {
    return (
      <div className="flex h-full items-center justify-center gap-2 rounded-lg border border-dashed text-xs text-muted-foreground">
        <LoaderCircleIcon className="size-4 animate-spin" /> 加载报告…
      </div>
    );
  }
  if (!report) {
    return (
      <div className="flex h-full flex-col items-center justify-center gap-2 rounded-lg border border-dashed text-xs text-muted-foreground">
        <FileTextIcon className="size-7 opacity-40" />
        暂无报告
      </div>
    );
  }
  return (
    <div className="flex h-full flex-col gap-2">
      <div className="flex shrink-0 justify-end">
        <Button size="xs" variant="outline" onClick={() => void copy()}>
          {copied ? <CircleCheckIcon /> : <CopyIcon />} {copied ? "已复制" : "复制 Markdown"}
        </Button>
      </div>
      <ScrollArea className="min-h-0 flex-1 rounded-lg border bg-muted/10 p-3">
        <Markdown text={report} />
      </ScrollArea>
    </div>
  );
}

export function ChallengeWorkbench({ challengeId }: { challengeId: string }) {
  const router = useRouter();
  const pathname = usePathname();
  const searchParams = useSearchParams();
  const attemptParam = searchParams.get("attempt");

  const [challenge, setChallenge] = React.useState<CtfChallenge | null>(null);
  const [attempts, setAttempts] = React.useState<CtfAttemptSummary[]>([]);
  const [submissions, setSubmissions] = React.useState<CtfFlagSubmission[]>([]);
  const [task, setTask] = React.useState<Task | null>(null);
  const [llm, setLlm] = React.useState<TaskLLMResolutions | null>(null);
  const [loading, setLoading] = React.useState(true);
  const [error, setError] = React.useState<string | null>(null);
  const [selectedTaskId, setSelectedTaskId] = React.useState<string | null>(attemptParam);
  const [starting, setStarting] = React.useState(false);
  const [acting, setActing] = React.useState<string | null>(null);
  const [retrying, setRetrying] = React.useState(false);
  const [verifyingId, setVerifyingId] = React.useState<number | null>(null);
  const [message, setMessage] = React.useState("");
  const [sending, setSending] = React.useState(false);
  const [activeTab, setActiveTab] = React.useState("tree");

  React.useEffect(() => {
    if (attemptParam) setSelectedTaskId(attemptParam);
  }, [attemptParam]);

  const loadChallengeData = React.useCallback(async () => {
    try {
      const [c, a, s] = await Promise.all([
        api.ctfChallenge(challengeId),
        api.ctfAttempts(challengeId),
        api.ctfSubmissions(challengeId),
      ]);
      setChallenge(c);
      setAttempts(a);
      setSubmissions(s);
      setError(null);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setLoading(false);
    }
  }, [challengeId]);

  React.useEffect(() => {
    void loadChallengeData();
  }, [loadChallengeData]);

  const latestAttempt = React.useMemo(
    () => [...attempts].sort((a, b) => (b.attempt_no ?? 0) - (a.attempt_no ?? 0))[0],
    [attempts],
  );

  const currentTaskId = React.useMemo(() => {
    if (selectedTaskId) {
      if (
        attempts.some((a) => a.task_id === selectedTaskId) ||
        challenge?.active_task_id === selectedTaskId ||
        task?.id === selectedTaskId
      ) {
        return selectedTaskId;
      }
    }
    const activeTaskId = challenge?.active_task_id?.trim() ? challenge.active_task_id : null;
    return activeTaskId ?? latestAttempt?.task_id ?? null;
  }, [selectedTaskId, attempts, challenge?.active_task_id, latestAttempt, task?.id]);

  const currentAttempt = React.useMemo(
    () => attempts.find((a) => a.task_id === currentTaskId),
    [attempts, currentTaskId],
  );

  const loadTask = React.useCallback(async () => {
    if (!currentTaskId) {
      setTask(null);
      setLlm(null);
      return;
    }
    try {
      const [t, r] = await Promise.all([
        api.task(currentTaskId),
        api.taskLLMResolution(currentTaskId).catch(() => null),
      ]);
      setTask(t);
      setLlm(r);
    } catch {
      /* keep last good task data */
    }
  }, [currentTaskId]);

  React.useEffect(() => {
    void loadTask();
  }, [loadTask]);

  const solved = challenge?.status === "solved" || !!challenge?.solved_at || challenge?.flag_status === "solved";
  const archived = challenge?.status === "archived" || challenge?.state === "archived";
  const draft = challenge?.status === "draft" || challenge?.state === "draft";
  const displayStatus = solved ? "solved" : (task?.status ?? currentAttempt?.status ?? challenge?.status);
  const terminalReason = task?.terminal_reason ?? currentAttempt?.terminal_reason;
  const taskTerminal = isTaskTerminal(displayStatus);
  const paused = displayStatus === "paused";

  const shouldPoll =
    !!challenge &&
    !solved &&
    !archived &&
    (isCtfActiveStatus(challenge.status) ||
      attempts.some((a) => !isTaskTerminal(a.status)) ||
      (!!task && !isTaskTerminal(task.status)));
  const shouldPollRef = useLatestRef(shouldPoll);
  const currentTaskIdRef = useLatestRef(currentTaskId);
  const loadTaskRef = useLatestRef(loadTask);

  React.useEffect(() => {
    if (!currentTaskId) return;
    const tick = () => {
      if (!shouldPollRef.current) return;
      void loadChallengeData();
      void loadTaskRef.current();
    };
    const timer = setInterval(tick, 4000);
    const onFocus = () => {
      if (shouldPollRef.current || currentTaskIdRef.current) {
        void loadChallengeData();
        void loadTaskRef.current();
      }
    };
    window.addEventListener("focus", onFocus);
    return () => {
      clearInterval(timer);
      window.removeEventListener("focus", onFocus);
    };
  }, [currentTaskId, loadChallengeData, loadTaskRef, shouldPollRef, currentTaskIdRef]);

  const activeAttemptStatus = displayStatus;
  const hasActiveAttempt = !solved && !!currentTaskId && !taskTerminal;
  const canMessage = !!currentTaskId && !solved && !archived && !taskTerminal;

  const duration = fmtDuration(
    currentAttempt?.started_at ?? currentAttempt?.created_at ?? task?.created_at,
    currentAttempt?.completed_at ?? task?.completed_at,
  );
  const totalTokens =
    currentAttempt?.tokens ?? (task?.tokens ? (task.tokens.input_tokens ?? 0) + (task.tokens.output_tokens ?? 0) : 0);
  const workerCount = task?.worker_count ?? currentAttempt?.worker_count ?? challenge?.worker_count ?? 0;
  const model =
    [llm?.worker?.model, llm?.mainagent?.model, llm?.planner?.model].find(
      (value): value is string => !!value && value.trim().length > 0,
    ) ?? "";

  function replaceAttemptQuery(taskId: string) {
    const params = new URLSearchParams(searchParams.toString());
    params.set("attempt", taskId);
    router.replace(pathname + "?" + params.toString(), { scroll: false });
  }

  function selectAttempt(taskId: string) {
    setSelectedTaskId(taskId);
    replaceAttemptQuery(taskId);
  }

  // Tab 面板高度固定后通常不会 clamp；这里再主动保持滚动位置，
  // 防止极端情况下浏览器在布局切换瞬间调整 scrollTop。
  function handleTabChange(next: string) {
    const y = typeof window === "undefined" ? 0 : window.scrollY;
    setActiveTab(next);
    if (typeof window !== "undefined") {
      requestAnimationFrame(() => {
        window.scrollTo(0, y);
      });
    }
  }

  async function refreshAfterAction() {
    await loadChallengeData();
    await loadTask();
  }

  async function startAttempt() {
    if (!challenge || starting) return;
    if (solved || archived || draft) return;
    setStarting(true);
    try {
      const res = await api.ctfStartAttempt(challengeId);
      toast.success(res.attempt_no ? "已创建尝试 #" + res.attempt_no : "已创建尝试");
      setSelectedTaskId(res.task_id);
      replaceAttemptQuery(res.task_id);
      await loadChallengeData();
    } catch (e) {
      if (e instanceof CtfAttemptConflictError && e.activeTaskId) {
        toast.info("该题已有活跃尝试，已切换到该尝试");
        selectAttempt(e.activeTaskId);
        await loadChallengeData();
      } else {
        toast.error("开始解题失败：" + (e as Error).message);
      }
    } finally {
      setStarting(false);
    }
  }

  async function control(action: "pause" | "resume") {
    if (!currentTaskId || acting) return;
    setActing(action);
    try {
      await api.controlTask(currentTaskId, action);
      toast.success(action === "pause" ? "已暂停" : "已继续");
      await refreshAfterAction();
    } catch (e) {
      toast.error((action === "pause" ? "暂停" : "继续") + "失败：" + (e as Error).message);
    } finally {
      setActing(null);
    }
  }

  async function stop() {
    if (!currentTaskId || acting) return;
    setActing("stop");
    try {
      await api.stopTask(currentTaskId);
      toast.success("已停止当前尝试");
      await refreshAfterAction();
    } catch (e) {
      toast.error("停止失败：" + (e as Error).message);
    } finally {
      setActing(null);
    }
  }

  async function retry() {
    if (retrying) return;
    if (hasActiveAttempt) {
      toast.info("当前仍有活跃尝试，请先停止或等待结束");
      return;
    }
    setRetrying(true);
    try {
      await startAttempt();
    } finally {
      setRetrying(false);
    }
  }

  async function verifySubmission(submission: CtfFlagSubmission) {
    if (verifyingId !== null) return;
    setVerifyingId(submission.id);
    try {
      await api.ctfVerifySubmission(challengeId, submission.id);
      toast.success("已人工确认，服务端将按同一硬停止规则处理");
      await refreshAfterAction();
    } catch (e) {
      toast.error("人工确认失败：" + (e as Error).message);
    } finally {
      setVerifyingId(null);
    }
  }

  async function publish() {
    if (!challenge || acting) return;
    setActing("publish");
    try {
      await api.ctfUpdate(challengeId, { state: "ready" });
      toast.success("题目已发布，可以开始解题");
      await loadChallengeData();
    } catch (e) {
      toast.error("发布失败：" + (e as Error).message);
    } finally {
      setActing(null);
    }
  }

  async function sendMessage() {
    const text = message.trim();
    if (!text || !currentTaskId || sending) return;
    setSending(true);
    try {
      await api.chat(text, currentTaskId, undefined, 0);
      setMessage("");
      toast.success("留言已发送给当前尝试的 Agent");
      setTimeout(() => void loadTask(), 500);
    } catch (e) {
      toast.error("发送失败：" + (e as Error).message);
    } finally {
      setSending(false);
    }
  }

  if (loading) {
    return (
      <div className="flex items-center gap-2 py-16 text-sm text-muted-foreground">
        <LoaderCircleIcon className="size-4 animate-spin" /> 加载题目…
      </div>
    );
  }

  if (!challenge) {
    return (
      <div className="flex flex-col items-start gap-3 py-16">
        <div className="text-sm text-red-500">加载题目失败：{error ?? "题目不存在"}</div>
        <Button variant="outline" asChild>
          <Link href="/ctf">
            <ArrowLeftIcon /> 返回题单
          </Link>
        </Button>
      </div>
    );
  }

  const readyToStart = !solved && !archived && !draft && !hasActiveAttempt;
  const hints = challengeHints(challenge);

  return (
    <div className="flex flex-1 flex-col gap-4 pb-10">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <Button variant="ghost" size="icon-sm" asChild>
              <Link href="/ctf">
                <ArrowLeftIcon />
              </Link>
            </Button>
            <CategoryIcon category={challenge.category} className="size-5" />
            <h1 className="min-w-0 text-lg font-semibold tracking-tight break-words">{challenge.title}</h1>
            <BadgePoints points={challenge.points} />
            <CtfStatusBadge status={displayStatus} terminalReason={solved ? undefined : terminalReason} />
            <FlagHeadBadge challenge={challenge} />
          </div>
          <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-0.5 pl-9 text-[11px] text-muted-foreground">
            <span>题目 #{challenge.id}</span>
            {challenge.source_event && (
              <span>
                {challenge.source_event}
                {challenge.source_year ? " " + challenge.source_year : ""}
              </span>
            )}
            <span className="inline-flex items-center gap-1">
              <TimerIcon className="size-3" /> 用时 {currentTaskId ? duration : "—"}
            </span>
            <span>{fmtTokens(totalTokens)} tokens</span>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {solved ? (
            <>
              <Button disabled>
                <PlayIcon /> 开始解题
              </Button>
              <Button variant="outline" size="sm" asChild>
                <Link href={editChallengeHref(challenge.id)}>
                  <PencilIcon /> 编辑
                </Link>
              </Button>
            </>
          ) : archived ? (
            <span className="inline-flex items-center gap-1.5 rounded-md border bg-muted/40 px-2.5 py-1 text-xs text-muted-foreground">
              <HistoryIcon className="size-3.5" /> 已归档（只读）
            </span>
          ) : draft ? (
            <>
              <Button variant="outline" size="sm" asChild>
                <Link href={editChallengeHref(challenge.id)}>
                  <PencilIcon /> 编辑
                </Link>
              </Button>
              <Button size="sm" disabled={acting === "publish"} onClick={() => void publish()}>
                {acting === "publish" ? <LoaderCircleIcon className="animate-spin" /> : <PlayIcon />}
                发布
              </Button>
            </>
          ) : (
            <>
              {hasActiveAttempt ? (
                <>
                  {paused ? (
                    <Button size="sm" disabled={!!acting} onClick={() => void control("resume")}>
                      {acting === "resume" ? <LoaderCircleIcon className="animate-spin" /> : <PlayIcon />}
                      继续
                    </Button>
                  ) : (
                    <Button size="sm" variant="outline" disabled={!!acting} onClick={() => void control("pause")}>
                      {acting === "pause" ? <LoaderCircleIcon className="animate-spin" /> : <PauseIcon />}
                      暂停
                    </Button>
                  )}
                  <Button size="sm" variant="destructive" disabled={!!acting} onClick={() => void stop()}>
                    {acting === "stop" ? <LoaderCircleIcon className="animate-spin" /> : <SquareIcon />}
                    停止
                  </Button>
                </>
              ) : readyToStart ? (
                <Button size="sm" disabled={starting} onClick={() => void startAttempt()}>
                  {starting ? <LoaderCircleIcon className="animate-spin" /> : <PlayIcon />}
                  开始解题
                </Button>
              ) : (
                <Button size="sm" disabled={retrying} onClick={() => void retry()}>
                  {retrying ? <LoaderCircleIcon className="animate-spin" /> : <RefreshCwIcon />}
                  重试
                </Button>
              )}
              <Button variant="outline" size="sm" asChild>
                <Link href={editChallengeHref(challenge.id)}>
                  <PencilIcon /> 编辑
                </Link>
              </Button>
            </>
          )}
          {currentTaskId ? (
            <Button variant="outline" size="sm" asChild>
              <Link href={conversationTaskHref(currentTaskId)}>
                <MessageSquareIcon /> 协同会话
              </Link>
            </Button>
          ) : (
            <Button variant="outline" size="sm" disabled title="尚无尝试，无法查看协同会话">
              <MessageSquareIcon /> 协同会话
            </Button>
          )}
        </div>
      </div>

      {solved && (
        <div className="flex items-center gap-2 rounded-lg border border-emerald-500/40 bg-emerald-500/10 px-3 py-2.5 text-sm font-medium text-emerald-600 dark:text-emerald-400">
          <CircleCheckIcon className="size-4 shrink-0" />
          Flag 已通过，任务已停止
          <span className="ml-auto text-xs font-normal text-emerald-700/80 dark:text-emerald-300/80">
            开始 / 继续已禁用
          </span>
        </div>
      )}

      {archived && (
        <div className="flex items-center gap-2 rounded-lg border bg-muted/30 px-3 py-2 text-xs text-muted-foreground">
          <HistoryIcon className="size-4" /> 该题目已归档，仅可查看，不能开始或继续解题。
        </div>
      )}

      {error && (
        <div className="flex items-center gap-2 rounded-md border border-red-500/30 bg-red-500/10 px-3 py-2 text-xs text-red-500">
          <CircleAlertIcon className="size-4 shrink-0" />
          <span className="flex-1">刷新失败：{error}</span>
          <Button size="xs" variant="outline" onClick={() => void refreshAfterAction()}>
            重试
          </Button>
        </div>
      )}

      <div className="grid grid-cols-1 gap-4 xl:grid-cols-[minmax(0,1fr)_minmax(360px,420px)] xl:items-stretch">
        <div className="contents xl:order-1 xl:flex xl:h-full xl:min-w-0 xl:flex-col xl:gap-4">
          <Card className="order-1 xl:order-none">
            <CardHeader>
              <CardTitle className="flex items-center gap-2 text-sm">
                <FileTextIcon className="size-4" /> 题目信息
                <CategoryBadge category={challenge.category} className="ml-auto" />
              </CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-3">
              {challenge.description?.trim() ? (
                <div className="rounded-md border bg-muted/20 p-3">
                  <Markdown text={challenge.description} />
                </div>
              ) : (
                <div className="text-xs text-muted-foreground">暂无题面</div>
              )}

              {(challenge.files?.length ?? 0) > 0 && (
                <div className="flex flex-col gap-1.5">
                  <div className="text-xs font-medium text-muted-foreground">附件</div>
                  {challenge.files?.map((file) => (
                    <div
                      key={file.id}
                      className="flex items-center gap-2 rounded-md border bg-muted/20 px-2.5 py-2 text-xs"
                    >
                      <FileTextIcon className="size-3.5 shrink-0 text-muted-foreground" />
                      <span className="min-w-0 flex-1 truncate" title={file.filename}>
                        {file.filename}
                      </span>
                      <span className="shrink-0 text-[10px] text-muted-foreground">{fmtBytes(file.size)}</span>
                      <Button
                        size="xs"
                        variant="outline"
                        onClick={() => {
                          void api
                            .ctfDownloadFile(challenge.id, file)
                            .catch((e) => toast.error("下载失败：" + (e as Error).message));
                        }}
                      >
                        <DownloadIcon /> 下载
                      </Button>
                    </div>
                  ))}
                </div>
              )}

              <div className="flex flex-col gap-1.5">
                <div className="text-xs font-medium text-muted-foreground">目标</div>
                {challenge.connection_info?.trim() ? (
                  <div className="flex flex-wrap items-center gap-2 rounded-md border bg-muted/20 px-2.5 py-2">
                    <code className="min-w-0 flex-1 break-all font-mono text-xs">{challenge.connection_info}</code>
                    <Button
                      size="xs"
                      variant="outline"
                      onClick={() => {
                        void copyText(challenge.connection_info ?? "").then((ok) => {
                          if (ok) toast.success("已复制连接信息");
                          else toast.error("复制失败");
                        });
                      }}
                    >
                      <CopyIcon /> 复制
                    </Button>
                    {/^https?:\/\//i.test(challenge.connection_info.trim()) && (
                      <Button size="xs" variant="outline" asChild>
                        <a href={challenge.connection_info.trim()} target="_blank" rel="noreferrer">
                          <ExternalLinkIcon /> 打开
                        </a>
                      </Button>
                    )}
                  </div>
                ) : (
                  <div className="text-xs text-muted-foreground">未提供连接信息（附件题）</div>
                )}
              </div>

              {hints.length > 0 && (
                <div className="flex flex-col gap-1.5">
                  <div className="text-xs font-medium text-muted-foreground">Hints</div>
                  <div className="flex flex-col gap-1.5">
                    {hints.map((hint, idx) => (
                      <div key={idx} className="rounded-md border bg-muted/20 px-2.5 py-2 text-xs">
                        {hint.title && <div className="font-medium">{hint.title}</div>}
                        <div className="text-muted-foreground whitespace-pre-wrap">{hint.content ?? ""}</div>
                      </div>
                    ))}
                  </div>
                </div>
              )}

              {((challenge.tags?.length ?? 0) > 0 || challenge.attribution) && (
                <div className="flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
                  {challenge.tags?.map((tag) => (
                    <span key={tag} className="rounded border bg-muted/40 px-1.5 py-0.5">
                      #{tag}
                    </span>
                  ))}
                  {challenge.attribution && <span>作者：{challenge.attribution}</span>}
                </div>
              )}
            </CardContent>
          </Card>

          <Card className="order-5 xl:order-none xl:mt-auto">
            <CardContent className="pt-0">
              {!currentTaskId ? (
                <div className="flex flex-col items-center justify-center gap-2 py-14 text-xs text-muted-foreground">
                  <ShieldCheckIcon className="size-7 opacity-40" />
                  尚无尝试，开始解题后这里会显示任务树、对话与报告。
                </div>
              ) : (
                <Tabs value={activeTab} onValueChange={handleTabChange} className="gap-3 pt-4">
                  <div className="flex flex-wrap items-center gap-2">
                    <TabsList>
                      <TabsTrigger value="tree">任务树</TabsTrigger>
                      <TabsTrigger value="transcript">对话</TabsTrigger>
                      <TabsTrigger value="report">报告</TabsTrigger>
                    </TabsList>
                    <Tooltip>
                      <TooltipTrigger asChild>
                        <Button variant="ghost" size="icon-sm" onClick={() => void loadTask()}>
                          <RefreshCwIcon />
                        </Button>
                      </TooltipTrigger>
                      <TooltipContent>刷新当前尝试</TooltipContent>
                    </Tooltip>
                    <Button size="xs" variant="outline" className="ml-auto" asChild>
                      <Link href={conversationTaskHref(currentTaskId)}>
                        <MessageSquareIcon /> 在会话页打开
                      </Link>
                    </Button>
                  </div>
                  <TabsContent value="tree" className="flex-none h-[520px] max-h-[520px] min-h-[520px] overflow-hidden">
                    <TaskTreeTab taskId={currentTaskId} active={!taskTerminal && !solved} />
                  </TabsContent>
                  <TabsContent value="transcript" className="flex-none h-[520px] max-h-[520px] min-h-[520px] overflow-hidden">
                    <TranscriptTab taskId={currentTaskId} active={!taskTerminal && !solved} />
                  </TabsContent>
                  <TabsContent value="report" className="flex-none h-[520px] max-h-[520px] min-h-[520px] overflow-hidden">
                    <ReportTab taskId={currentTaskId} />
                  </TabsContent>
                </Tabs>
              )}
            </CardContent>
          </Card>
        </div>
        <div className="contents xl:order-2 xl:flex xl:h-full xl:min-w-0 xl:flex-col xl:gap-4">
          <Card className="order-2 xl:order-none">
            <CardHeader className="pb-2">
              <CardTitle className="flex items-center gap-2 text-sm">
                <ShieldCheckIcon className="size-4" /> 当前尝试
                {currentAttempt && (
                  <span className="font-mono text-[11px] font-normal text-muted-foreground">
                    #{currentAttempt.attempt_no}
                  </span>
                )}
              </CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-3">
              {currentTaskId ? (
                <div className="grid grid-cols-2 gap-2 text-xs sm:grid-cols-4">
                  <div className="rounded-md border bg-muted/20 px-2.5 py-2">
                    <div className="text-[10px] text-muted-foreground">状态</div>
                    <CtfStatusBadge
                      status={activeAttemptStatus}
                      terminalReason={solved ? undefined : terminalReason}
                      className="mt-1"
                    />
                  </div>
                  <div className="rounded-md border bg-muted/20 px-2.5 py-2">
                    <div className="text-[10px] text-muted-foreground">Worker</div>
                    <div className="mt-1 font-mono font-medium">{workerCount > 0 ? workerCount : "全局"}</div>
                  </div>
                  <div className="rounded-md border bg-muted/20 px-2.5 py-2">
                    <div className="text-[10px] text-muted-foreground">用时</div>
                    <div className="mt-1 font-mono font-medium">{duration}</div>
                  </div>
                  <div className="rounded-md border bg-muted/20 px-2.5 py-2">
                    <div className="text-[10px] text-muted-foreground">Tokens</div>
                    <div className="mt-1 font-mono font-medium">{fmtTokens(totalTokens)}</div>
                  </div>
                  <div className="col-span-2 rounded-md border bg-muted/20 px-2.5 py-2 sm:col-span-4">
                    <div className="text-[10px] text-muted-foreground">当前模型</div>
                    <div className="mt-1 truncate font-mono font-medium">{model || "—"}</div>
                  </div>
                </div>
              ) : (
                <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-dashed px-3 py-3 text-xs text-muted-foreground">
                  <span>尚未开始</span>
                  {!solved && !archived && !draft && (
                    <Button size="xs" disabled={starting} onClick={() => void startAttempt()}>
                      {starting ? <LoaderCircleIcon className="animate-spin" /> : <PlayIcon />}
                      开始解题
                    </Button>
                  )}
                </div>
              )}

              {currentTaskId && (
                <div className="flex flex-col gap-1.5">
                  <div className="flex items-center gap-1.5 text-xs font-medium text-muted-foreground">
                    <MessageSquareIcon className="size-3.5" /> 给 Agent 留言
                    <span className="ml-auto font-normal">发送到当前 attempt 的主 Agent 会话</span>
                  </div>
                  <div className="flex items-end gap-2">
                    <Textarea
                      value={message}
                      onChange={(e) => setMessage(e.target.value)}
                      placeholder={canMessage ? "补充提示、方向或题目线索…" : "当前尝试已结束，无法留言"}
                      disabled={!canMessage || sending}
                      className="[field-sizing:fixed] h-24 max-h-24 resize-none overflow-y-auto text-xs"
                    />
                    <Button
                      size="sm"
                      disabled={!canMessage || sending || !message.trim()}
                      onClick={() => void sendMessage()}
                    >
                      {sending ? <LoaderCircleIcon className="animate-spin" /> : <SendIcon />}
                      发送
                    </Button>
                  </div>
                </div>
              )}
            </CardContent>
          </Card>

          <FlagPanel
            className="order-3 xl:order-none"
            challenge={challenge}
            submissions={submissions}
            onVerify={(sub) => void verifySubmission(sub)}
            verifyingId={verifyingId}
          />

          <Card className="order-4 xl:order-none xl:mt-auto">
            <CardHeader>
              <CardTitle className="flex items-center gap-2 text-sm">
                <HistoryIcon className="size-4" /> 尝试历史
              </CardTitle>
            </CardHeader>
            <CardContent>
              <AttemptList
                attempts={attempts}
                currentTaskId={currentTaskId ?? undefined}
                onSelect={selectAttempt}
                onRetry={() => void retry()}
                retrying={retrying || starting}
                canRetry={!solved && !archived}
              />
            </CardContent>
          </Card>
        </div>
      </div>
    </div>
  );
}

function BadgePoints({ points }: { points?: number }) {
  return (
    <span className="shrink-0 rounded-md border bg-muted/40 px-1.5 py-0.5 font-mono text-[11px] font-semibold tabular-nums text-muted-foreground">
      {points ?? 0} pts
    </span>
  );
}

function FlagHeadBadge({ challenge }: { challenge: CtfChallenge }) {
  const solved = challenge.status === "solved" || !!challenge.solved_at || challenge.flag_status === "solved";
  if (solved) {
    return (
      <span className="inline-flex items-center gap-1 rounded-md border border-emerald-500/30 bg-emerald-500/10 px-2 py-0.5 text-[11px] font-medium text-emerald-500">
        <FlagIcon className="size-3" /> Flag 已通过
      </span>
    );
  }
  if (challenge.flag_status === "partial") {
    const got = challenge.got_flags ?? 0;
    const required = challenge.required_flags ?? 1;
    return (
      <span className="inline-flex items-center gap-1 rounded-md border border-amber-500/30 bg-amber-500/10 px-2 py-0.5 text-[11px] font-medium text-amber-500">
        <FlagIcon className="size-3" /> Flag {got}/{required}
      </span>
    );
  }
  const hasExpectedFlags =
    (challenge.expected_flags ?? challenge.expected_flags_count ?? 0) > 0 || !!challenge.flag_configured;
  if (!hasExpectedFlags) {
    return (
      <span className="inline-flex items-center gap-1 rounded-md border bg-muted/40 px-2 py-0.5 text-[11px] font-medium text-muted-foreground">
        <FlagIcon className="size-3" /> Flag 未设（人工确认）
      </span>
    );
  }
  return (
    <span className="inline-flex items-center gap-1 rounded-md border bg-muted/40 px-2 py-0.5 text-[11px] font-medium text-muted-foreground">
      <FlagIcon className="size-3" /> Flag 未解
    </span>
  );
}
