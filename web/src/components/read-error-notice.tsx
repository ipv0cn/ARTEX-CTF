"use client";

import { Button } from "@/components/ui/button";

export function ReadErrorNotice({ error, onRetry }: { error: Error | null; onRetry: () => void }) {
  return (
    <div className="flex items-center justify-between gap-3 text-destructive text-sm">
      <span role="alert" className="wrap-anywhere">
        {`Load failed: ${String(error?.message ?? "")}`}
      </span>
      <Button variant="outline" size="sm" onClick={onRetry}>
        {"Retry"}
      </Button>
    </div>
  );
}
