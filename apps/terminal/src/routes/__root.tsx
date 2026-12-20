import { HeadContent, Scripts, createRootRoute } from "@tanstack/react-router";
import { TanStackRouterDevtoolsPanel } from "@tanstack/react-router-devtools";
import { TanStackDevtools } from "@tanstack/react-devtools";
import { redirect } from "@tanstack/react-router";

import { getCurrentTerminalUser } from "#/lib/auth.functions";
import appCss from "../styles.css?url";

export const Route = createRootRoute({
  head: () => ({
    meta: [
      {
        charSet: "utf-8",
      },
      {
        name: "viewport",
        content: "width=device-width, initial-scale=1",
      },
      {
        title: "LinkPTT",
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
    const isPublicRoute =
      location.pathname === "/login" ||
      location.pathname === "/api/websocket-ticket" ||
      location.pathname.startsWith("/auth/");

    if (isPublicRoute) {
      return { user: null };
    }

    const user = await getCurrentTerminalUser();

    if (!user) {
      throw redirect({
        to: "/login",
        search: {
          error: undefined,
          loggedOut: false,
        },
      });
    }

    return { user };
  },
  shellComponent: RootDocument,
});

function RootDocument({ children }: { children: React.ReactNode }) {
  return (
    <html lang="pt-BR">
      <head>
        <HeadContent />
      </head>
      <body>
        {children}
        <TanStackDevtools
          config={{
            position: "bottom-right",
          }}
          plugins={[
            {
              name: "Tanstack Router",
              render: <TanStackRouterDevtoolsPanel />,
            },
          ]}
        />
        <Scripts />
      </body>
    </html>
  );
}
