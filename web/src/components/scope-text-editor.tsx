"use client";

import * as React from "react";

import { Badge } from "@/components/ui/badge";
import { Field, FieldDescription, FieldError, FieldLabel } from "@/components/ui/field";
import { Textarea } from "@/components/ui/textarea";
import type { ParsedAssetScopeText } from "@/lib/asset-scope";
import type { AssetScopeKind } from "@/lib/types";

const SCOPE_KIND_LABELS: Record<AssetScopeKind, string> = {
  domain: "domain",
  ip: "IP",
  cidr: "CIDR",
  icp: "ICP",
  keyword: "keyword",
};

export function ScopeTextEditor({
  id,
  value,
  onValueChange,
  parsed,
  label = "Asset scope",
  description = "One per line; domains, IPs, CIDRs, ICP filings, and keywords are recognized automatically.",
}: {
  id: string;
  value: string;
  onValueChange: (value: string) => void;
  parsed: ParsedAssetScopeText;
  label?: string;
  description?: string;
}) {
  const counts = React.useMemo(() => {
    const result = new Map<AssetScopeKind, number>();
    for (const rule of parsed.rules) result.set(rule.kind, (result.get(rule.kind) ?? 0) + 1);
    return result;
  }, [parsed.rules]);

  return (
    <Field data-invalid={parsed.errors.length > 0}>
      <FieldLabel htmlFor={id}>{label}</FieldLabel>
      <FieldDescription>{description}</FieldDescription>
      <Textarea
        id={id}
        rows={8}
        value={value}
        aria-invalid={parsed.errors.length > 0}
        placeholder={`example.com\n203.0.113.10\n198.51.100.0/24\nBeijing ICP 12345678-1\n${"Keyword"}`}
        className="min-h-36 resize-y font-mono text-sm"
        onChange={(event) => onValueChange(event.target.value)}
      />
      {parsed.rules.length > 0 && (
        <div className="flex flex-wrap items-center gap-1.5 text-muted-foreground text-xs">
          <span>{`${String(parsed.rules.length)} recognized`}</span>
          {Object.entries(SCOPE_KIND_LABELS).map(([kind, kindLabel]) => {
            const count = counts.get(kind as AssetScopeKind) ?? 0;
            return count > 0 ? (
              <Badge key={kind} variant="secondary" className="font-mono tabular-nums">
                {kindLabel} {count}
              </Badge>
            ) : null;
          })}
        </div>
      )}
      {parsed.errors.length > 0 && (
        <FieldError>
          {parsed.errors.slice(0, 5).map((item) => (
            <span key={`${item.line}-${item.error}`} className="block">
              {`Line ${String(item.line)}: ${String(item.error)}`}
            </span>
          ))}
          {parsed.errors.length > 5 && (
            <span className="block">{`${String(parsed.errors.length - 5)} more errors`}</span>
          )}
        </FieldError>
      )}
    </Field>
  );
}
