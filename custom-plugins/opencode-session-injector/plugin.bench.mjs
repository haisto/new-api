import { performance } from "node:perf_hooks";

import { outbound } from "./plugin.js";

function context(overrides = {}) {
  return { stage: "outbound", token: { id: "tok_bench" }, model: "bench-model", ...overrides };
}

function median(values) {
  const sorted = values.slice().sort((left, right) => left - right);
  return sorted[Math.floor(sorted.length / 2)];
}

function benchmark(label, makeRequest, iterations) {
  const req = makeRequest();
  const ctx = context();
  const originalLog = console.log;
  console.log = () => {};
  let result;
  try {
    for (let index = 0; index < 2; index++) outbound(ctx, req);
    const samples = [];
    for (let index = 0; index < iterations; index++) {
      const started = performance.now();
      result = outbound(ctx, req);
      samples.push(performance.now() - started);
    }
    const header = result && result.effects && result.effects[0] && result.effects[0].set
      ? result.effects[0].set["x-opencode-session"]
      : "";
    originalLog(
      label.padEnd(34),
      String((JSON.stringify(req.body || {}).length / 1024 / 1024).toFixed(1) + " MiB").padStart(10),
      String(header ? header.length + " chars" : "none").padStart(12),
      (median(samples).toFixed(3) + " ms").padStart(12),
    );
  } finally {
    console.log = originalLog;
  }
}

function userBody(totalChars, options = {}) {
  const text = "x".repeat(totalChars);
  const body = {
    model: "bench-model",
    stream: true,
    system: options.systemText || "",
    messages: [
      { role: "system", content: text.slice(0, Math.floor(totalChars / 2)) },
      { role: "user", content: text.slice(Math.floor(totalChars / 2)) + (options.userSuffix || "") },
    ],
  };
  if (options.extra) Object.assign(body, options.extra);
  return { body, headers: options.headers || {} };
}

function fallbackBody(totalChars) {
  return {
    body: {
      model: "bench-model",
      system: "s".repeat(totalChars),
      messages: [{ role: "assistant", content: "no user here" }],
    },
    headers: {},
  };
}

function traeBody(totalChars) {
  const hex = "abcdef0123456789abcdef01";
  return {
    body: {
      model: "bench-model",
      system: "s".repeat(totalChars),
      messages: [{ role: "user", content: [{ type: "text", text: "attachments\\" + hex + "/meta" }] }],
    },
    headers: {},
  };
}

function queuedBody(totalChars, headers) {
  return {
    body: { model: "bench-model", system: "s".repeat(totalChars) },
    headers,
  };
}

console.log("case".padEnd(34), "body".padStart(10), "session".padStart(12), "median".padStart(12));
benchmark("small / user message", () => userBody(100), 500);
benchmark("1 MiB / user message", () => userBody(1048576), 30);
benchmark("10 MiB / user message", () => userBody(10485760), 15);
benchmark("10 MiB / fallback prefix", () => fallbackBody(10485760), 15);
benchmark("10 MiB / Trae attachment", () => traeBody(10485760), 15);
benchmark("10 MiB / queued session", () => queuedBody(10485760, { "x-opencode-session": "already-set" }), 200);
benchmark("10 MiB / queued conversation", () => queuedBody(10485760, { "X-Conversation-Id": "conv-existing" }), 200);
