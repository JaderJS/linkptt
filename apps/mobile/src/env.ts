import { z } from "zod";

const env = z
  .object({
    EXPO_PUBLIC_IDENTITY_AUTH_URL: z.string().min(1),
    EXPO_PUBLIC_IDENTITY_CLIENT_ID: z.string().min(1),
    EXPO_PUBLIC_LINKPTT_RESOURCE: z.string().min(1),
  })
  .parse(process.env);

export { env };
