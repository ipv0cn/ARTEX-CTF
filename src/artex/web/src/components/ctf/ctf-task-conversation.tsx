"use client";

import * as React from "react";

import Link from "next/link";

import {
  ArrowLeftIcon,
  CircleAlertIcon,
  LoaderCircleIcon,
  MessageSquareIcon,
  RefreshCwIcon,
} from "lucide-react";

import { Transcript } from "@/components/transcript";
import { Button } from "@/components/ui/button";
import { ScrollArea } from "@/components/ui/scroll-area";
import { api } from "@/lib/api";
import type { Activity, Task } from "@/lib/types";

import { CtfStatusBadge } from "./ctf-status-badge";
import { challengeAttemptHref } from "./links";

function isTerminal(status?: string): boolean {
  return status === "done" || status === "failed" || status === "timeout";
}

// 单个 CTF attempt 的只读协同会话：只加载该 task 的 activity，
// 与普通 /chat 会话相互隔离。
export function CtfTaskConversation({ taskId }: { taskId: string }) {
  const [task, setTask] = React.useState<Task | null>(null);
  const [loading, setLoading] = React.useState(true);
  const [loadError, setLoadError] = React.useState<string | null>(null);
  const [activities, setActivities] = React.useState<Activity[]>([]);
  const [activityLoading, setActivityLoading] = React.useState(true);
  const [activityError, setActivityError] = React.useState<string | null>(null);
  const taskSeq = React.useRef(0);
  const activitySeq = React.useRef(0);

  const loadTask = React.useCallback(
    async (silent = false) => {
      const seq = ++taskSeq.current;
      if (!silent) setLoading(true);
      try {
        const t = await api.task(taskId);
        if (seq !== taskSeq.current) return;
        setTask(t);
        setLoadError(null);
      } catch (e) {
        if (seq === taskSeq.current && !silent) setLoadError((e as Error).message);
      } finally {
        if (seq === taskSeq.current && !silent) setLoading(false);
      }
    },
    [taskId],
  );

  const loadActivity = React.useCallback(
    async (silent = false) => {
      const seq = ++activitySeq.current;
      if (!silent) setActivityLoading(true);
      try {
        const resp = await api.activity(taskId, { limit: 500 });
        if (seq !== activitySeq.current) return;
        setActivities([...resp.items].sort((a, b) => a.seq - b.seq));
        setActivityError(null);
      } catch (e) {
        if (seq === activitySeq.current && !silent) setActivityError((e as Error).message);
      } finally {
        if (seq === activitySeq.current && !silent) setActivityLoading(false);
      }
    },
    [taskId],
  );

  React.useEffect(() => {
    setTask(null);
    setActivities([]);
    setLoadError(null);
    setActivityError(null);
    void loadTask();
    void loadActivity();
    return () => {
      taskSeq.current++;
      activitySeq.current++;
    };
  }, [taskId, loadTask, loadActivity]);

  const active = !!task && !isTerminal(task.status);

  React.useEffect(() => {
    if (!active) return;
    const timer = setInterval(() => {
      void loadTask(true);
      void loadActivity(true);
    }, 4000);
    return () => clearInterval(timer);
  }, [active, loadTask, loadActivity]);

  if (loading && !task) {
    return (
      <div className="flex flex-1 items-center justify-center gap-2 text-xs text-muted-foreground">
        <LoaderCircleIcon className="size-4 animate-spin" /> 加载题目会话…
      </div>
    );
  }

  if (loadError && !task) {
    return (
      <div className="flex flex-1 flex-col items-center justify-center gap-2 text-xs text-muted-foreground">
        <div className="flex items-center gap-2 text-red-500">
          <CircleAlertIcon className="size-4" /> 题目会话加载失败：{loadError}
        </div>
        <Button
          size="xs"
          variant="outline"
          onClick={() => {
            void loadTask();
            void loadActivity();
          }}
        >
          重试
        </Button>
      </div>
    );
  }

  const title = task?.name || (task?.challenge_id != null ? "题目 #" + task.challenge_id : "题目会话");
  const workbenchHref =
    task?.challenge_id != null ? challengeAttemptHref(task.challenge_id, taskId) : "/ctf";

  return (
    <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
      <div className="flex shrink-0 flex-wrap items-start justify-between gap-2 border-b p-3">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <MessageSquareIcon className="size-4 shrink-0 text-muted-foreground" />
            <h1 className="min-w-0 truncate text-base font-semibold tracking-tight" title={title}>
              {title}
            </h1>
            <CtfStatusBadge status={task?.status} terminalReason={task?.terminal_reason} />
            <span className="font-mono text-xs text-muted-foreground">
              attempt #{task?.attempt_no ?? "?"}
            </span>
          </div>
          {task?.goal && (
            <div className="mt-1 max-w-full truncate text-xs text-muted-foreground" title={task.goal}>
              目标：{task.goal}
            </div>
          )}
        </div>
        <div className="flex shrink-0 items-center gap-2">
          <Button size="sm" variant="outline" asChild>
            <Link href={workbenchHref}>
              <ArrowLeftIcon /> 题目工作台
            </Link>
          </Button>
          <Button
            size="sm"
            variant="ghost"
            onClick={() => {
              void loadTask();
              void loadActivity();
            }}
          >
            <RefreshCwIcon /> 刷新
          </Button>
        </div>
      </div>

      {activityLoading ? (
        <div className="flex flex-1 items-center justify-center gap-2 text-xs text-muted-foreground">
          <LoaderCircleIcon className="size-4 animate-spin" /> 加载协同会话…
        </div>
      ) : activityError ? (
        <div className="flex flex-1 flex-col items-center justify-center gap-2 text-xs text-muted-foreground">
          <div className="flex items-center gap-2 text-red-500">
            <CircleAlertIcon className="size-4" /> 协同会话加载失败：{activityError}
          </div>
          <Button size="xs" variant="outline" onClick={() => void loadActivity()}>
            重试
          </Button>
        </div>
      ) : activities.length === 0 ? (
        <div className="flex flex-1 flex-col items-center justify-center gap-2 text-xs text-muted-foreground">
          <MessageSquareIcon className="size-8 opacity-40" />
          暂无协同会话记录
        </div>
      ) : (
        <ScrollArea type="auto" className="min-h-0 min-w-0 flex-1 p-3">
          <Transcript
            activity={activities}
            live={active}
            taskId={taskId}
            fetchDetail={(seq) => api.activityDetail(seq, taskId).then((r) => r.detail ?? "")}
          />
        </ScrollArea>
      )}
    </div>
  );
}
