"use client";

import Link from "next/link";
import { useSearchParams } from "next/navigation";

import { ArrowLeftIcon } from "lucide-react";

import { Button } from "@/components/ui/button";

import { ChallengeWorkbench } from "./challenge-workbench";

export function ChallengeWorkbenchQuery() {
  const sp = useSearchParams();
  const id = sp.get("id");
  if (!id) {
    return (
      <div className="flex flex-col items-start gap-3 py-16">
        <div className="text-sm text-muted-foreground">缺少题目 ID。</div>
        <Button variant="outline" asChild>
          <Link href="/ctf">
            <ArrowLeftIcon /> 返回题单
          </Link>
        </Button>
      </div>
    );
  }
  return <ChallengeWorkbench challengeId={id} />;
}
