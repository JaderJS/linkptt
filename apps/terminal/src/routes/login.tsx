import { createFileRoute, redirect } from "@tanstack/react-router";
import { Radio, ShieldCheck } from "lucide-react";

import { getCurrentTerminalUser } from "#/lib/auth.functions";

export const Route = createFileRoute("/login")({
  validateSearch: (search: Record<string, unknown>) => ({
    error: typeof search.error === "string" ? search.error : undefined,
    loggedOut: search.loggedOut === "1",
  }),

  beforeLoad: async () => {
    const user = await getCurrentTerminalUser();

    if (user) {
      throw redirect({ to: "/" });
    }
  },

  component: LoginPage,
});

function LoginPage() {
  const { error, loggedOut } = Route.useSearch();

  return (
    <main className="flex min-h-screen items-center justify-center bg-background p-6">
      <section className="w-full max-w-md rounded-xl border bg-card p-8 shadow-sm">
        <div className="mb-8 flex flex-col items-center text-center">
          <div className="mb-5 flex size-14 items-center justify-center rounded-xl bg-primary text-primary-foreground">
            <Radio className="size-8" />
          </div>

          <h1 className="text-2xl font-bold tracking-tight">
            LinkPTT Terminal
          </h1>

          <p className="mt-2 text-sm text-muted-foreground">
            Comunicação Push-to-Talk
          </p>
        </div>

        {error === "authentication_failed" && (
          <p className="mb-5 rounded-lg bg-destructive/10 p-3 text-sm text-destructive">
            Não foi possível autenticar. Tente novamente.
          </p>
        )}

        {loggedOut && (
          <p className="mb-5 rounded-lg bg-muted p-3 text-sm text-muted-foreground">
            Sua sessão foi encerrada.
          </p>
        )}

        <a
          href="/auth/login"
          className="flex h-11 w-full items-center justify-center gap-2 rounded-lg bg-primary px-4 text-sm font-medium text-primary-foreground transition-opacity hover:opacity-90"
        >
          <ShieldCheck className="size-4" />
          Entrar com Fieldlink Identity
        </a>

        <p className="mt-6 text-center text-xs text-muted-foreground">
          Autenticação segura utilizando OpenID Connect.
        </p>
      </section>
    </main>
  );
}
