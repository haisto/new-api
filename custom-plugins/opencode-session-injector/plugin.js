// OpenCode Session Injector — New API request-processing plugin (apiVersion 1)
//
// Purpose: inject x-opencode-session before the request is sent upstream, so
// opencode-go schedules one conversation onto the same GPU and reuses its
// prompt cache, while keeping every conversation on a distinct ID to avoid
// shared-session risk control.
//
// Session ID source priority:
//   1. x-opencode-session queued by an earlier instance -> pass through
//   2. x-conversation-id queued by an earlier instance  -> reuse it
//   3. attachments\<24 hex> in body (Trae)     -> native Trae session ID
//   4. first <user_input> text in body         -> stable UUID v4 hash
//   5. otherwise -> hash of the first user message text
//
// The host never shows a hook the client's own request headers: req.headers
// holds only what earlier instances queued with header.patch. So a client that
// sends x-opencode-session or x-conversation-id itself is not handled here. It
// is handled by the channel's header override: "*": true forwards the client's
// headers after this plugin's, so the client's own value wins.
//
// header.patch runs in the outbound stage only, and that stage does not run
// when "pass request body" is on (channel or global setting): New API forwards
// the body unchanged and the plugin injects nothing. Keep that setting off.
//
// User-Agent is left alone: a hook cannot read the client's UA, so it cannot
// forward the real one. The channel's header override ("*": true) does that.
//
// Install: Plugin Manager -> Upload -> paste this file -> enable ->
// Request Processing -> add instance and bind it to the channel.
//
// Request-processing plugin: exporting outbound marks this as a transform
// plugin. scope is optional; omitting it means no model/channel restriction.
// "Skip/reject on error" is an instance-level setting, not a meta field.
// Built-in plugin key: opencode-session-injector.

export const meta = {
  apiVersion: 1,
  key: "opencode-session-injector",
  name: { en: "OpenCode Session Injector", zh: "OpenCode 会话注入" },
  version: "1.1.1",
  author: { name: "Haisto" },
  website: "https://github.com/haisto",
  description: {
    en: "opencode-go session affinity and prompt-cache reuse for chat clients",
    zh: "opencode-go 会话保持与提示词缓存复用，兼容多种聊天客户端",
  },
};

const HEX24 = /attachments[\\/]([0-9a-f]{24})/i;
const USER_INPUT = /<user_input>([\s\S]*?)<\/user_input>/;

function stableUuid(hex32) {
  return (
    hex32.slice(0, 8) +
    "-" +
    hex32.slice(8, 12) +
    "-4" +
    hex32.slice(13, 16) +
    "-a" +
    hex32.slice(17, 20) +
    "-" +
    hex32.slice(20, 32)
  );
}

// Pure-JS fallback hash (used when host utils is unavailable), djb2 variant,
// 32 hex chars. Only for session-ID stability, not for security.
function fallbackHash32(str) {
  let h1 = 0x811c9dc5, h2 = 0x01000193;
  for (let i = 0; i < str.length; i++) {
    const c = str.charCodeAt(i);
    h1 = Math.imul(h1 ^ c, 0x01000193) >>> 0;
    h2 = Math.imul(h2 + c + (h2 << 5), 0x85ebca6b) >>> 0;
  }
  return h1.toString(16).padStart(8, "0") + h2.toString(16).padStart(8, "0") +
    (Math.imul(h1 ^ h2, 0xc2b2ae35) >>> 0).toString(16).padStart(8, "0") +
    ((h1 + h2) >>> 0).toString(16).padStart(8, "0");
}

function sha256hex(str) {
  try {
    if (typeof utils !== "undefined" && typeof utils.sha256 === "function") {
      return utils.sha256(str, "hex");
    }
  } catch (_) {}
  return fallbackHash32(str);
}

