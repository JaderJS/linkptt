import { expect, test } from "bun:test";
import { TypedEventEmitter } from "../src/index.js";

test("supports unsubscribe and once listeners", () => {
  const emitter = new TypedEventEmitter<{ changed: number }>();
  const values: number[] = [];

  const unsubscribe = emitter.on("changed", (value) => values.push(value));
  emitter.once("changed", (value) => values.push(value * 10));

  emitter.emit("changed", 1);
  unsubscribe();
  emitter.emit("changed", 2);

  expect(values).toEqual([1, 10]);
});

test("isolates listener exceptions and reports them to the configured handler", () => {
  const errors: unknown[] = [];
  const emitter = new TypedEventEmitter<{ update: string }>((error) =>
    errors.push(error),
  );
  const values: string[] = [];

  emitter.on("update", () => {
    throw new Error("listener failed");
  });
  emitter.on("update", (value) => values.push(value));
  emitter.emit("update", "ok");

  expect(values).toEqual(["ok"]);
  expect(errors).toHaveLength(1);
});
