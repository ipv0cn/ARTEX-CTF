/** Milliseconds in human terms, only echoed next to the input so nobody counts zeros. */
export function humanMs(ms: number) {
  if (!Number.isFinite(ms) || ms <= 0) return "";
  if (ms < 1000) return `${String(ms)}ms`;
  const seconds = Number((ms / 1000).toFixed(2));
  if (seconds < 60) return `${String(seconds)}s`;
  return `${String(Number((ms / 60_000).toFixed(2)))}min`;
}
