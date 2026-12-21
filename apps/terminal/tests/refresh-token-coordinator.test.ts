import { describe, expect, test } from "bun:test";
import { createRefreshTokenCoordinator } from "#/lib/refresh-token-coordinator";

type RefreshResult = {
  accessToken: string;
  refreshToken: string;
  expiresIn: number;
};

function deferred<T>() {
  let resolve!: (value: T) => void;

  const promise = new Promise<T>((resolvePromise) => {
    resolve = resolvePromise;
  });

  return { promise, resolve };
}

describe("createRefreshTokenCoordinator", () => {
  test("coalesces concurrent refreshes using the same refresh token", async () => {
    const pendingRefresh = deferred<RefreshResult>();
    let calls = 0;

    const refresh = async (refreshToken: string): Promise<RefreshResult> => {
      calls += 1;
      expect(refreshToken).toBe("refresh-token-a");

      return pendingRefresh.promise;
    };

    const coordinateRefresh = createRefreshTokenCoordinator(refresh, 30_000);

    const first = coordinateRefresh("refresh-token-a");
    const second = coordinateRefresh("refresh-token-a");

    // As duas chamadas devem compartilhar a mesma Promise.
    expect(first).toBe(second);

    await Promise.resolve();

    // Apenas uma chamada ao Identity.
    expect(calls).toBe(1);

    const expected: RefreshResult = {
      accessToken: "access-token-new",
      refreshToken: "refresh-token-new",
      expiresIn: 3600,
    };

    pendingRefresh.resolve(expected);

    await expect(first).resolves.toBe(expected);
    await expect(second).resolves.toBe(expected);

    // Mesmo após a conclusão, o resultado é reutilizado
    // durante a janela de reaproveitamento.
    await expect(coordinateRefresh("refresh-token-a")).resolves.toBe(expected);

    expect(calls).toBe(1);
  });

  test("processes different refresh tokens independently", async () => {
    const calls: string[] = [];

    const refresh = async (refreshToken: string): Promise<RefreshResult> => {
      calls.push(refreshToken);

      return {
        accessToken: `access-${refreshToken}`,
        refreshToken: `next-${refreshToken}`,
        expiresIn: 3600,
      };
    };

    const coordinateRefresh = createRefreshTokenCoordinator(refresh);

    const [first, second] = await Promise.all([
      coordinateRefresh("refresh-token-a"),
      coordinateRefresh("refresh-token-b"),
    ]);

    expect(calls).toHaveLength(2);
    expect(calls).toContain("refresh-token-a");
    expect(calls).toContain("refresh-token-b");

    expect(first.accessToken).toBe("access-refresh-token-a");
    expect(second.accessToken).toBe("access-refresh-token-b");
  });

  test("allows retry after a failed refresh", async () => {
    let attempts = 0;

    const expected: RefreshResult = {
      accessToken: "access-token-new",
      refreshToken: "refresh-token-new",
      expiresIn: 3600,
    };

    const refresh = async (): Promise<RefreshResult> => {
      attempts += 1;

      if (attempts === 1) {
        throw new Error("Temporary Identity failure");
      }

      return expected;
    };

    const coordinateRefresh = createRefreshTokenCoordinator(refresh);

    await expect(coordinateRefresh("refresh-token-a")).rejects.toThrow(
      "Temporary Identity failure",
    );

    // Uma falha não deve deixar uma Promise rejeitada em cache.
    await expect(coordinateRefresh("refresh-token-a")).resolves.toEqual(
      expected,
    );

    expect(attempts).toBe(2);
  });

  test("rejects an empty refresh token", async () => {
    const coordinateRefresh = createRefreshTokenCoordinator(
      async (): Promise<RefreshResult> => ({
        accessToken: "access-token",
        refreshToken: "refresh-token",
        expiresIn: 3600,
      }),
    );

    await expect(coordinateRefresh("")).rejects.toThrow(
      "Refresh token is required.",
    );
  });

  test("rejects an invalid reuse window", () => {
    expect(() =>
      createRefreshTokenCoordinator(
        async (): Promise<RefreshResult> => ({
          accessToken: "access-token",
          refreshToken: "refresh-token",
          expiresIn: 3600,
        }),
        -1,
      ),
    ).toThrow("Invalid refresh reuse window.");
  });
});
