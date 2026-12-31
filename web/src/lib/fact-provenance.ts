import type { TaskNode } from "@/lib/types";

// A stored fact can be confirmed as a record without verifying its content.
// Facts created by the removed Dreamer role keep origin "dreamer"; both that
// and an explicit unverified provenance are shown as unverified.
export function isUnverifiedFact(node: TaskNode): boolean {
  if (node.type !== "fact" || node.state !== "confirmed") return false;
  if (node.origin === "dreamer") return true;
  if (!node.payload) return false;
  try {
    return JSON.parse(node.payload)?.provenance === "unverified";
  } catch {
    return false; // Legacy facts can contain plain text.
  }
}
