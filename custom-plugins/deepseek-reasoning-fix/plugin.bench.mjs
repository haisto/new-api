import { performance } from "node:perf_hooks";

import { ingress } from "./plugin.js";

const tools = [{ type: "function", function: { name: "lookup", parameters: {} } }];

function context() {
  return {
    stage: "ingress",
    format: "openai",
    model: "deepseek-reasoner",
    upstreamModel: "deepseek-reasoner",
    config: { placeholder: " " },
  };
}

function makeRequest(messageCount, contentChars, missingCount) {
  let remaining = missingCount;
  const messages = Array.from({ length: messageCount }, (_, index) => {
    const message = {
      role: index % 2 === 0 ? "user" : "assistant",
      content: "x".repeat(contentChars),
    };
    if (message.role === "assistant") {
      message.tool_calls = [{ id: "call_" + index, type: "function", function: { name: "lookup", arguments: "{}" } }];
    }
    if (message.role === "assistant" && remaining > 0) {
      remaining -= 1;
      if (index % 4 === 3) message.reasoning = "existing reasoning";
    } else if (message.role === "assistant") {
      message.reasoning_content = "already present";
    }
    return message;
  });
  return {
    body: {
      model: "deepseek-reasoner",
      tools,
      messages,
    },
    media: [],
  };
}

function median(values) {
  const sorted = values.slice().sort((left, right) => left - right);
  return sorted[Math.floor(sorted.length / 2)];
}

function benchmark(label, messageCount, contentChars, missingCount, iterations) {
  const req = makeRequest(messageCount, contentChars, missingCount);
  const ctx = context();
  for (let index = 0; index < 2; index++) ingress(ctx, req);

  const samples = [];
  let result;
  for (let index = 0; index < iterations; index++) {
    const started = performance.now();
    result = ingress(ctx, req);
    samples.push(performance.now() - started);
  }
  const effectBytes = JSON.stringify(result.effects || []).length;
  const ops = result.effects?.[0]?.ops.length || 0;
  const totalBytes = messageCount * contentChars;
  console.log(
    label.padEnd(34),
    String((totalBytes / 1024 / 1024).toFixed(1) + " MiB").padStart(10),
    String(ops + " ops").padStart(10),
    String(effectBytes + " B").padStart(12),
    (median(samples).toFixed(3) + " ms").padStart(12),
  );
}

console.log("case".padEnd(34), "context".padStart(10), "patch".padStart(10), "effect".padStart(12), "median".padStart(12));
benchmark("small / 2 missing", 6, 100, 2, 200);
benchmark("1 MiB / 12 missing", 40, 26214, 12, 50);
benchmark("10 MiB / 12 missing", 100, 104857, 12, 20);
benchmark("10 MiB / no missing", 100, 104857, 0, 20);
benchmark("40 MiB / 128 missing", 400, 104857, 128, 10);