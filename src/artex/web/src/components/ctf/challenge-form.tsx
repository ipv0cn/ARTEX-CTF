"use client";

import * as React from "react";

import Link from "next/link";
import { useRouter } from "next/navigation";

import {
  ArrowLeftIcon,
  ChevronDownIcon,
  FileTextIcon,
  LoaderCircleIcon,
  PaperclipIcon,
  PlayIcon,
  PlusIcon,
  SaveIcon,
  UploadIcon,
  XIcon,
} from "lucide-react";
import { toast } from "sonner";

import { Markdown } from "@/components/markdown";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { api, CtfAttemptConflictError } from "@/lib/api";
import type { CtfChallenge, CtfChallengeInput, CtfFile } from "@/lib/types";
import { cn } from "@/lib/utils";

import { CATEGORY_ORDER, categoryMeta } from "./category-badge";
import { challengeHints } from "./challenge-hints";
import { challengeAttemptHref, challengeHref } from "./links";

interface FormState {
  title: string;
  category: string;
  points: string;
  difficulty: string;
  type: string;
  description: string;
  connection_info: string;
  tags: string;
  source_event: string;
  source_year: string;
  attribution: string;
  flag_format: string;
  flag_logic: string;
  required_flag_count: string;
  timeout_seconds: string;
  worker_count: string;
  max_attempts: string;
  topics: string;
  hints: string;
  state: string;
}

const EMPTY_FORM: FormState = {
  title: "",
  category: "web",
  points: "100",
  difficulty: "",
  type: "attachment",
  description: "",
  connection_info: "",
  tags: "",
  source_event: "",
  source_year: "",
  attribution: "",
  flag_format: "",
  flag_logic: "any",
  required_flag_count: "1",
  timeout_seconds: "",
  worker_count: "",
  max_attempts: "",
  topics: "",
  hints: "",
  state: "draft",
};

function splitList(value: string): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const part of value.split(/[,\n，、]/)) {
    const item = part.trim();
    if (item && !seen.has(item)) {
      seen.add(item);
      out.push(item);
    }
  }
  return out;
}

function splitLines(value: string): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const part of value.split(/\r?\n/)) {
    const item = part.trim();
    if (item && !seen.has(item)) {
      seen.add(item);
      out.push(item);
    }
  }
  return out;
}

function numOrUndefined(value: string): number | undefined {
  const trimmed = value.trim();
  if (!trimmed) return undefined;
  const n = Number(trimmed);
  return Number.isFinite(n) ? n : undefined;
}

function fmtBytes(n: number): string {
  if (n >= 1 << 20) return (n / (1 << 20)).toFixed(1) + " MB";
  if (n >= 1 << 10) return (n / (1 << 10)).toFixed(1) + " KB";
  return n + " B";
}