// Find the Trae attachment hex and the first <user_input> block in one walk.
// Trae hides its session ID inside nested content blocks, so both markers can
// be several levels down. Stop as soon as the higher-priority native ID is
// found, and skip the regexes when a string is too short or lacks the marker.
function findSignals(body) {
  const state = { native: null, firstInput: null };
  function visit(value, depth) {
    if (state.native || depth > 12) return;
    if (typeof value === "string") {
      if (value.length >= 36) {
        const native = HEX24.exec(value);
        if (native) {
          state.native = native[1].toLowerCase();
          return;
        }
      }
      if (!state.firstInput && value.length >= 25 && value.indexOf("<user_input>") !== -1) {
        const input = USER_INPUT.exec(value);
        if (input) state.firstInput = input[1].trim();
      }
      return;
    }
    if (Array.isArray(value)) {
      for (let i = 0; i < value.length; i++) {
        visit(value[i], depth + 1);
        if (state.native) return;
      }
      return;
    }
    if (value && typeof value === "object") {
      const keys = Object.keys(value);
      for (let i = 0; i < keys.length; i++) {
        visit(value[keys[i]], depth + 1);
        if (state.native) return;
      }
    }
  }
  visit(body, 0);
  return state;
}

// Bounded JSON prefix for the no-user-message fallback. It follows
// JSON.stringify's shape only up to limit characters, so a huge body is not
// serialized just to keep the first 2000 characters.
function appendPrefix(state, text) {
  if (state.out.length >= state.limit) return;
  const remaining = state.limit - state.out.length;
  state.out += text.length <= remaining ? text : text.slice(0, remaining);
}

// Write the exact JSON.stringify text prefix of a string, stopping once the
// output reaches the limit instead of serializing a potentially huge string.
function writeJsonStringPrefix(state, value) {
  if (state.out.length >= state.limit) return;
  appendPrefix(state, '"');
  for (let i = 0; i < value.length && state.out.length < state.limit; i++) {
    const code = value.charCodeAt(i);
    if (code === 34) appendPrefix(state, '\\"');
    else if (code === 92) appendPrefix(state, "\\\\");
    else if (code === 8) appendPrefix(state, "\\b");
    else if (code === 9) appendPrefix(state, "\\t");
    else if (code === 10) appendPrefix(state, "\\n");
    else if (code === 12) appendPrefix(state, "\\f");
    else if (code === 13) appendPrefix(state, "\\r");
    else if (code < 32) appendPrefix(state, "\\u" + code.toString(16).padStart(4, "0"));
    else if (code >= 0xd800 && code <= 0xdbff) {
      const next = value.charCodeAt(i + 1);
      if (next >= 0xdc00 && next <= 0xdfff) {
        appendPrefix(state, value.slice(i, i + 2));
        i++;
      } else {
        appendPrefix(state, "\\u" + code.toString(16));
      }
    } else if (code >= 0xdc00 && code <= 0xdfff) {
      appendPrefix(state, "\\u" + code.toString(16));
    } else {
      appendPrefix(state, value[i]);
    }
  }
  appendPrefix(state, '"');
}

function writeJsonPrefix(state, value) {
  if (state.out.length >= state.limit) return;
  if (value === null) {
    appendPrefix(state, "null");
    return;
  }
  const type = typeof value;
  if (type === "string") {
    writeJsonStringPrefix(state, value);
    return;
  }
  if (type === "number") {
    appendPrefix(state, Number.isFinite(value) ? String(value) : "null");
    return;
  }
  if (type === "boolean") {
    appendPrefix(state, String(value));
    return;
  }
  if (type !== "object") return;
  if (Array.isArray(value)) {
    appendPrefix(state, "[");
    for (let i = 0; i < value.length && state.out.length < state.limit; i++) {
      if (i > 0) appendPrefix(state, ",");
      const item = value[i];
      if (item === undefined || typeof item === "function" || typeof item === "symbol") {
        appendPrefix(state, "null");
      } else {
        writeJsonPrefix(state, item);
      }
    }
    appendPrefix(state, "]");
    return;
  }
  appendPrefix(state, "{");
  const keys = Object.keys(value);
  let wrote = false;
  for (let i = 0; i < keys.length && state.out.length < state.limit; i++) {
    const key = keys[i];
    const item = value[key];
    if (item === undefined || typeof item === "function" || typeof item === "symbol") continue;
    if (wrote) appendPrefix(state, ",");
    wrote = true;
    writeJsonStringPrefix(state, key);
    appendPrefix(state, ":");
    writeJsonPrefix(state, item);
  }
  appendPrefix(state, "}");
}

