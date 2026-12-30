import {
  BlocksIcon,
  BotIcon,
  BugIcon,
  CircuitBoardIcon,
  CpuIcon,
  FileSearchIcon,
  FlagIcon,
  Globe2Icon,
  KeyRoundIcon,
  type LucideIcon,
  PuzzleIcon,
  SmartphoneIcon,
  TerminalIcon,
  WrenchIcon,
} from "lucide-react";

import { cn } from "@/lib/utils";

export interface CategoryMeta {
  key: string;
  label: string;
  icon: LucideIcon;
  text: string;
  bg: string;
  border: string;
  bar: string;
}

// 类别颜色/图标固定（docs/10 §5）。未知类别统一落到 misc。
const CATEGORY_META: Record<string, CategoryMeta> = {
  web: {
    key: "web",
    label: "Web",
    icon: Globe2Icon,
    text: "text-blue-500",
    bg: "bg-blue-500/10",
    border: "border-blue-500/30",
    bar: "bg-blue-500",
  },
  pwn: {
    key: "pwn",
    label: "Pwn",
    icon: BugIcon,
    text: "text-red-500",
    bg: "bg-red-500/10",
    border: "border-red-500/30",
    bar: "bg-red-500",
  },
  rev: {
    key: "rev",
    label: "Rev",
    icon: CpuIcon,
    text: "text-violet-500",
    bg: "bg-violet-500/10",
    border: "border-violet-500/30",
    bar: "bg-violet-500",
  },
  crypto: {
    key: "crypto",
    label: "Crypto",
    icon: KeyRoundIcon,
    text: "text-amber-500",
    bg: "bg-amber-500/10",
    border: "border-amber-500/30",
    bar: "bg-amber-500",
  },
  misc: {
    key: "misc",
    label: "Misc",
    icon: WrenchIcon,
    text: "text-cyan-500",
    bg: "bg-cyan-500/10",
    border: "border-cyan-500/30",
    bar: "bg-cyan-500",
  },
  forensics: {
    key: "forensics",
    label: "Forensics",
    icon: FileSearchIcon,
    text: "text-teal-500",
    bg: "bg-teal-500/10",
    border: "border-teal-500/30",
    bar: "bg-teal-500",
  },
  osint: {
    key: "osint",
    label: "OSINT",
    icon: PuzzleIcon,
    text: "text-emerald-500",
    bg: "bg-emerald-500/10",
    border: "border-emerald-500/30",
    bar: "bg-emerald-500",
  },
  "ai-ml": {
    key: "ai-ml",
    label: "AI/ML",
    icon: BotIcon,
    text: "text-pink-500",
    bg: "bg-pink-500/10",
    border: "border-pink-500/30",
    bar: "bg-pink-500",
  },
  mobile: {
    key: "mobile",
    label: "Mobile",
    icon: SmartphoneIcon,
    text: "text-orange-500",
    bg: "bg-orange-500/10",
    border: "border-orange-500/30",
    bar: "bg-orange-500",
  },
  blockchain: {
    key: "blockchain",
    label: "Blockchain",
    icon: BlocksIcon,
    text: "text-yellow-500",
    bg: "bg-yellow-500/10",
    border: "border-yellow-500/30",
    bar: "bg-yellow-500",
  },
  hardware: {
    key: "hardware",
    label: "Hardware",
    icon: CircuitBoardIcon,
    text: "text-slate-400",
    bg: "bg-slate-400/10",
    border: "border-slate-400/30",
    bar: "bg-slate-400",
  },
  ppc: {
    key: "ppc",
    label: "PPC",
    icon: TerminalIcon,
    text: "text-purple-300",
    bg: "bg-purple-300/10",
    border: "border-purple-300/30",
    bar: "bg-purple-300",
  },
};

export const CATEGORY_ORDER = [
  "web",
  "pwn",
  "rev",
  "crypto",
  "misc",
  "forensics",
  "osint",
  "ai-ml",
  "mobile",
  "blockchain",
  "hardware",
  "ppc",
];

const CATEGORY_ALIASES: Record<string, string> = {
  web: "web",
  websec: "web",
  pwn: "pwn",
  pwnable: "pwn",
  binary: "pwn",
  rev: "rev",
  reverse: "rev",
  reversing: "rev",
  crypto: "crypto",
  cryptography: "crypto",
  misc: "misc",
  mixed: "misc",
  forensics: "forensics",
  forensic: "forensics",
  osint: "osint",
  ai: "ai-ml",
  "ai-ml": "ai-ml",
  ml: "ai-ml",
  mobile: "mobile",
  android: "mobile",
  ios: "mobile",
  blockchain: "blockchain",
  web3: "blockchain",
  smartcontract: "blockchain",
  hardware: "hardware",
  iot: "hardware",
  ppc: "ppc",
  programming: "ppc",
};

export function normalizeCategory(category?: string | null): string {
  const raw = (category ?? "").trim().toLowerCase();
  if (!raw) return "misc";
  return CATEGORY_ALIASES[raw] ?? (CATEGORY_META[raw] ? raw : "misc");
}

export function categoryMeta(category?: string | null): CategoryMeta {
  return CATEGORY_META[normalizeCategory(category)] ?? CATEGORY_META.misc;
}

export function categorySortIndex(category?: string | null): number {
  const idx = CATEGORY_ORDER.indexOf(normalizeCategory(category));
  return idx < 0 ? CATEGORY_ORDER.length : idx;
}

export function CategoryBadge({
  category,
  className,
  showIcon = true,
}: {
  category?: string | null;
  className?: string;
  showIcon?: boolean;
}) {
  const meta = categoryMeta(category);
  const Icon = meta.icon;
  return (
    <span
      className={cn(
        "inline-flex shrink-0 items-center gap-1 rounded-md border px-2 py-0.5 text-xs font-medium whitespace-nowrap",
        meta.text,
        meta.bg,
        meta.border,
        className,
      )}
    >
      {showIcon && <Icon className="size-3" />}
      {meta.label}
    </span>
  );
}

export function CategoryIcon({ category, className }: { category?: string | null; className?: string }) {
  const meta = categoryMeta(category);
  const Icon = meta.icon;
  return <Icon className={cn("size-4", meta.text, className)} />;
}

export { FlagIcon as CtfFlagIcon };
