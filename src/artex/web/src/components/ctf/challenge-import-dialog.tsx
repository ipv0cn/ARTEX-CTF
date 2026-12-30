"use client";

import * as React from "react";

import { FileUpIcon, LoaderCircleIcon, TriangleAlertIcon, UploadIcon } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { api } from "@/lib/api";
import type { CtfImportPreviewItem, CtfImportPreviewResponse, CtfImportResult } from "@/lib/types";
import { cn } from "@/lib/utils";

import { CategoryBadge } from "./category-badge";

const ACCEPT = ".yml,.yaml,.json";
const CONFLICT_MODES: { value: string; label: string; hint: string }[] = [
  { value: "new", label: "新建", hint: "始终创建新题目" },
  { value: "overwrite", label: "覆盖", hint: "同标题/来源已存在时更新" },
  { value: "skip", label: "跳过", hint: "已存在的题目保持不变" },
];

function normalizePreview(resp: CtfImportPreviewResponse | null): CtfImportPreviewItem[] {
  if (!resp) return [];
  if (Array.isArray(resp.items)) return resp.items;
  if (Array.isArray(resp.previews)) return resp.previews;
  if (Array.isArray(resp.preview)) return resp.preview;
  if (resp.preview && typeof resp.preview === "object") return [resp.preview];
  if (Array.isArray(resp.conflicts)) return resp.conflicts;
  return [];
}

function fileSize(n: number): string {
  if (n >= 1 << 20) return `${(n / (1 << 20)).toFixed(1)} MB`;
  if (n >= 1 << 10) return `${(n / (1 << 10)).toFixed(1)} KB`;
  return `${n} B`;
}

