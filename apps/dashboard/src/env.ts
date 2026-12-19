import { z } from "zod";

const env = z
  .object({
    NODE_ENV: z
      .enum(["development", "production"])
      .transform((arg) => arg.toUpperCase())
      .default("development"),
    LINKPTT_IDENTITY_ISSUER: z.string(),
    LINKPTT_IDENTITY_RESOURCE: z.string(),
    LINKPTT_IDENTITY_CLIENT_ID: z.string(),
    LINKPTT_IDENTITY_CLIENT_SECRET: z.string(),
    LINKPTT_SESSION_ENCRYPTION_KEY: z
      .string()
      .min(32, { error: "Must contain at least 32 characters" }),
    LINKPTT_IDENTITY_REDIRECT_URI: z.url(),
  })
  .parse(process.env);

export { env };
