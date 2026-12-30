import * as React from "react";

import { ChallengeWorkbench } from "@/components/ctf/challenge-workbench";
import { CTF_PRERENDER_MAX } from "@/components/ctf/links";

// 静态导出只能为 generateStaticParams 列出的参数生成页面。预渲染常见 ID 区间；
// 超出区间的题目由 /ctf/challenges/view?id= 静态查询路由兜底（见 links.ts）。
export function generateStaticParams() {
  return Array.from({ length: CTF_PRERENDER_MAX }, (_, i) => ({ id: String(i + 1) }));
}

export default async function CtfChallengePage({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return (
    <React.Suspense fallback={null}>
      <ChallengeWorkbench challengeId={id} />
    </React.Suspense>
  );
}
