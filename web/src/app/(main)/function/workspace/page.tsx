"use client";

import * as React from "react";

import {
  DownloadIcon,
  EyeIcon,
  FileIcon,
  FolderIcon,
  FolderPlusIcon,
  HardDriveIcon,
  PencilIcon,
  RefreshCwIcon,
  SaveIcon,
  Trash2Icon,
  UploadIcon,
} from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { useQueryState } from "@/hooks/use-query-state";
import { api } from "@/lib/api";
import { formatBytes, formatShortDateTime } from "@/lib/format";
import type { WorkspaceEntry, WorkspaceFile } from "@/lib/types";
import { cn } from "@/lib/utils";

import {
  downloadFile,
  WorkspaceImagePreview,
  WorkspaceNoPreview,
  WorkspaceTailPreview,
  WorkspaceTextPreview,
} from "./_components/file-preview";
import { workspaceImageType, workspacePreviewKind } from "./_state/file-preview";
import {
  initialWorkspacePageState,
  type WorkspaceEditorMode,
  workspacePageReducer,
} from "./_state/workspace-page.reducer";

/**
 * What the file sheet shows: an image, the text preview and editor, the end of
 * a file over the server's read limit, or a download prompt.
 */
function sheetView(file: WorkspaceFile): "image" | "text" | "tail" | "none" {
  if (workspaceImageType(file.path)) return "image";
  if (file.too_large) return "tail";
  if (file.binary) return "none";
  return "text";
}

