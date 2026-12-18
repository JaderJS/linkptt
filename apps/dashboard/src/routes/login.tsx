import { createFileRoute, redirect } from "@tanstack/react-router";

import { getCurrentDashboardUser } from "#/lib/auth.functions";

export const Route = createFileRoute("/login")({
  beforeLoad: async () => {
    const user = await getCurrentDashboardUser();

    if (user) {
      throw redirect({ to: "/" });
    }
  },

  component: LoginPage,
});

function LoginPage() {
  return (
    <main className="flex min-h-svh items-center justify-center bg-background p-6">
      <section className="w-full max-w-md space-y-8 rounded-xl border bg-card p-8 shadow-sm">
        <div className="space-y-2 text-center">
          <div className="mx-auto flex size-14 items-center justify-center rounded-xl bg-primary text-primary-foreground text-xl font-bold">
            L
          </div>

          <h1 className="text-2xl font-semibold tracking-tight">
            LinkPTT
          </h1>

          <p className="text-sm text-muted-foreground">
            Management Console
          </p>
        </div>

        <div className="space-y-4">
          <div className="text-center">
            <h2 className="font-medium">
              Acesse sua conta
            </h2>

            <p className="mt-1 text-sm text-muted-foreground">
              Utilize sua conta Fieldlink para acessar o painel.
            </p>
          </div>

          <a
            href="/auth/login"
            className="flex h-11 w-full items-center justify-center rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground transition-colors hover:bg-primary/90"
          >
            Entrar com Fieldlink Identity
          </a>
        </div>

        <p className="text-center text-xs text-muted-foreground">
          Autenticação protegida por OpenID Connect.
        </p>
      </section>
    </main>
  );
}