function bodyPrefix(body, limit) {
  const state = { out: "", limit };
  writeJsonPrefix(state, body || {});
  return state.out;
}

function derive(body, ctx) {
  // 1-2. One walk finds both the native Trae ID and the first <user_input>.
  const signals = findSignals(body);
  if (signals.native) return { id: signals.native, src: "BODY hex" };

  // 3. Text of the first user message (or the first <user_input> block).
  let userText = signals.firstInput;
  if (!userText) {
    const source = body && (body.messages || body.input);
    if (Array.isArray(source)) {
      for (let i = 0; i < source.length; i++) {
        const message = source[i];
        if (!message || message.role !== "user") continue;
        let content = message.content;
        if (Array.isArray(content)) {
          let text = "";
          for (let j = 0; j < content.length; j++) {
            const part = content[j];
            if (part && typeof part.text === "string") text += part.text;
          }
          content = text;
        }
        userText = String(content == null ? "" : content).trim();
        break;
      }
    } else if (source != null && typeof source !== "string") {
      // Keep the original behavior for malformed non-string, non-array input.
      throw new TypeError("messages is not iterable");
    }
  }

  const tokenId = ctx.token && ctx.token.id != null ? String(ctx.token.id) : "";
  const seed =
    (userText || bodyPrefix(body, 2000)) +
    "|" + tokenId + "|" + (ctx.model || "");
  return {
    id: stableUuid(sha256hex(seed).slice(0, 32)),
    src: signals.firstInput ? "INPUT hash" : "HASH",
  };
}

// Case-insensitive request-header lookup (header name casing varies by
// client/proxy).
function getHeader(headers, name) {
  if (!headers) return "";
  if (headers[name]) return headers[name];
  const lower = name.toLowerCase();
  for (const k of Object.keys(headers)) {
    if (k.toLowerCase() === lower) return headers[k];
  }
  return "";
}

export function outbound(ctx, req) {
  const headers = req.headers || {};
  const set = {};
  let tag = "";
  let err = "";

  // ---- session ID ----
  // 1. Queued by an earlier instance -> do not rewrite.
  if (getHeader(headers, "x-opencode-session")) {
    tag = "PASS";
  } else {
    // 2. Conversation ID queued by an earlier instance -> reuse directly.
    const conv = getHeader(headers, "x-conversation-id");
    if (conv) {
      set["x-opencode-session"] = conv;
      tag = "HEAD conv";
    } else {
      // 3-5. Derive from the body (Trae hex / user_input hash / fallback).
      try {
        const r = derive(req.body, ctx);
        set["x-opencode-session"] = r.id;
        tag = r.src;
      } catch (e) {
        // Without this the request goes out with no session header and the
        // log gives no clue why.
        tag = "ERR";
        err = e && e.message ? e.message : e;
      }
    }
  }

  // Note: User-Agent is left to the channel's header override. A hook cannot
  // read the client's UA, so it cannot forward the real one.

  try {
    if (typeof console !== "undefined" && console.log && tag) {
      console.log("[opencode-session-injector] " + tag + (err ? " (" + err + ")" : "") +
        " -> " + JSON.stringify(set));
    }
  } catch (_) {}

  if (Object.keys(set).length === 0) {
    return { action: "continue" };
  }
  return {
    action: "continue",
    effects: [{ type: "header.patch", set }],
  };
}
