// CTF 路由辅助：静态导出只能预渲染 generateStaticParams 列出的参数。
// 常见低 ID 使用规范路径 /ctf/challenges/<id>；超出预渲染范围的题目退回
// 静态查询路由 /ctf/challenges/view?id=<id>，避免 Go SPA 兜底命中根重定向。
export const CTF_PRERENDER_MAX = 200;

function inPrerenderRange(id: number | string): number | null {
  const n = Number(id);
  if (!Number.isFinite(n) || n <= 0 || Math.floor(n) !== n || n > CTF_PRERENDER_MAX) return null;
  return n;
}

export function challengeHref(id: number | string): string {
  const n = inPrerenderRange(id);
  if (n !== null) return "/ctf/challenges/" + n;
  return "/ctf/challenges/view?id=" + encodeURIComponent(String(id));
}

export function editChallengeHref(id: number | string): string {
  const n = inPrerenderRange(id);
  if (n !== null) return "/ctf/challenges/" + n + "/edit";
  return "/ctf/challenges/view/edit?id=" + encodeURIComponent(String(id));
}

export function challengeAttemptHref(id: number | string, taskId: string): string {
  const base = challengeHref(id);
  return base + (base.includes("?") ? "&" : "?") + "attempt=" + encodeURIComponent(taskId);
}

// 题目 attempt 的协同会话在 /chat 内以 ?ctfTask=<taskId> 选中。
export function conversationTaskHref(taskId: string): string {
  return "/chat?ctfTask=" + encodeURIComponent(taskId);
}
