import type { QueryClient } from "@tanstack/react-query";
import {
  HeadContent,
  Outlet,
  Scripts,
  createRootRouteWithContext,
  redirect,
  useRouterState,
} from "@tanstack/react-router";

import appCss from "../styles.css?url";
import { AppShell } from "#/components/layout/app.shell";
import { getCurrentDashboardUser } from "#/lib/auth.functions";

export const Route = createRootRouteWithContext<{ queryClient: QueryClient }>()(
  {
    head: () => ({
      meta: [
        { charSet: "utf-8" },
        {
          name: "viewport",
          content: "width=device-width, initial-scale=1",
        },
        {
          title: "LinkPTT | Administração",
        },
        {
          name: "description",
          content: "Painel administrativo do LinkPTT.",
        },
      ],
      links: [
        {
          rel: "stylesheet",
          href: appCss,
        },
      ],
    }),

    beforeLoad: async ({ location }) => {
      if (location.pathname === "/login") {
        return;
      }

      const user = await getCurrentDashboardUser();

      if (!user) {
        throw redirect({ to: "/login" });
      }
    },

    component: RootComponent,
    shellComponent: RootDocument,
  },
);

function RootComponent() {
  const pathname = useRouterState({
    select: (state) => state.location.pathname,
  });

  if (pathname === "/login") {
    return <Outlet />;
  }

  return (
    <AppShell>
      <Outlet />
    </AppShell>
  );
}

function RootDocument({ children }: { children: React.ReactNode }) {
  return (
    <html lang="pt-BR" className="dark">
      <head>
        <HeadContent />
      </head>
      <body>
        {children}

        <Scripts />
      </body>
    </html>
  );
}