export function ChallengeImportDialog({
  open,
  onOpenChange,
  onImported,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onImported?: (result: CtfImportResult) => void;
}) {
  const [file, setFile] = React.useState<File | null>(null);
  const [dragging, setDragging] = React.useState(false);
  const [preview, setPreview] = React.useState<CtfImportPreviewItem[]>([]);
  const [conflicts, setConflicts] = React.useState<CtfImportPreviewItem[]>([]);
  const [previewError, setPreviewError] = React.useState<string | null>(null);
  const [loadingPreview, setLoadingPreview] = React.useState(false);
  const [importing, setImporting] = React.useState(false);
  const [conflict, setConflict] = React.useState("new");
  const inputRef = React.useRef<HTMLInputElement>(null);

  React.useEffect(() => {
    if (!open) {
      setFile(null);
      setPreview([]);
      setConflicts([]);
      setPreviewError(null);
      setLoadingPreview(false);
      setImporting(false);
      setConflict("new");
      setDragging(false);
    }
  }, [open]);

  async function chooseFile(next: File | null | undefined) {
    if (!next) return;
    const lower = next.name.toLowerCase();
    if (!ACCEPT.split(",").some((ext) => lower.endsWith(ext))) {
      toast.error("仅支持 challenge.yml / challenge.json");
      return;
    }
    setFile(next);
    setPreview([]);
    setConflicts([]);
    setPreviewError(null);
    setLoadingPreview(true);
    try {
      const form = new FormData();
      form.append("file", next);
      const resp = await api.ctfImportPreview(form);
      if (resp?.error) throw new Error(resp.error);
      const items = normalizePreview(resp);
      setConflicts(resp?.conflicts ?? []);
      setPreview(
        items.length > 0
          ? items
          : [
              {
                filename: next.name,
                title: next.name.replace(/\.(ya?ml|json)$/i, ""),
              },
            ],
      );
    } catch (error) {
      setPreviewError((error as Error).message || "解析预览失败");
      setPreview([{ filename: next.name, title: next.name }]);
    } finally {
      setLoadingPreview(false);
    }
  }

  async function confirmImport() {
    if (!file) return;
    setImporting(true);
    try {
      const form = new FormData();
      form.append("file", file);
      form.append("conflict", conflict);
      form.append("mode", conflict);
      const result = await api.ctfImport(form);
      if (result?.error) throw new Error(result.error);
      const action = result?.action ?? (result?.skipped ? "skipped" : "");
      const warnings = result?.warnings ?? [];
      if (action === "skipped") {
        toast.info("已跳过：已存在同名/同来源题目");
      } else if (action === "updated") {
        toast.success("导入完成：已覆盖更新题目" + (warnings.length ? `（${warnings.length} 条警告）` : ""));
      } else if (action === "created") {
        toast.success("导入完成：已新建题目" + (warnings.length ? `（${warnings.length} 条警告）` : ""));
      } else {
        const created = result?.created ?? 0;
        const updated = result?.updated ?? 0;
        const skipped = result?.skipped ?? 0;
        toast.success(`导入完成：新建 ${created}，覆盖 ${updated}，跳过 ${skipped}`);
      }
      onImported?.(result ?? {});
      onOpenChange(false);
    } catch (error) {
      toast.error(`导入失败：${(error as Error).message}`);
    } finally {
      setImporting(false);
    }
  }

  const hasError = !!previewError || preview.some((item) => !!item.error);

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <UploadIcon className="size-4" /> 导入题目
          </DialogTitle>
          <DialogDescription>
            拖入 challenge.yml / challenge.json，先解析预览，再选择冲突处理方式后确认导入。
          </DialogDescription>
        </DialogHeader>

        <div className="flex flex-col gap-3">
          <button
            type="button"
            onClick={() => inputRef.current?.click()}
            onDragOver={(e) => {
              e.preventDefault();
              setDragging(true);
            }}
            onDragLeave={() => setDragging(false)}
            onDrop={(e) => {
              e.preventDefault();
              setDragging(false);
              void chooseFile(e.dataTransfer.files?.[0]);
            }}
            className={cn(
              "flex w-full flex-col items-center justify-center gap-2 rounded-lg border border-dashed px-4 py-6 text-center transition-colors",
              dragging ? "border-primary bg-primary/5" : "border-border hover:bg-muted/40",
            )}
          >
            <FileUpIcon className="size-7 text-muted-foreground/70" />
            <div className="text-sm font-medium">{file ? file.name : "点击选择或拖入题目文件"}</div>
            <div className="text-xs text-muted-foreground">
              {file ? fileSize(file.size) : "challenge.yml / challenge.json"}
            </div>
            <input
              ref={inputRef}
              type="file"
              accept={ACCEPT}
              className="hidden"
              onChange={(e) => {
                void chooseFile(e.target.files?.[0]);
                e.target.value = "";
              }}
            />
          </button>

          {loadingPreview && (
            <div className="flex items-center gap-2 rounded-md border bg-muted/30 px-3 py-2 text-xs text-muted-foreground">
              <LoaderCircleIcon className="size-3.5 animate-spin" /> 正在解析文件…
            </div>
          )}

          {previewError && (
            <div className="flex items-start gap-2 rounded-md border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-600 dark:text-amber-400">
              <TriangleAlertIcon className="mt-0.5 size-3.5 shrink-0" />
              <span>预览接口返回错误：{previewError}。仍可尝试直接导入，结果以服务端为准。</span>
            </div>
          )}

          {conflicts.length > 0 && (
            <div className="flex items-start gap-2 rounded-md border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-600 dark:text-amber-400">
              <TriangleAlertIcon className="mt-0.5 size-3.5 shrink-0" />
              <span>
                检测到已有题目冲突：
                {conflicts
                  .map(
                    (c) =>
                      (c.existing_id ? "#" + c.existing_id + " " : "") +
                      (c.title ?? "") +
                      (c.reason ? "（" + c.reason + "）" : ""),
                  )
                  .join("；")}
                。请选择覆盖或跳过（新建会再创建一条）。
              </span>
            </div>
          )}

          {preview.length > 0 && !loadingPreview && (
            <div className="flex flex-col gap-2">
              <div className="text-xs font-medium text-muted-foreground">解析预览</div>
              {preview.map((item, idx) => {
                const title = item.title || item.name || item.filename || `条目 ${idx + 1}`;
                const flagCount = item.expected_flags ?? item.flags_count ?? 0;
                const flagOk = item.flag_configured ?? item.flags_configured ?? item.has_flag ?? flagCount > 0;
                const files = item.file_count ?? item.files_count ?? item.files?.length ?? 0;
                return (
                  <div
                    key={`${item.filename ?? title}-${idx}`}
                    className={cn(
                      "rounded-lg border p-3 text-xs",
                      item.error || item.conflict ? "border-amber-500/40 bg-amber-500/5" : "bg-muted/20",
                    )}
                  >
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-medium text-sm">{title}</span>
                      {item.category && <CategoryBadge category={item.category} />}
                      {item.points !== undefined && item.points !== null && (
                        <span className="font-mono text-muted-foreground">{item.points} pts</span>
                      )}
                      {item.conflict && (
                        <span className="rounded border border-amber-500/40 bg-amber-500/10 px-1.5 py-0.5 text-[10px] text-amber-600 dark:text-amber-400">
                          冲突{item.conflict_reason ? `：${item.conflict_reason}` : ""}
                        </span>
                      )}
                    </div>
                    <div className="mt-1.5 flex flex-wrap gap-x-3 gap-y-1 text-muted-foreground">
                      <span>
                        Flag：{flagOk ? `已设置 ${flagCount > 0 ? flagCount : "?"}` : "未设置（提交后人工确认）"}
                      </span>
                      <span>附件：{files}</span>
                      {item.source_format && <span>来源：{item.source_format}</span>}
                      {item.connection_info && (
                        <span className="max-w-full truncate" title={item.connection_info}>
                          目标：{item.connection_info}
                        </span>
                      )}
                    </div>
                    {item.warnings && item.warnings.length > 0 && (
                      <div className="mt-1.5 text-amber-600 dark:text-amber-400">{item.warnings.join("；")}</div>
                    )}
                    {item.error && <div className="mt-1.5 text-red-500">{item.error}</div>}
                  </div>
                );
              })}
            </div>
          )}

          {file && (
            <div className="flex flex-col gap-1.5">
              <div className="text-xs font-medium text-muted-foreground">冲突处理</div>
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
                {CONFLICT_MODES.map((mode) => (
                  <button
                    key={mode.value}
                    type="button"
                    onClick={() => setConflict(mode.value)}
                    className={cn(
                      "rounded-md border px-3 py-2 text-left text-xs transition-colors",
                      conflict === mode.value ? "border-primary bg-primary/5" : "hover:bg-muted/40",
                    )}
                  >
                    <div className="font-medium">{mode.label}</div>
                    <div className="mt-0.5 text-[10px] text-muted-foreground">{mode.hint}</div>
                  </button>
                ))}
              </div>
            </div>
          )}
        </div>

        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)} disabled={importing}>
            取消
          </Button>
          <Button onClick={confirmImport} disabled={!file || importing || loadingPreview}>
            {importing ? <LoaderCircleIcon className="animate-spin" /> : <UploadIcon />}
            {importing ? "导入中…" : hasError ? "仍然导入" : "确认导入"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
