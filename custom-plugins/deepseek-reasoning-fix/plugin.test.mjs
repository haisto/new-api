import assert from "node:assert/strict";
import test from "node:test";

import { ingress, meta, outbound } from "./plugin.js";

const tools = [{ type: "function", function: { name: "lookup" } }];

function toolCall(id = "call_1") {
  return { id, type: "function", function: { name: "lookup", arguments: "{}" } };
}

function assistant(overrides = {}) {
  return { role: "assistant", content: "", tool_calls: [toolCall()], ...overrides };
}

function context(overrides = {}) {
  const { config, ...rest } = overrides;
  return {
    stage: "ingress",
    format: "openai",
    model: "client-alias",
    upstreamModel: "upstream-alias",
    config: { placeholder: " ", ...config },
    ...rest,
  };
}

function request(messages, overrides = {}) {
  return {
    body: { model: "client-alias", tools, messages, ...overrides },
    media: [],
  };
}

test("meta declares an optional request plugin without model filtering", () => {
  assert.equal(meta.apiVersion, 1);
  assert.equal(meta.key, "deepseek-reasoning-fix");
  assert.equal(meta.website, "https://haisto.cn/");
  assert.deepEqual(meta.name, { en: "Reasoning content fix", zh: "推理内容补全" });
  assert.deepEqual(meta.author, { name: "Haisto" });
  assert.equal(meta.optional, true);
  assert.equal(meta.configSchema.properties.placeholder.default, " ");
  assert.deepEqual(Object.keys(meta.configSchema.properties), ["placeholder"]);
});

test("returns continue for requests outside the plugin scope", async (t) => {
  const missing = [assistant()];
  const cases = [
    ["non-openai format", context({ format: "openai_responses" }), request(missing)],
    ["thinking disabled", context(), request(missing, { thinking: { type: "disabled" } })],
    ["reasoning_effort none", context(), request(missing, { reasoning_effort: "none" })],
    ["reasoning.effort none", context(), request(missing, { reasoning: { effort: "none" } })],
    ["non-array messages", context(), { body: { tools, messages: "none" }, media: [] }],
    ["assistant without tool calls", context(), request([{ role: "assistant", content: "hello" }])],
    ["assistant with empty tool_calls", context(), request([assistant({ tool_calls: [] })])],
    ["assistant with empty function_call", context(), request([{ role: "assistant", function_call: {} }])],
    ["assistant with existing reasoning", context(), request([assistant({ reasoning_content: "done" })])],
  ];
  for (const [name, ctx, req] of cases) {
    await t.test(name, () => {
      assert.deepEqual(ingress(ctx, req), { action: "continue" });
    });
  }
});

test("fills only assistant tool-call messages and preserves existing reasoning", () => {
  const messages = [
    assistant({
      provider_specific_fields: { reasoning_content: "provider reasoning" },
      reasoning: "message reasoning",
    }),
    assistant({ reasoning: "fallback reasoning", reasoning_content: "" }),
    assistant({ reasoning_content: null }),
    assistant({ reasoning_content: "already present" }),
    { role: "user", content: "hello" },
    { role: "assistant", content: "normal assistant reply" },
    {
      role: "assistant",
      content: "",
      function_call: { name: "legacy_lookup", arguments: "{}" },
    },
    assistant({ tool_calls: [] }),
  ];

  const result = ingress(context(), request(messages));

  assert.equal(result.action, "continue");
  assert.deepEqual(result.effects, [
    {
      type: "json.patch",
      ops: [
        {
          op: "copy",
          from: "/messages/0/provider_specific_fields/reasoning_content",
          path: "/messages/0/reasoning_content",
        },
        {
          op: "copy",
          from: "/messages/1/reasoning",
          path: "/messages/1/reasoning_content",
        },
        { op: "add", path: "/messages/2/reasoning_content", value: " " },
        { op: "add", path: "/messages/6/reasoning_content", value: " " },
      ],
    },
  ]);
  assert.deepEqual(result.findings, [{ rule: "deepseek.reasoning_content_filled", category: "reasoning_content", count: 4 }]);
});

