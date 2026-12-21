import { createHash } from "node:crypto";

interface RefreshEntry<T> {
  promise: Promise<T>;
}

export function createRefreshTokenCoordinator<T>(
  refresh: (refreshToken: string) => Promise<T>,
  reuseWindowMs = 30_000,
): (refreshToken: string) => Promise<T> {
  if (!Number.isFinite(reuseWindowMs) || reuseWindowMs < 0) {
    throw new Error("Invalid refresh reuse window.");
  }

  const entries = new Map<string, RefreshEntry<T>>();

  return (refreshToken: string): Promise<T> => {
    if (!refreshToken) {
      return Promise.reject(new Error("Refresh token is required."));
    }

    // Não armazenamos o token original como chave do Map.
    const key = createHash("sha256").update(refreshToken).digest("base64url");

    const existing = entries.get(key);

    if (existing) {
      return existing.promise;
    }

    const entry: RefreshEntry<T> = {
      promise: Promise.resolve().then(() => refresh(refreshToken)),
    };

    entries.set(key, entry);

    void entry.promise.then(
      () => {
        // Permite reutilizar o resultado durante a janela de concorrência.
        const timer = setTimeout(() => {
          if (entries.get(key) === entry) {
            entries.delete(key);
          }
        }, reuseWindowMs);

        // Não mantém o processo Node aberto apenas por causa desse timer.
        (timer as unknown as { unref?: () => void }).unref?.();
      },
      () => {
        // Falhas não ficam armazenadas: uma nova tentativa será permitida.
        if (entries.get(key) === entry) {
          entries.delete(key);
        }
      },
    );

    return entry.promise;
  };
}