export default function WorkspacePage() {
  const [path, navigateTo] = useQueryState("path", "");
  const [state, dispatch] = React.useReducer(workspacePageReducer, path, (initialPath) => ({
    ...initialWorkspacePageState,
    path: initialPath,
  }));
  // Hide old rows immediately when browser navigation changes the URL.
  const directory = state.path === path ? state.directory : null;
  const entries = directory?.status === "ready" ? directory.entries : [];
  const loading = !directory || directory.status === "loading";
  const refresh = () => dispatch({ type: "refreshDirectory", path });
  const { editor: edit, mkdir } = state;
  const uploadRef = React.useRef<HTMLInputElement>(null);
  const pendingRead = React.useRef<AbortController | null>(null);

  React.useEffect(() => {
    dispatch({ type: "pathChanged", path });
    return () => pendingRead.current?.abort();
  }, [path]);

  React.useEffect(() => {
    if (directory?.status !== "loading") return;
    const controller = new AbortController();
    const { signal } = controller;
    api
      .workspaceList(path, signal)
      .then(({ entries }) => {
        if (!signal.aborted) dispatch({ type: "directoryLoaded", request: directory, entries });
      })
      .catch((err) => {
        if (!signal.aborted) dispatch({ type: "directoryFailed", request: directory, error: (err as Error).message });
      });
    return () => controller.abort();
  }, [directory, path]);

  const hasPendingChanges = Boolean(edit?.dirty || edit?.saving);
  React.useEffect(() => {
    if (!hasPendingChanges) return;
    const warn = (event: BeforeUnloadEvent) => {
      event.preventDefault();
      event.returnValue = true;
    };
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [hasPendingChanges]);

  const crumbs = React.useMemo(() => {
    const parts = path ? path.split("/") : [];
    const acc: { name: string; path: string }[] = [{ name: "Workspace", path: "" }];
    let cur = "";
    for (const part of parts) {
      cur = cur ? `${cur}/${part}` : part;
      acc.push({ name: part, path: cur });
    }
    return acc;
  }, [path]);

  const openFile = (e: WorkspaceEntry) => {
    pendingRead.current?.abort();
    // An image skips /workspace/read, which would read up to 2 MiB only to report it as binary.
    if (workspaceImageType(e.path)) {
      dispatch({ type: "fileOpened", file: { path: e.path, size: e.size, binary: true } });
      return;
    }
    const controller = new AbortController();
    pendingRead.current = controller;
    api
      .workspaceRead(e.path, controller.signal)
      .then((file) => {
        if (!controller.signal.aborted) dispatch({ type: "fileOpened", file });
      })
      .catch((err) => {
        if (!controller.signal.aborted) toast.error(`Failed to open file: ${String((err as Error).message)}`);
      });
  };

  const closeEditor = () => {
    if (edit?.saving) {
      toast.info("Saving…");
      return;
    }
    if (hasPendingChanges && !window.confirm("Discard unsaved changes?")) return;
    dispatch({ type: "editorClosed" });
  };

  const saveFile = () => {
    if (!edit?.dirty || edit.saving) return;
    const snapshot = { content: edit.content };
    dispatch({ type: "saveStarted", snapshot });
    api
      .workspaceWrite(edit.file.path, snapshot.content)
      .then(() => {
        dispatch({ type: "saveSucceeded", snapshot });
        refresh();
      })
      .catch((err) => {
        toast.error(`Save failed: ${String((err as Error).message)}`);
        dispatch({ type: "saveFailed", snapshot });
      });
  };

  const del = (e: WorkspaceEntry) => {
    const question = e.dir
      ? `Confirm deleting directory "${String(e.name)}"? (including everything inside)`
      : `Confirm deleting file "${String(e.name)}"?`;
    if (!window.confirm(question)) return;
    api
      .workspaceDelete(e.path)
      .then(() => {
        toast.success("Deleted");
        refresh();
      })
      .catch((err) => toast.error(`Delete failed: ${String((err as Error).message)}`));
  };

  const doUpload = (files: FileList | null) => {
    if (!files || files.length === 0) return;
    let completedCount = 0;
    api
      .workspaceUpload(path, Array.from(files), {
        onProgress: (p) => {
          completedCount = p.files.filter((f) => f.status === "completed").length;
        },
      })
      .then((r) => {
        toast.success(`Uploaded ${String(r.uploaded)} files`);
      })
      .catch((err) => {
        const error = (err as Error).message;
        if (completedCount > 0) {
          toast.error(`${`Uploaded ${String(completedCount)} files`} — ${`Upload failed: ${String(error)}`}`);
        } else {
          toast.error(`Upload failed: ${String(error)}`);
        }
      })
      .finally(() => {
        if (uploadRef.current) uploadRef.current.value = "";
        refresh();
      });
  };

  const doMkdir = () => {
    const name = mkdir.name.trim();
    if (!name) return;
    const target = path ? `${path}/${name}` : name;
    api
      .workspaceMkdir(target)
      .then(() => {
        toast.success("Directory created");
        dispatch({ type: "directoryCreated", mkdir });
        refresh();
      })
      .catch((err) => toast.error(`Create failed: ${String((err as Error).message)}`));
  };

  const view = edit && sheetView(edit.file);
  const syncStatus = edit?.dirty ? "Unsaved changes" : "In sync";

  return (
    <div className="flex flex-col gap-4">
      {/* Header: breadcrumb + actions */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex min-w-0 items-center gap-1 text-sm">
          <HardDriveIcon className="text-muted-foreground me-1 size-4 shrink-0" />
          {crumbs.map((c, i) => (
            <React.Fragment key={c.path}>
              {i > 0 && <span className="text-muted-foreground">/</span>}
              <button
                type="button"
                onClick={() => navigateTo(c.path)}
                className={cn(
                  "max-w-[160px] truncate rounded px-1.5 py-0.5 hover:bg-accent",
                  i === crumbs.length - 1 ? "text-foreground font-medium" : "text-muted-foreground",
                )}
              >
                {c.name}
              </button>
            </React.Fragment>
          ))}
        </div>
        <div className="flex items-center gap-2">
          <Button variant="outline" size="sm" onClick={() => dispatch({ type: "mkdirOpenChanged", open: true })}>
            <FolderPlusIcon /> {"New folder"}
          </Button>
          <Button variant="outline" size="sm" onClick={() => uploadRef.current?.click()}>
            <UploadIcon /> {"Upload"}
          </Button>
          <Button variant="ghost" size="icon" className="size-8" onClick={refresh} title={"Refresh"}>
            <RefreshCwIcon className={cn("size-4", loading && "animate-spin")} />
          </Button>
          <input ref={uploadRef} type="file" multiple className="hidden" onChange={(e) => doUpload(e.target.files)} />
        </div>
      </div>

      <Card>
        <CardContent className="p-0">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{"Name"}</TableHead>
                <TableHead className="w-28 text-end">{"Size"}</TableHead>
                <TableHead className="w-40">{"Modified"}</TableHead>
                <TableHead className="w-24 text-end">{"Actions"}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {directory?.status === "failed" ? (
                <TableRow>
                  <TableCell colSpan={4} className="py-10 text-center text-sm">
                    <p role="alert">{`Failed to read directory: ${String(directory.error)}`}</p>
                    <Button className="mt-2" size="sm" variant="outline" onClick={refresh}>
                      {"Retry"}
                    </Button>
                  </TableCell>
                </TableRow>
              ) : (
                entries.length === 0 && (
                  <TableRow>
                    <TableCell colSpan={4} className="text-muted-foreground py-10 text-center text-sm">
                      {loading ? "Loading…" : "Empty directory"}
                    </TableCell>
                  </TableRow>
                )
              )}
              {entries.map((e) => (
                <TableRow key={e.path}>
                  <TableCell>
                    <button
                      type="button"
                      onClick={() => (e.dir ? navigateTo(e.path) : openFile(e))}
                      className="flex items-center gap-2 text-start hover:underline"
                    >
                      {e.dir ? (
                        <FolderIcon className="size-4 shrink-0 text-blue-500" />
                      ) : (
                        <FileIcon className="text-muted-foreground size-4 shrink-0" />
                      )}
                      <span className="truncate font-mono text-sm">{e.name}</span>
                    </button>
                  </TableCell>
                  <TableCell className="text-muted-foreground text-end font-mono text-xs">
                    {e.dir ? "—" : formatBytes(e.size)}
                  </TableCell>
                  <TableCell className="text-muted-foreground text-xs">
                    {formatShortDateTime(e.mtime, { year: true, seconds: false })}
                  </TableCell>
                  <TableCell>
                    <div className="flex items-center justify-end gap-1">
                      {!e.dir && (
                        <Button
                          variant="ghost"
                          size="icon"
                          className="size-7"
                          title={"Download"}
                          onClick={() => downloadFile(e.path)}
                        >
                          <DownloadIcon className="size-3.5" />
                        </Button>
                      )}
                      <Button
                        variant="ghost"
                        size="icon"
                        className="text-destructive size-7"
                        title={"Delete"}
                        onClick={() => del(e)}
                      >
                        <Trash2Icon className="size-3.5" />
                      </Button>
                    </div>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </CardContent>
      </Card>

      {/* File view / edit */}
      <Sheet open={edit !== null} onOpenChange={(open) => !open && closeEditor()}>
        <SheetContent side="right" className="flex w-full flex-col gap-0 p-0 data-[side=right]:sm:max-w-2xl">
          {edit && (
            <>
              <SheetHeader className="border-b p-4">
                <SheetTitle className="flex items-center gap-2 truncate font-mono text-sm">
                  <FileIcon className="size-4 shrink-0" />
                  <span className="truncate" title={edit.file.path}>
                    {edit.file.path}
                  </span>
                </SheetTitle>
                <SheetDescription className="text-xs">{formatBytes(edit.file.size)}</SheetDescription>
              </SheetHeader>

              {view === "image" && (
                <WorkspaceImagePreview
                  key={edit.file.path}
                  path={edit.file.path}
                  size={edit.file.size}
                  type={workspaceImageType(edit.file.path) ?? ""}
                />
              )}
              {view === "tail" && (
                <WorkspaceTailPreview key={edit.file.path} path={edit.file.path} size={edit.file.size} />
              )}
              {view === "none" && (
                <WorkspaceNoPreview
                  path={edit.file.path}
                  message={"Binary file; online preview/editing is not supported."}
                />
              )}
              {view === "text" && (
                <>
                  <Tabs
                    value={edit.mode}
                    onValueChange={(mode) => dispatch({ type: "editorModeChanged", mode: mode as WorkspaceEditorMode })}
                    className="min-h-0 flex-1 gap-0"
                  >
                    <div className="border-b px-3 py-2">
                      <TabsList>
                        <TabsTrigger value="preview">
                          <EyeIcon /> {"Preview"}
                        </TabsTrigger>
                        <TabsTrigger value="edit">
                          <PencilIcon /> {"Edit"}
                        </TabsTrigger>
                      </TabsList>
                    </div>
                    <TabsContent value="preview" className="flex min-h-0 flex-col">
                      <WorkspaceTextPreview content={edit.content} kind={workspacePreviewKind(edit.file.path)} />
                    </TabsContent>
                    <TabsContent value="edit" className="min-h-0 p-3">
                      <Textarea
                        aria-label={edit.file.path}
                        value={edit.content}
                        onChange={(ev) => dispatch({ type: "editorContentChanged", content: ev.target.value })}
                        spellCheck={false}
                        className="h-full min-h-[50vh] resize-none font-mono text-xs leading-relaxed"
                      />
                    </TabsContent>
                  </Tabs>
                  <SheetFooter className="flex-row items-center justify-between border-t p-3">
                    <span role="status" className="text-muted-foreground text-xs">
                      {edit.saving ? "Saving…" : syncStatus}
                    </span>
                    <div className="flex gap-2">
                      <Button variant="outline" onClick={() => downloadFile(edit.file.path)}>
                        <DownloadIcon /> {"Download"}
                      </Button>
                      <Button onClick={saveFile} disabled={!edit.dirty || edit.saving !== null}>
                        <SaveIcon /> {edit.saving ? "Saving…" : "Save"}
                      </Button>
                    </div>
                  </SheetFooter>
                </>
              )}
            </>
          )}
        </SheetContent>
      </Sheet>

      {/* New folder */}
      <Dialog open={mkdir.open} onOpenChange={(open) => dispatch({ type: "mkdirOpenChanged", open })}>
        <DialogContent className="sm:max-w-sm" aria-describedby={undefined}>
          <DialogHeader>
            <DialogTitle>{"New folder"}</DialogTitle>
          </DialogHeader>
          <Input
            autoFocus
            aria-label={"Folder name"}
            value={mkdir.name}
            onChange={(e) => dispatch({ type: "mkdirNameChanged", name: e.target.value })}
            onKeyDown={(e) => e.key === "Enter" && doMkdir()}
            placeholder={"Folder name"}
          />
          <DialogFooter>
            <Button variant="outline" onClick={() => dispatch({ type: "mkdirOpenChanged", open: false })}>
              {"Cancel"}
            </Button>
            <Button onClick={doMkdir} disabled={!mkdir.name.trim()}>
              {"Create"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
