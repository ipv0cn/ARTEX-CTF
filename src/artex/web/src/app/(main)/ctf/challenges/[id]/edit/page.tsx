import { ChallengeForm } from "@/components/ctf/challenge-form";
import { CTF_PRERENDER_MAX } from "@/components/ctf/links";

// 与题目工作台使用同一预渲染 ID 区间；超出区间走 /ctf/challenges/view/edit?id=。
export function generateStaticParams() {
  return Array.from({ length: CTF_PRERENDER_MAX }, (_, i) => ({ id: String(i + 1) }));
}

export default async function CtfEditChallengePage({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <ChallengeForm challengeId={id} />;
}
