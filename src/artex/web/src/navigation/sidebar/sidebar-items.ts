import {
  Activity,
  Ban,
  BellRing,
  BookOpen,
  Bot,
  Brain,
  Bug,
  ClipboardList,
  DatabaseIcon,
  FolderOpen,
  FolderSync,
  Globe2,
  LayoutDashboard,
  LifeBuoy,
  ListChecksIcon,
  type LucideIcon,
  MessageSquare,
  Network,
  PlusCircleIcon,
  Plug,
  Radar,
  Radio,
  RadioTower,
  ScrollText,
  Settings2,
  ShieldAlert,
  SwordIcon,
  Sparkles,
  SquareTerminal,
  Target,
  Terminal,
  Trash2,
  Wrench,
} from "lucide-react";

import { GunIcon } from "@/components/icons/gun-icon";

// color 是每个菜单项的主色，驱动：图标着色、选中态淡色底、左侧色条。
// 亮色主题下这些霓虹色对比度不足，所以渲染时不直接写死 item.color，
// 而是写进 --navc 这个 CSS 变量，由 globals.css 按主题模式压深/提亮。

export type NavBadge = "new" | "soon";

export interface NavSubItem {
  id: string;
  title: string;
  url: string;
  icon?: LucideIcon;
  badge?: NavBadge;
  disabled?: boolean;
  newTab?: boolean;
}

interface NavItemBase {
  id: string;
  title: string;
  /** 该项专属色（hex）。侧栏图标、选中态左侧色条与文字都取这个值。 */
  color?: string;
  icon?: LucideIcon;
  badge?: NavBadge;
  disabled?: boolean;
  newTab?: boolean;
}

export interface NavMainLinkItem extends NavItemBase {
  url: string;
  subItems?: never;
}

export interface NavMainParentItem extends NavItemBase {
  subItems: NavSubItem[];
}

export type NavMainItem = NavMainLinkItem | NavMainParentItem;

export interface NavGroup {
  id: number;
  label?: string;
  items: NavMainItem[];
}

// CTF 导航（docs/10 §2.2）：
//   工作台 / 题目 / 知识 / 智能 / 运维 / 高级（折叠，旧渗透页面保留 URL 但默认隐藏）。
// 所有菜单项沿用统一强调色 --primary。
export const sidebarItems: NavGroup[] = [
  {
    id: 1,
    label: "工作台",
    items: [
      { id: "dashboard", color: "#cc785c", title: "仪表盘", url: "/dashboard", icon: LayoutDashboard },
      { id: "chat", color: "#cc785c", title: "对话", url: "/chat", icon: MessageSquare },
    ],
  },
  {
    id: 2,
    label: "题目",
    items: [
      { id: "ctf", color: "#cc785c", title: "题单", url: "/ctf", icon: ListChecksIcon },
      { id: "ctf-manage", color: "#cc785c", title: "题库管理", url: "/ctf/manage", icon: DatabaseIcon },
      { id: "ctf-new", color: "#cc785c", title: "新建题目", url: "/ctf/new", icon: PlusCircleIcon },
    ],
  },
  {
    id: 3,
    label: "知识",
    items: [
      { id: "skills", color: "#cc785c", title: "技能库", url: "/system/skills", icon: Sparkles },
      { id: "cve", color: "#cc785c", title: "CVE", url: "/system/cve", icon: BookOpen },
      { id: "kb", color: "#cc785c", title: "知识库", url: "/system/kb", icon: GunIcon },
    ],
  },
  {
    id: 4,
    label: "智能",
    items: [
      { id: "llm", color: "#cc785c", title: "LLM", url: "/system/llm", icon: Brain },
      { id: "agents", color: "#cc785c", title: "Agent", url: "/system/agents", icon: Bot },
      { id: "mcp", color: "#cc785c", title: "MCP", url: "/system/mcp", icon: Plug },
      { id: "tools", color: "#cc785c", title: "工具", url: "/system/tools", icon: Wrench },
    ],
  },
  {
    id: 5,
    label: "运维",
    items: [
      { id: "logs", color: "#cc785c", title: "日志", url: "/system/logs", icon: ScrollText },
      { id: "settings", color: "#cc785c", title: "系统配置", url: "/system/settings", icon: Settings2 },
    ],
  },
  {
    id: 6,
    label: "高级",
    items: [
      {
        id: "advanced-pentest",
        color: "#cc785c",
        title: "旧渗透工具",
        icon: ShieldAlert,
        subItems: [
          { id: "tasks", title: "外网任务", url: "/function/tasks", icon: Target },
          { id: "intranet", title: "内网横向", url: "/intranet", icon: Radar },
          { id: "c2", title: "C2 后门", url: "/c2", icon: RadioTower },
          { id: "webshell", title: "Shell 管理", url: "/webshell", icon: SquareTerminal },
          { id: "assets", title: "资产", url: "/function/assets", icon: Network },
          { id: "sync", title: "资产同步", url: "/function/sync", icon: FolderSync },
          { id: "findings", title: "漏洞发现", url: "/function/findings", icon: Bug },
          { id: "traffic", title: "流量", url: "/function/traffic", icon: Activity },
          { id: "commands", title: "工具执行", url: "/function/commands", icon: Terminal },
          { id: "workspace", title: "工作空间", url: "/function/workspace", icon: FolderOpen },
          { id: "llm-records", title: "LLM 录制", url: "/function/llm-records", icon: Radio },
          { id: "proxy-pool", title: "代理池", url: "/proxy-pool", icon: Globe2 },
          { id: "armor", title: "破甲模式", url: "/armor", icon: SwordIcon },
          { id: "intercept", title: "拦截规则", url: "/system/intercept", icon: ShieldAlert },
          { id: "asset-intercept", title: "资产拦截", url: "/system/intercept/assets", icon: Ban },
          { id: "approvals", title: "审批记录", url: "/system/intercept/approvals", icon: ClipboardList },
          { id: "cleanup", title: "垃圾清理", url: "/system/cleanup", icon: Trash2 },
          { id: "notify", title: "通知推送", url: "/system/notify", icon: BellRing },
        ],
      },
    ],
  },
  {
    id: 7,
    items: [
      { id: "help", color: "#cc785c", title: "上手说明", url: "/help", icon: LifeBuoy },
    ],
  },
];
