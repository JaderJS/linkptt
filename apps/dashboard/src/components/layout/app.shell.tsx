import type { ReactNode, CSSProperties } from "react";

import { AppHeader } from "#/components/layout/app.header";
import { AppSidebar } from "#/components/layout/app.sidebar";

import { SidebarInset, SidebarProvider } from "@/components/ui/sidebar";

type AppShellProps = {
  children: ReactNode;
};

export function AppShell({ children }: AppShellProps) {
  return (
    <SidebarProvider
      defaultOpen
      style={
        {
          "--sidebar-width": "17rem",
          "--sidebar-width-icon": "3.5rem",
        } as CSSProperties
      }
    >
      <AppSidebar />

      <SidebarInset className="min-h-svh">
        <AppHeader />

        <main className="flex flex-1 flex-col gap-6 p-4 md:p-6">
          {children}
        </main>

        <footer className="border-t px-6 py-3 text-xs text-muted-foreground">
          LinkPTT Management Console
        </footer>
      </SidebarInset>
    </SidebarProvider>
  );
}