export function ChallengeForm({ challengeId }: { challengeId?: number | string }) {
  const router = useRouter();
  const editing = challengeId !== undefined && challengeId !== null;
  const [form, setForm] = React.useState<FormState>(EMPTY_FORM);
  const [loading, setLoading] = React.useState(editing);
  const [loadError, setLoadError] = React.useState<string | null>(null);
  const [savingMode, setSavingMode] = React.useState<"save" | "start" | null>(null);
  const [flagInputs, setFlagInputs] = React.useState<string[]>([""]);
  const [hasConfiguredFlag, setHasConfiguredFlag] = React.useState(false);
  const [flagCount, setFlagCount] = React.useState(0);
  const [existingFiles, setExistingFiles] = React.useState<CtfFile[]>([]);
  const [pendingFiles, setPendingFiles] = React.useState<File[]>([]);
  const [dragging, setDragging] = React.useState(false);
  const [advancedOpen, setAdvancedOpen] = React.useState(false);
  const [formError, setFormError] = React.useState<string | null>(null);
  const fileInputRef = React.useRef<HTMLInputElement>(null);
  const [loadedChallenge, setLoadedChallenge] = React.useState<CtfChallenge | null>(null);
  const [savedId, setSavedId] = React.useState<number | null>(editing ? Number(challengeId) : null);

  React.useEffect(() => {
    if (!editing) {
      setLoading(false);
      return;
    }
    let alive = true;
    setLoading(true);
    api
      .ctfChallenge(challengeId)
      .then((c) => {
        if (!alive) return;
        setLoadedChallenge(c);
        setForm({
          title: c.title ?? "",
          category: c.category ?? "web",
          points: c.points !== undefined && c.points !== null ? String(c.points) : "",
          difficulty: c.difficulty ?? "",
          type: c.type ?? "attachment",
          description: c.description ?? "",
          connection_info: c.connection_info ?? "",
          tags: (c.tags ?? []).join(", "),
          source_event: c.source_event ?? "",
          source_year: c.source_year !== undefined && c.source_year !== null ? String(c.source_year) : "",
          attribution: c.attribution ?? "",
          flag_format: c.flag_format ?? "",
          flag_logic: c.flag_logic ?? "any",
          required_flag_count: String(c.required_flag_count ?? c.required_flags ?? 1),
          timeout_seconds: c.timeout_seconds ? String(c.timeout_seconds) : "",
          worker_count: c.worker_count ? String(c.worker_count) : "",
          max_attempts: c.max_attempts ? String(c.max_attempts) : "",
          topics: (c.topics ?? []).join(", "),
          hints: challengeHints(c)
            .map((h) => h.content ?? "")
            .filter(Boolean)
            .join("\n"),
          state: c.state ?? "draft",
        });
        setExistingFiles(c.files ?? []);
        const expectedCount = c.expected_flags ?? c.expected_flags_count ?? 0;
        const configured = !!(c.flag_configured || expectedCount > 0 || (c.flag_status && c.flag_status !== "none"));
        setHasConfiguredFlag(configured);
        setFlagCount(expectedCount);
      })
      .catch((e) => {
        if (alive) setLoadError((e as Error).message);
      })
      .finally(() => {
        if (alive) setLoading(false);
      });
    return () => {
      alive = false;
    };
  }, [editing, challengeId]);

  function update<K extends keyof FormState>(key: K, value: FormState[K]) {
    setForm((prev) => ({ ...prev, [key]: value }));
  }

  function addFiles(files: FileList | File[] | null | undefined) {
    if (!files) return;
    const incoming = Array.from(files);
    setPendingFiles((prev) => {
      const seen = new Set(prev.map((f) => f.name + ":" + f.size));
      const next = [...prev];
      for (const f of incoming) {
        const key = f.name + ":" + f.size;
        if (!seen.has(key)) {
          seen.add(key);
          next.push(f);
        }
      }
      return next;
    });
  }

  async function removeExistingFile(file: CtfFile) {
    if (savedId === null) return;
    try {
      await api.ctfDeleteFile(savedId, file.id);
      setExistingFiles((prev) => prev.filter((f) => f.id !== file.id));
      toast.success("附件已删除");
    } catch (e) {
      toast.error("删除附件失败：" + (e as Error).message);
    }
  }

  function buildInput(targetState: string, newFlags: string[], includeFlags: boolean): CtfChallengeInput {
    const required = numOrUndefined(form.required_flag_count);
    const input: CtfChallengeInput = {
      title: form.title.trim(),
      description: form.description,
      category: form.category,
      points: numOrUndefined(form.points),
      difficulty: form.difficulty.trim() || undefined,
      type: form.type,
      connection_info: form.connection_info.trim() || undefined,
      tags: splitList(form.tags),
      topics: splitList(form.topics),
      source_event: form.source_event.trim() || undefined,
      source_year: form.source_year.trim() || undefined,
      attribution: form.attribution.trim() || undefined,
      flag_format: form.flag_format.trim() || undefined,
      flag_logic: form.flag_logic,
      required_flag_count: required && required > 0 ? required : 1,
      timeout_seconds: numOrUndefined(form.timeout_seconds),
      worker_count: numOrUndefined(form.worker_count),
      max_attempts: numOrUndefined(form.max_attempts),
      state: targetState,
    };
    if (includeFlags) input.flags = newFlags;
    const hints = splitLines(form.hints).map((content) => ({ content }));
    // 编辑时空 hints 不发，避免覆盖掉导入时 metadata 里的 hint 详情。
    if (hints.length > 0 || !editing) input.hints = hints;
    return input;
  }

  async function submit(start: boolean) {
    if (savingMode) return;
    setFormError(null);
    const newFlags = Array.from(new Set(flagInputs.map((value) => value.trim()).filter(Boolean)));
    if (!form.title.trim()) {
      setFormError("题名必填");
      return;
    }
    if (!form.category.trim()) {
      setFormError("类别必填");
      return;
    }
    if (start && form.state === "archived") {
      setFormError("已归档题目无法开始解题，请先将状态改为 ready");
      return;
    }
    setSavingMode(start ? "start" : "save");
    try {
      let id = savedId;
      if (id !== null) {
        // 先追加 flag 再 PATCH，确保 required_flag_count 校验看到新的 flag 总数。
        if (newFlags.length > 0) {
          await api.ctfAddFlags(id, newFlags);
          setHasConfiguredFlag(true);
          setFlagCount((n) => n + newFlags.length);
        }
        const input = buildInput(start ? "ready" : form.state, newFlags, false);
        await api.ctfUpdate(id, input);
      } else {
        const targetState = start ? "ready" : "draft";
        const input = buildInput(targetState, newFlags, true);
        const created = await api.ctfCreate(input);
        id = created.id;
        setSavedId(id);
        if (newFlags.length > 0) {
          setHasConfiguredFlag(true);
          setFlagCount((n) => n + newFlags.length);
        }
        setLoadedChallenge(created);
      }
      if (id === null) throw new Error("保存题目失败：未返回题目 ID");

      for (const file of pendingFiles) {
        await api.ctfUploadFile(id, file);
      }
      setPendingFiles([]);
      setFlagInputs([""]);

      if (start) {
        try {
          const attempt = await api.ctfStartAttempt(id);
          toast.success("题目已保存，尝试已创建");
          router.push(challengeAttemptHref(id, attempt.task_id));
        } catch (e) {
          if (e instanceof CtfAttemptConflictError && e.activeTaskId) {
            toast.info("该题已有活跃尝试，正在跳转…");
            router.push(challengeAttemptHref(id, e.activeTaskId));
          } else {
            throw e;
          }
        }
      } else {
        toast.success(editing ? "题目已保存" : "草稿已保存");
        router.push(challengeHref(id));
      }
    } catch (e) {
      const message = (e as Error).message || "保存失败";
      setFormError(message);
      toast.error("保存失败：" + message);
    } finally {
      setSavingMode(null);
    }
  }

  if (loading) {
    return (
      <div className="flex items-center gap-2 py-16 text-sm text-muted-foreground">
        <LoaderCircleIcon className="size-4 animate-spin" /> 加载题目…
      </div>
    );
  }

  if (loadError) {
    return (
      <div className="flex flex-col items-start gap-3 py-16">
        <div className="text-sm text-red-500">加载题目失败：{loadError}</div>
        <Button variant="outline" asChild>
          <Link href="/ctf/manage">
            <ArrowLeftIcon /> 返回题库管理
          </Link>
        </Button>
      </div>
    );
  }

  const locked = loadedChallenge?.status === "solved" || loadedChallenge?.state === "archived";
  const categories = [...CATEGORY_ORDER];
  const normalizedCategory = form.category.toLowerCase();
  if (normalizedCategory && !categories.includes(normalizedCategory)) {
    categories.push(normalizedCategory);
  }

  return (
    <div className="flex flex-1 flex-col gap-4 pb-24">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <div className="flex items-center gap-2">
            <Button variant="ghost" size="icon-sm" asChild>
              <Link href={editing ? challengeHref(challengeId) : "/ctf"}>
                <ArrowLeftIcon />
              </Link>
            </Button>
            <h1 className="text-lg font-semibold tracking-tight">{editing ? "编辑题目" : "新建题目"}</h1>
          </div>
          <p className="mt-0.5 pl-9 text-xs text-muted-foreground">
            预期 flag 可选（只写不回显）；未设置时 Agent 提交的候选 flag 由你在工作台人工确认。
            {locked && " 已解/已归档题目的状态不可用于开始解题。"}
          </p>
        </div>
        {loadedChallenge && (
          <div className="flex items-center gap-2 text-xs text-muted-foreground">
            <span>题目 #{loadedChallenge.id}</span>
            {loadedChallenge.status === "solved" && <span className="text-emerald-500">已解</span>}
          </div>
        )}
      </div>

      {formError && (
        <div className="rounded-md border border-red-500/30 bg-red-500/10 px-3 py-2 text-xs text-red-500">
          {formError}
        </div>
      )}

      <Card>
        <CardHeader>
          <CardTitle className="text-sm">基本信息</CardTitle>
        </CardHeader>
        <CardContent className="grid grid-cols-1 gap-3 md:grid-cols-2">
          <div className="flex flex-col gap-1.5 md:col-span-2">
            <Label htmlFor="ctf-title">题名 *</Label>
            <Input
              id="ctf-title"
              value={form.title}
              onChange={(e) => update("title", e.target.value)}
              placeholder="例如：Easy Web Login"
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label>类别 *</Label>
            <Select value={form.category} onValueChange={(v) => update("category", v)}>
              <SelectTrigger>
                <SelectValue placeholder="选择类别" />
              </SelectTrigger>
              <SelectContent>
                {categories.map((key) => (
                  <SelectItem key={key} value={key}>
                    {categoryMeta(key).label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="ctf-points">分值</Label>
              <Input
                id="ctf-points"
                type="number"
                min={0}
                value={form.points}
                onChange={(e) => update("points", e.target.value)}
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="ctf-difficulty">难度</Label>
              <Input
                id="ctf-difficulty"
                value={form.difficulty}
                onChange={(e) => update("difficulty", e.target.value)}
                placeholder="easy / medium / hard"
              />
            </div>
          </div>
          <div className="flex flex-col gap-1.5">
            <Label>题目类型</Label>
            <Select value={form.type} onValueChange={(v) => update("type", v)}>
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="attachment">附件题</SelectItem>
                <SelectItem value="remote">远程题</SelectItem>
                <SelectItem value="mixed">混合</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="ctf-tags">标签（逗号分隔）</Label>
            <Input
              id="ctf-tags"
              value={form.tags}
              onChange={(e) => update("tags", e.target.value)}
              placeholder="sqli, login"
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="ctf-event">来源赛事</Label>
            <Input id="ctf-event" value={form.source_event} onChange={(e) => update("source_event", e.target.value)} />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="ctf-year">年份</Label>
            <Input id="ctf-year" value={form.source_year} onChange={(e) => update("source_year", e.target.value)} />
          </div>
          <div className="flex flex-col gap-1.5 md:col-span-2">
            <Label htmlFor="ctf-author">作者 / 来源说明</Label>
            <Input id="ctf-author" value={form.attribution} onChange={(e) => update("attribution", e.target.value)} />
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="text-sm">题面</CardTitle>
        </CardHeader>
        <CardContent>
          <Tabs defaultValue="edit" className="gap-2">
            <TabsList>
              <TabsTrigger value="edit">编辑</TabsTrigger>
              <TabsTrigger value="preview">预览</TabsTrigger>
            </TabsList>
            <TabsContent value="edit">
              <Textarea
                value={form.description}
                onChange={(e) => update("description", e.target.value)}
                placeholder="Markdown 题面…"
                className="min-h-[220px] font-mono text-xs"
              />
            </TabsContent>
            <TabsContent value="preview">
              <div className="max-h-[360px] min-h-[120px] overflow-auto rounded-md border bg-muted/20 p-3">
                {form.description.trim() ? (
                  <Markdown text={form.description} />
                ) : (
                  <div className="text-xs text-muted-foreground">暂无题面</div>
                )}
              </div>
            </TabsContent>
          </Tabs>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-sm">
            <PaperclipIcon className="size-4" /> 附件
          </CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col gap-3">
          <button
            type="button"
            onClick={() => fileInputRef.current?.click()}
            onDragOver={(e) => {
              e.preventDefault();
              setDragging(true);
            }}
            onDragLeave={() => setDragging(false)}
            onDrop={(e) => {
              e.preventDefault();
              setDragging(false);
              addFiles(e.dataTransfer.files);
            }}
            className={cn(
              "flex w-full flex-col items-center justify-center gap-1.5 rounded-lg border border-dashed px-4 py-5 text-xs transition-colors",
              dragging ? "border-primary bg-primary/5" : "border-border hover:bg-muted/40",
            )}
          >
            <UploadIcon className="size-5 text-muted-foreground/70" />
            <span className="font-medium">点击选择或拖入附件</span>
            <span className="text-muted-foreground">保存时上传；可多个</span>
            <input
              ref={fileInputRef}
              type="file"
              multiple
              className="hidden"
              onChange={(e) => {
                addFiles(e.target.files);
                e.target.value = "";
              }}
            />
          </button>

          {(existingFiles.length > 0 || pendingFiles.length > 0) && (
            <div className="flex flex-col gap-1.5">
              {existingFiles.map((file) => (
                <div
                  key={"existing-" + file.id}
                  className="flex items-center gap-2 rounded-md border bg-muted/20 px-2.5 py-2 text-xs"
                >
                  <FileTextIcon className="size-3.5 shrink-0 text-muted-foreground" />
                  <span className="min-w-0 flex-1 truncate" title={file.filename}>
                    {file.filename}
                  </span>
                  <span className="shrink-0 text-[10px] text-muted-foreground">{fmtBytes(file.size)}</span>
                  {file.sha256 && (
                    <span className="hidden shrink-0 font-mono text-[10px] text-muted-foreground sm:inline">
                      {file.sha256.slice(0, 8)}
                    </span>
                  )}
                  <Button size="icon-xs" variant="ghost" onClick={() => void removeExistingFile(file)} title="删除附件">
                    <XIcon />
                  </Button>
                </div>
              ))}
              {pendingFiles.map((file, idx) => (
                <div
                  key={"pending-" + file.name + "-" + file.size + "-" + idx}
                  className="flex items-center gap-2 rounded-md border border-dashed px-2.5 py-2 text-xs"
                >
                  <FileTextIcon className="size-3.5 shrink-0 text-muted-foreground" />
                  <span className="min-w-0 flex-1 truncate" title={file.name}>
                    {file.name}
                  </span>
                  <span className="shrink-0 text-[10px] text-muted-foreground">{fmtBytes(file.size)} · 待上传</span>
                  <Button
                    size="icon-xs"
                    variant="ghost"
                    onClick={() => setPendingFiles((prev) => prev.filter((_, i) => i !== idx))}
                    title="移除"
                  >
                    <XIcon />
                  </Button>
                </div>
              ))}
            </div>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="text-sm">目标</CardTitle>
        </CardHeader>
        <CardContent>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="ctf-connection">连接信息（nc / http 指令等）</Label>
            <Textarea
              id="ctf-connection"
              value={form.connection_info}
              onChange={(e) => update("connection_info", e.target.value)}
              placeholder="nc chall.example.com 1337"
              className="min-h-[72px] font-mono text-xs"
            />
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="text-sm">Flag</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col gap-3">
          <div className="rounded-md border bg-muted/30 px-3 py-2 text-xs text-muted-foreground">
            <div className="font-medium text-foreground/80">预期 flag 可选</div>
            <ul className="mt-1 list-disc space-y-0.5 pl-4">
              <li>
                留空：适合比赛/未知 flag 题；Agent 提交候选 flag 后进入「待确认」，由你在工作台人工确认。
              </li>
              <li>已知 flag（本地题/复现）：可填写，服务端只存哈希不回显。</li>
            </ul>
            {flagCount > 0 && <div className="mt-1">当前已设置 {flagCount} 个预期 flag。</div>}
            {flagCount === 0 && hasConfiguredFlag && (
              <div className="mt-1">当前已设置预期 flag（数量未知，不回显）。</div>
            )}
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="ctf-new-flags">
              {editing
                ? "追加预期 flag（可选，只知道答案时填）"
                : "预期 flag（可选，只知道答案时填）"}
            </Label>
            <div className="flex flex-col gap-1.5">
              {flagInputs.map((value, idx) => (
                <div key={idx} className="flex items-center gap-2">
                  <Input
                    id={idx === 0 ? "ctf-new-flags" : undefined}
                    type="password"
                    autoComplete="new-password"
                    value={value}
                    onChange={(e) => {
                      const next = [...flagInputs];
                      next[idx] = e.target.value;
                      setFlagInputs(next);
                    }}
                    placeholder="flag{example}"
                    className="font-mono text-xs"
                  />
                  {flagInputs.length > 1 && (
                    <Button
                      type="button"
                      size="icon-sm"
                      variant="ghost"
                      title="移除该 flag"
                      onClick={() => setFlagInputs(flagInputs.filter((_, i) => i !== idx))}
                    >
                      <XIcon />
                    </Button>
                  )}
                </div>
              ))}
              <Button
                type="button"
                size="xs"
                variant="outline"
                className="self-start"
                onClick={() => setFlagInputs([...flagInputs, ""])}
              >
                <PlusIcon /> 添加 flag
              </Button>
            </div>
          </div>
          <div className="text-[11px] text-muted-foreground">
            多 Flag 策略与 required 数量仅在设置了预期 flag 时生效；未设置预期 flag 时保持默认值即可。
          </div>
          <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="ctf-flag-format">Flag 格式（正则，可选）</Label>
              <Input
                id="ctf-flag-format"
                value={form.flag_format}
                onChange={(e) => update("flag_format", e.target.value)}
                placeholder="flag\\{.*\\}"
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label>多 Flag 策略（有预期 flag 时生效）</Label>
              <Select value={form.flag_logic} onValueChange={(v) => update("flag_logic", v)}>
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="any">any（任一）</SelectItem>
                  <SelectItem value="all">all（全部）</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="ctf-required-flags">required 数量（有预期 flag 时生效）</Label>
              <Input
                id="ctf-required-flags"
                type="number"
                min={1}
                value={form.required_flag_count}
                onChange={(e) => update("required_flag_count", e.target.value)}
              />
            </div>
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="ctf-topics">Topics（逗号分隔）</Label>
            <Input
              id="ctf-topics"
              value={form.topics}
              onChange={(e) => update("topics", e.target.value)}
              placeholder="sqli, auth-bypass"
            />
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="text-sm">限制</CardTitle>
        </CardHeader>
        <CardContent className="grid grid-cols-1 gap-3 md:grid-cols-3">
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="ctf-timeout">超时（秒）</Label>
            <Input
              id="ctf-timeout"
              type="number"
              min={0}
              value={form.timeout_seconds}
              onChange={(e) => update("timeout_seconds", e.target.value)}
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="ctf-workers">Worker 数</Label>
            <Input
              id="ctf-workers"
              type="number"
              min={0}
              value={form.worker_count}
              onChange={(e) => update("worker_count", e.target.value)}
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="ctf-max-attempts">最大尝试次数</Label>
            <Input
              id="ctf-max-attempts"
              type="number"
              min={0}
              value={form.max_attempts}
              onChange={(e) => update("max_attempts", e.target.value)}
            />
          </div>
        </CardContent>
      </Card>

      <Collapsible open={advancedOpen} onOpenChange={setAdvancedOpen}>
        <Card>
          <CollapsibleTrigger asChild>
            <button type="button" className="flex w-full items-center justify-between p-4 text-left">
              <span className="text-sm font-medium">高级（Hints / 状态）</span>
              <ChevronDownIcon className={cn("size-4 transition-transform", advancedOpen && "rotate-180")} />
            </button>
          </CollapsibleTrigger>
          <CollapsibleContent>
            <CardContent className="flex flex-col gap-3 pt-0">
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="ctf-hints">Hints（每行一条）</Label>
                <Textarea
                  id="ctf-hints"
                  value={form.hints}
                  onChange={(e) => update("hints", e.target.value)}
                  className="min-h-[72px] text-xs"
                />
              </div>
              <div className="flex flex-col gap-1.5 md:max-w-xs">
                <Label>状态</Label>
                <Select value={form.state} onValueChange={(v) => update("state", v)}>
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="draft">draft（草稿）</SelectItem>
                    <SelectItem value="ready">ready（可解题）</SelectItem>
                    <SelectItem value="archived">archived（归档）</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </CardContent>
          </CollapsibleContent>
        </Card>
      </Collapsible>

      <div className="sticky bottom-0 z-10 -mx-4 border-t bg-background/90 px-4 py-3 backdrop-blur md:-mx-6 md:px-6">
        <div className="flex flex-wrap items-center justify-end gap-2">
          <Button variant="ghost" asChild>
            <Link href={editing ? challengeHref(challengeId) : "/ctf"}>取消</Link>
          </Button>
          <Button variant="outline" disabled={!!savingMode || locked} onClick={() => void submit(false)}>
            {savingMode === "save" ? <LoaderCircleIcon className="animate-spin" /> : <SaveIcon />}
            {editing ? "保存" : "保存草稿"}
          </Button>
          <Button
            disabled={!!savingMode || locked || loadedChallenge?.state === "archived"}
            onClick={() => void submit(true)}
          >
            {savingMode === "start" ? <LoaderCircleIcon className="animate-spin" /> : <PlayIcon />}
            保存并开始
          </Button>
        </div>
      </div>
    </div>
  );
}
