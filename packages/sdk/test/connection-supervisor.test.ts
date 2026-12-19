import { expect, test } from "bun:test";
import {
  ConnectionSupervisor,
  InvalidSupervisorOptionsError,
  LinkPTTClient,
  SupervisorAlreadyStoppedError,
} from "../src/index.js";
import { FakeControlTransport } from "./fake-control-transport.js";
import { FakeTimerScheduler } from "./fake-timer-scheduler.js";

async function waitFor(
  predicate: () => boolean,
  timeoutMs = 500,
): Promise<void> {
  const startedAt = Date.now();
  while (!predicate()) {
    if (Date.now() - startedAt > timeoutMs) {
      throw new Error("Timed out waiting for expected supervisor state.");
    }
    await new Promise((resolve) => setTimeout(resolve, 0));
  }
}

function createClient(transport: FakeControlTransport): LinkPTTClient {
  return new LinkPTTClient({ transport });
}

test("connects, exposes the active client, and stops cleanly", async () => {
  const transport = new FakeControlTransport();
  const supervisor = new ConnectionSupervisor({
    createClient: () => createClient(transport),
  });
  const states: string[] = [];
  supervisor.on("state", ({ status }) => states.push(status));

  const running = supervisor.start();
  await waitFor(() => supervisor.state.status === "connected");

  expect(supervisor.currentClient).toBeInstanceOf(LinkPTTClient);
  expect(states).toEqual(["connecting", "connected"]);

  await supervisor.stop();
  await running;

  expect(supervisor.state.status).toBe("stopped");
  expect(supervisor.currentClient).toBeUndefined();
  expect(transport.closed).toBe(true);
});

test("retries a failed connection with exponential backoff and jitter", async () => {
  const scheduler = new FakeTimerScheduler();
  const transport = new FakeControlTransport();
  let factoryCalls = 0;
  const supervisor = new ConnectionSupervisor({
    createClient: () => {
      factoryCalls += 1;
      if (factoryCalls === 1) throw new Error("server unavailable");
      return createClient(transport);
    },
    initialBackoffMs: 100,
    maxBackoffMs: 1_000,
    jitterRatio: 0.2,
    random: () => 0,
    scheduler,
  });

  const running = supervisor.start();
  await waitFor(() => supervisor.state.status === "reconnecting");

  expect(supervisor.state.attempt).toBe(1);
  expect(supervisor.state.retryInMs).toBe(80);
  expect(scheduler.pending).toHaveLength(1);
  expect(scheduler.runNext()).toBe(80);

  await waitFor(() => supervisor.state.status === "connected");
  expect(factoryCalls).toBe(2);

  await supervisor.stop();
  await running;
});

test("creates a fresh client after an unexpected transport close", async () => {
  const scheduler = new FakeTimerScheduler();
  const transports: FakeControlTransport[] = [];
  const supervisor = new ConnectionSupervisor({
    createClient: () => {
      const transport = new FakeControlTransport();
      transports.push(transport);
      return createClient(transport);
    },
    initialBackoffMs: 25,
    maxBackoffMs: 100,
    jitterRatio: 0,
    scheduler,
  });

  const running = supervisor.start();
  await waitFor(() => supervisor.state.status === "connected");
  const firstClient = supervisor.currentClient;

  transports[0].emitClose({ code: 1006, reason: "network lost" });
  await waitFor(() => supervisor.state.status === "reconnecting");

  expect(supervisor.currentClient).toBeUndefined();
  expect(supervisor.state.lastError).toBeInstanceOf(Error);
  scheduler.runNext();

  await waitFor(() => supervisor.state.status === "connected");
  expect(transports).toHaveLength(2);
  expect(supervisor.currentClient).not.toBe(firstClient);

  await supervisor.stop();
  await running;
});

test("cancels a pending retry when stopped", async () => {
  const scheduler = new FakeTimerScheduler();
  const supervisor = new ConnectionSupervisor({
    createClient: () => {
      throw new Error("offline");
    },
    scheduler,
    initialBackoffMs: 500,
    maxBackoffMs: 500,
    jitterRatio: 0,
  });

  const running = supervisor.start();
  await waitFor(() => supervisor.state.status === "reconnecting");
  expect(scheduler.pending).toHaveLength(1);

  await supervisor.stop();
  await running;

  expect(supervisor.state.status).toBe("stopped");
  expect(scheduler.pending).toHaveLength(0);
});

test("does not restart after being stopped and validates options", async () => {
  const stopped = new ConnectionSupervisor({
    createClient: () => createClient(new FakeControlTransport()),
  });
  await stopped.stop();
  await expect(stopped.start()).rejects.toBeInstanceOf(
    SupervisorAlreadyStoppedError,
  );

  expect(
    () =>
      new ConnectionSupervisor({
        createClient: () => createClient(new FakeControlTransport()),
        jitterRatio: 1,
      }),
  ).toThrow(InvalidSupervisorOptionsError);
});

test("resets the backoff after a stable connection", async () => {
  const scheduler = new FakeTimerScheduler();
  const transports: FakeControlTransport[] = [];
  let factoryCalls = 0;
  let now = 0;
  const supervisor = new ConnectionSupervisor({
    createClient: () => {
      factoryCalls += 1;
      if (factoryCalls === 1) throw new Error("initial failure");
      const transport = new FakeControlTransport();
      transports.push(transport);
      return createClient(transport);
    },
    initialBackoffMs: 100,
    maxBackoffMs: 1_000,
    backoffMultiplier: 2,
    jitterRatio: 0,
    stableConnectionMs: 30_000,
    now: () => now,
    scheduler,
  });

  const running = supervisor.start();
  await waitFor(() => supervisor.state.status === "reconnecting");
  expect(supervisor.state.attempt).toBe(1);
  scheduler.runNext();

  await waitFor(() => supervisor.state.status === "connected");
  now = 30_001;
  transports[0].emitClose({ reason: "connection dropped after being stable" });

  await waitFor(() => supervisor.state.status === "reconnecting");
  expect(supervisor.state.attempt).toBe(1);
  expect(supervisor.state.retryInMs).toBe(100);

  await supervisor.stop();
  await running;
});
