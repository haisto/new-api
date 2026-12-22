import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import test from "node:test";

import { meta, outbound } from "./plugin.js";

const UUID_SHAPE = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-a[0-9a-f]{3}-[0-9a-f]{12}$/;
const HEX24 = /^[0-9a-f]{24}$/;

function context(overrides = {}) {
  return { stage: "outbound", token: { id: "tok_1" }, model: "test-model", ...overrides };
}

function request(body, headers = {}) {
  return { body, headers };
}

function run(ctx, req) {
  const logs = [];
  const original = console.log;
  console.log = (...args) => logs.push(args.join(" "));
  try {
    return { result: outbound(ctx, req), logs };
  } finally {
    console.log = original;
  }
}

function sessionOf(ctx, req) {
  const { result, logs } = run(ctx, req);
  assert.equal(result.action, "continue");
  assert.equal(result.effects.length, 1);
  assert.equal(result.effects[0].type, "header.patch");
  assert.deepEqual(Object.keys(result.effects[0].set), ["x-opencode-session"]);
  assert.ok(logs.some((line) => line.startsWith("[opencode-session-injector] ")));
  return result.effects[0].set["x-opencode-session"];
}

function assertUuid(value) {
  assert.match(value, UUID_SHAPE);
}

test("meta declares the built-in plugin identity", () => {
  assert.equal(meta.apiVersion, 1);
  assert.equal(meta.key, "opencode-session-injector");
  assert.deepEqual(meta.name, { en: "OpenCode Session Injector", zh: "OpenCode 会话注入" });
  assert.equal(meta.version, "1.1.1");
  assert.deepEqual(meta.author, { name: "Haisto" });
  assert.equal(meta.website, "https://github.com/haisto");
  assert.equal(typeof meta.description.en, "string");
  assert.equal(typeof meta.description.zh, "string");
});

test("leaves an earlier x-opencode-session untouched", () => {
  const req = request(
    { messages: [{ role: "user", content: "hello" }] },
    { "X-OpenCode-Session": "existing-session", "X-Conversation-Id": "conv" },
  );
  const { result, logs } = run(context(), req);
  assert.deepEqual(result, { action: "continue" });
  assert.ok(logs.some((line) => line.includes("PASS")));
});

test("reuses an earlier queued x-conversation-id", () => {
  const req = request(
    { messages: [{ role: "user", content: "hello" }] },
    { "X-Conversation-Id": "conversation-123" },
  );
  assert.equal(sessionOf(context(), req), "conversation-123");
});

test("uses Trae attachments hex before user text and lowercases it", () => {
  for (const separator of ["/", "\\"]) {
    const hex = "ABCDEF0123456789ABCDEF01";
    const body = {
      messages: [
        { role: "user", content: "<user_input>ignored text</user_input>" },
        { role: "user", content: [{ type: "text", text: "nested attachments" + separator + hex + "/meta" }] },
      ],
    };
    const value = sessionOf(context(), request(body));
    assert.equal(value, hex.toLowerCase());
    assert.match(value, HEX24);
  }
});

test("hashes the first user_input block and trims it", () => {
  const body = (text) => ({ messages: [{ role: "user", content: `prefix <user_input>${text}</user_input> suffix` }] });
  const first = sessionOf(context(), request(body("  hello world  ")));
  const same = sessionOf(context(), request(body("hello world")));
  const different = sessionOf(context(), request(body("other text")));
  assertUuid(first);
  assert.equal(first, same);
  assert.notEqual(first, different);

  const differentToken = sessionOf(context({ token: { id: "tok_2" } }), request(body("hello world")));
  const differentModel = sessionOf(context({ model: "other-model" }), request(body("hello world")));
  assert.notEqual(first, differentToken);
  assert.notEqual(first, differentModel);
});

test("hashes only the first user message text", () => {
  const messages = [
    { role: "system", content: "system" },
    { role: "assistant", content: "assistant" },
    { role: "user", content: [{ type: "text", text: "hello " }, { type: "text", text: "world" }] },
    { role: "user", content: "later user" },
  ];
  const first = sessionOf(context(), request({ messages }));
  const changedLater = sessionOf(context(), request({
    messages: messages.map((message, index) => (index === 3 ? { ...message, content: "different later user" } : message)),
  }));
  const stringContent = sessionOf(context(), request({
    messages: [
      { role: "user", content: "hello world" },
      { role: "user", content: "ignored" },
    ],
  }));
  assertUuid(first);
  assert.equal(first, changedLater);
  assert.equal(first, stringContent);
});

test("falls back to a bounded JSON prefix without user text", () => {
  const base = { model: "test-model", system: "a".repeat(5000), messages: [{ role: "assistant", content: "ok" }] };
  const lateChange = { model: "test-model", system: "a".repeat(4999) + "b", messages: [{ role: "assistant", content: "ok" }] };
  const earlyChange = { model: "test-model", system: "b" + "a".repeat(4999), messages: [{ role: "assistant", content: "ok" }] };

  const first = sessionOf(context(), request(base));
  const repeat = sessionOf(context(), request(base));
  const late = sessionOf(context(), request(lateChange));
  const early = sessionOf(context(), request(earlyChange));
  assertUuid(first);
  assert.equal(first, repeat);
  assert.equal(first, late);
  assert.notEqual(first, early);
});

test("handles missing body and malformed messages without throwing", () => {
  const missingBody = sessionOf(context(), request(undefined));
  assertUuid(missingBody);

  const malformed = run(context(), request({ messages: {} }));
  assert.deepEqual(malformed.result, { action: "continue" });
  assert.ok(malformed.logs.some((line) => line.includes("ERR")));

  const stringInput = sessionOf(context(), request({ input: "hello" }));
  assertUuid(stringInput);
});

test("uses host utils.sha256 and falls back when it throws", () => {
  const hadUtils = Object.prototype.hasOwnProperty.call(globalThis, "utils");
  const previousUtils = globalThis.utils;
  try {
    globalThis.utils = {
      sha256(value) {
        return createHash("sha256").update(value).digest("hex");
      },
    };
    const hostFirst = sessionOf(context(), request({ messages: [{ role: "user", content: "host hash" }] }));
    const hostRepeat = sessionOf(context(), request({ messages: [{ role: "user", content: "host hash" }] }));
    assertUuid(hostFirst);
    assert.equal(hostFirst, hostRepeat);

    globalThis.utils = {
      sha256() {
        throw new Error("host hash unavailable");
      },
    };
    const fallback = sessionOf(context(), request({ messages: [{ role: "user", content: "host hash" }] }));
    assertUuid(fallback);
  } finally {
    if (hadUtils) globalThis.utils = previousUtils;
    else delete globalThis.utils;
  }
});
