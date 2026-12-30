import type { Finding } from "@/lib/types";

export function findingReportMarkdown(finding: Pick<Finding, "report" | "traffic_count" | "report_stale">): string {
  if (!finding.report?.trim()) return "";

  const count = finding.traffic_count;
  const context = ["HTTP excerpts are part of the report text."];
  if (count === 0) context.push("No linked traffic");
  else if (count !== undefined && count > 0) {
    context.push("See linked traffic for original captured messages.", `Traffic evidence: ${String(count)}`);
  }

  if (finding.report_stale) {
    context.unshift("Traffic evidence has changed; the detailed report is pending an update.");
  }
  return `> ${context.join(" ")}\n\n${finding.report}`;
}
