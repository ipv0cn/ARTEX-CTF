"use client";

import type { ReactNode } from "react";

import { DirectionProvider } from "@/components/ui/direction";

// AppDirectionProvider fixes the writing direction for Radix primitives
// (ScrollArea, Tabs, ...). Radix reads direction from DirectionProvider or a
// dir prop, not from <html dir>. The UI is left-to-right only.
export function AppDirectionProvider({ children }: { children: ReactNode }) {
  return <DirectionProvider dir="ltr">{children}</DirectionProvider>;
}
