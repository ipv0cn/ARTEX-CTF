"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { HttpCodeBlock } from "@/components/http-code-block";
import { ReadErrorNotice } from "@/components/read-error-notice";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { api } from "@/lib/api";
import { OPENED_RECORD, writeQueryData } from "@/lib/query/client";
import { queryKeys } from "@/lib/query/keys";
import type { FindingTrafficDetail } from "@/lib/types";

export function TrafficEvidenceViewer({
  findingId,
  bindingId,
  contextTask,
  onClose,
}: {
  findingId: string;
  bindingId: string | null;
  contextTask?: string;
  onClose: () => void;
}) {
  const queryClient = useQueryClient();
  const detailQuery = useQuery({
    queryKey: queryKeys.findingTrafficDetail(findingId, bindingId, contextTask),
    queryFn: () => api.findingTrafficDetail(findingId, bindingId as string, contextTask),
    enabled: bindingId !== null,
    placeholderData: (previous) => (bindingId ? undefined : previous),
    gcTime: 0,
    ...OPENED_RECORD,
  });
  const detail = detailQuery.data ?? null;
  const readFailed = detailQuery.isError && !detailQuery.isFetching;

  const more = useMutation({
    mutationFn: ({ binding, side, offset }: { binding: string; side: "request" | "response"; offset: number }) =>
      api.findingTrafficBody(findingId, binding, side, offset, contextTask),
    onSuccess: (next, { binding, side, offset }) =>
      void writeQueryData<FindingTrafficDetail>(
        queryClient,
        queryKeys.findingTrafficDetail(findingId, binding, contextTask),
        (current) =>
          current && current[side].next_offset === offset
            ? { ...current, [side]: { ...next, content: current[side].content + next.content } }
            : current,
      ),
    onError: (e) => toast.error(e.message),
  });
  const busy = more.isPending;

  return (
    <Dialog
      open={bindingId !== null}
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-4xl">
        <DialogHeader>
          <DialogTitle>{`Traffic evidence #${String(bindingId ?? "")}`}</DialogTitle>
          <DialogDescription className="break-all">
            {detail?.binding.snapshot.url ?? "View the request and response saved at binding time"}
          </DialogDescription>
        </DialogHeader>
        {readFailed && <ReadErrorNotice error={detailQuery.error} onRetry={() => void detailQuery.refetch()} />}
        {detail ? (
          <>
            {detail.binding.snapshot.rewritten ? (
              <p className="text-xs text-amber-600 dark:text-amber-400">
                {detail.binding.snapshot.rewrite_rule_ids?.length
                  ? `Rewritten by capture rules: ${String(detail.binding.snapshot.rewrite_rule_ids.map((id) => `#${id}`).join(", "))}`
                  : "Rewritten by capture rules"}
              </p>
            ) : null}
            <Tabs defaultValue="request">
              <TabsList>
                <TabsTrigger value="request">{"Request"}</TabsTrigger>
                <TabsTrigger value="response">{"Response"}</TabsTrigger>
              </TabsList>
              {(["request", "response"] as const).map((side) => (
                <TabsContent key={side} value={side}>
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="text-xs text-muted-foreground">
                      {`Body ${String(detail[side].total.toLocaleString("en-US"))} bytes`}
                      {detail[side].truncated ? ` · ${"preview"}` : ""}
                    </span>
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() =>
                        void api
                          .downloadFindingTrafficBody(findingId, detail.binding.id, side, contextTask)
                          .catch((e: Error) => toast.error(e.message))
                      }
                    >
                      {side === "request" ? "Download full request body" : "Download full response body"}
                    </Button>
                  </div>
                  <HttpCodeBlock
                    raw={`${(side === "request" ? detail.binding.snapshot.req_head : detail.binding.snapshot.resp_head)?.trimEnd() ?? ""}\n\n${detail[side].content}`}
                  />
                  {detail[side].truncated && !detail[side].binary ? (
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={busy || detailQuery.isFetching}
                      onClick={() =>
                        more.mutate({ binding: detail.binding.id, side, offset: detail[side].next_offset })
                      }
                    >
                      {"Load more body"}
                    </Button>
                  ) : null}
                </TabsContent>
              ))}
            </Tabs>
          </>
        ) : (
          !readFailed && <Skeleton className="h-56 w-full" />
        )}
      </DialogContent>
    </Dialog>
  );
}

export function CapturedTrafficViewer({ id, onClose }: { id: string | null; onClose: () => void }) {
  const detailQuery = useQuery({
    queryKey: queryKeys.trafficExchange(id),
    queryFn: () => api.trafficExchange(id as string),
    enabled: id !== null,
    placeholderData: (previous) => (id ? undefined : previous),
    gcTime: 0,
    ...OPENED_RECORD,
  });
  const detail = detailQuery.data ?? null;
  const readFailed = detailQuery.isError && !detailQuery.isFetching;
  return (
    <Dialog
      open={id !== null}
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-4xl">
        <DialogHeader>
          <DialogTitle>{"Traffic preview"}</DialogTitle>
          <DialogDescription>
            {`Traffic ID: ${String(id ?? "")}. The full body is saved when binding.`}
          </DialogDescription>
        </DialogHeader>
        {readFailed && <ReadErrorNotice error={detailQuery.error} onRetry={() => void detailQuery.refetch()} />}
        {detail ? (
          <Tabs defaultValue="request">
            <TabsList>
              <TabsTrigger value="request">{"Request"}</TabsTrigger>
              <TabsTrigger value="response">{"Response"}</TabsTrigger>
            </TabsList>
            <TabsContent value="request">
              <HttpCodeBlock raw={detail.req} />
            </TabsContent>
            <TabsContent value="response">
              <HttpCodeBlock raw={detail.resp} />
            </TabsContent>
          </Tabs>
        ) : (
          !readFailed && <Skeleton className="h-56 w-full" />
        )}
      </DialogContent>
    </Dialog>
  );
}