function applyPatch(body, ops) {
  const patched = JSON.parse(JSON.stringify(body));
  for (const op of ops) {
    const path = op.path.split("/").slice(1);
    let parent = patched;
    for (let index = 0; index < path.length - 1; index++) parent = parent[path[index]];
    const key = path[path.length - 1];
    if (op.op === "add") {
      parent[key] = op.value;
    } else if (op.op === "copy") {
      let source = patched;
      for (const part of op.from.split("/").slice(1)) source = source[part];
      parent[key] = source;
    } else {
      assert.fail("unexpected op " + op.op);
    }
  }
  return patched;
}

test("the returned patch actually fills reasoning_content", () => {
  const messages = [
    assistant({ provider_specific_fields: { reasoning_content: "provider reasoning" } }),
    assistant({ reasoning: "fallback reasoning" }),
    assistant(),
    assistant({ reasoning_content: "existing" }),
    { role: "assistant", content: "plain" },
  ];
  const req = request(messages);
  const result = ingress(context(), req);
  const patched = applyPatch(req.body, result.effects[0].ops);
  assert.equal(patched.messages[0].reasoning_content, "provider reasoning");
  assert.equal(patched.messages[1].reasoning_content, "fallback reasoning");
  assert.equal(patched.messages[2].reasoning_content, " ");
  assert.equal(patched.messages[3].reasoning_content, "existing");
  assert.equal(patched.messages[4].reasoning_content, undefined);
  assert.equal(patched.messages.length, messages.length);
});

test("does not depend on the model name", () => {
  for (const model of ["deepseek-reasoner", "gpt-4o", "claude-sonnet", "custom-alias", undefined]) {
    const req = request([assistant()], { model });
    if (model === undefined) delete req.body.model;
    const result = ingress(context({ model, upstreamModel: "anything" }), req);
    assert.deepEqual(result.effects[0].ops, [
      { op: "add", path: "/messages/0/reasoning_content", value: " " },
    ]);
  }
});

test("uses the configured placeholder", () => {
  const placeholder = "reasoning unavailable";
  const result = ingress(
    context({ config: { placeholder } }),
    request([assistant()]),
  );
  assert.deepEqual(result.effects[0].ops, [
    { op: "add", path: "/messages/0/reasoning_content", value: placeholder },
  ]);
});

test("outbound uses the same rules as ingress", () => {
  const messages = [
    assistant({ reasoning: "existing reasoning" }),
    assistant({ content: "" }),
    { role: "assistant", content: "plain reply" },
  ];
  const expected = ingress(context(), request(messages));
  const actual = outbound(context({ stage: "outbound" }), request(messages));
  assert.deepEqual(actual, expected);
});

test("caps the number of modified messages at 512", () => {
  const messages = Array.from({ length: 520 }, (_, index) =>
    assistant({ tool_calls: [toolCall("call_" + index)] }),
  );
  const result = ingress(context(), request(messages));
  const ops = result.effects[0].ops;
  assert.equal(ops.length, 512);
  assert.equal(ops[0].path, "/messages/0/reasoning_content");
  assert.equal(ops[511].path, "/messages/511/reasoning_content");
  assert.deepEqual(result.findings, [{ rule: "deepseek.reasoning_content_filled", category: "reasoning_content", count: 512 }]);
});

test("keeps patch effects small for large conversations", () => {
  const content = "x".repeat(50000);
  const messages = Array.from({ length: 12 }, (_, index) =>
    assistant({
      content,
      tool_calls: [toolCall("call_" + index)],
      ...(index % 2 === 0 ? { reasoning: "kept reasoning" } : {}),
    }),
  );
  const req = request(messages);
  req.body.system = "s".repeat(200000);

  const result = ingress(context(), req);
  const ops = result.effects[0].ops;
  assert.equal(ops.length, 12);
  assert.ok(ops.every((op) => op.op === "copy" || op.op === "add"));
  assert.ok(ops.every((op) => op.op !== "replace" && op.path !== "/messages"));
  assert.ok(JSON.stringify(result.effects).length < 4096);
});