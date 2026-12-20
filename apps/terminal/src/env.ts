import { z } from "zod";

const env = z
  .object({
    NODE_ENV: z
      .enum(["development", "production"])
      .transform((arg) => arg.toUpperCase())
      .default("development"),

    LINKPTT_IDENTITY_ISSUER: z.url(),
    LINKPTT_IDENTITY_RESOURCE: z.url(),
    LINKPTT_TERMINAL_IDENTITY_CLIENT_ID: z.string().min(1),
    LINKPTT_TERMINAL_IDENTITY_CLIENT_SECRET: z.string().min(1),
    LINKPTT_SESSION_ENCRYPTION_KEY: z.string().min(32),

    LINKPTT_TERMINAL_IDENTITY_REDIRECT_URI: z.url(),
  })
  .parse(process.env);

export { env };
