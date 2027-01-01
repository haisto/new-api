export const meta = {
  apiVersion: 1,
  key: "deepseek-reasoning-fix",
  name: { en: "Reasoning content fix", zh: "推理内容补全" },
  description: {
    en: "Fills missing reasoning_content on assistant tool-call messages so thinking mode with tools stops returning 400",
    zh: "为助手工具调用消息补全缺失的 reasoning_content，避免思考模式携带工具时返回 400",
  },
  version: "1.0.2",
  author: { name: "Haisto" },
  website: "https://haisto.cn/",
  optional: true,
  configSchema: {
    type: "object",
    properties: {
      placeholder: {
        type: "string",
        title: { en: "Placeholder reasoning", zh: "占位推理内容" },
        description: {
          en: "Reasoning text written to a tool-call assistant message that has none. A single space is the smallest value DeepSeek accepts",
          zh: "写入缺失推理内容的助手工具调用消息的文本，单个空格是 DeepSeek 接受的最小值",
        },
        default: " ",
        minLength: 1,
        maxLength: 4096,
      },
    },
  },
};

// 单次请求最多 512 条 json.patch 操作。
const MAX_PATCH_OPS = 512;

// 判断是否普通对象（排除 null 与数组）。
function isObject(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

// 空串、null 和缺失都算没有推理内容。
function filled(value) {
  return typeof value === "string" && value.length > 0;
}

// 客户端显式关闭思考时不需要补 reasoning_content。
function thinkingDisabled(body) {
  const thinking = body.thinking;
  if (isObject(thinking) && thinking.type === "disabled") return true;
  if (body.reasoning_effort === "none") return true;
  const reasoning = body.reasoning;
  if (isObject(reasoning) && reasoning.effort === "none") return true;
  return false;
}

// 只有参与工具调用的助手消息才需要补回 reasoning_content。
function hasToolCalls(message) {
  if (Array.isArray(message.tool_calls) && message.tool_calls.length > 0) return true;
  return (
    isObject(message.function_call) &&
    (filled(message.function_call.name) || filled(message.function_call.arguments))
  );
}

// 为每个缺少 reasoning_content 的助手工具调用消息生成一条操作。
// 同一路径的 add 或 copy 在 RFC 6902 里等价于覆盖，所以空串与 null 也会被替换。
// 始终使用逐条 copy/add，避免 replace /messages 在上下文很大时序列化整包消息。
function buildPatch(body, placeholder) {
  const messages = body.messages;
  if (!Array.isArray(messages)) return null;
  const ops = [];
  for (let i = 0; i < messages.length && ops.length < MAX_PATCH_OPS; i++) {
    const message = messages[i];
    if (!isObject(message) || message.role !== "assistant" || filled(message.reasoning_content)) continue;
    if (!hasToolCalls(message)) continue;
    const provider = message.provider_specific_fields;
    if (isObject(provider) && filled(provider.reasoning_content)) {
      ops.push({
        op: "copy",
        from: "/messages/" + i + "/provider_specific_fields/reasoning_content",
        path: "/messages/" + i + "/reasoning_content",
      });
    } else if (filled(message.reasoning)) {
      ops.push({
        op: "copy",
        from: "/messages/" + i + "/reasoning",
        path: "/messages/" + i + "/reasoning_content",
      });
    } else {
      ops.push({
        op: "add",
        path: "/messages/" + i + "/reasoning_content",
        value: placeholder,
      });
    }
  }
  if (ops.length === 0) return null;
  return { ops: ops, count: ops.length };
}

// 读取实例配置；配置缺失时退回默认值。
function configString(ctx, name, fallback) {
  const config = isObject(ctx.config) ? ctx.config : {};
  return typeof config[name] === "string" ? config[name] : fallback;
}

// 只处理上游为 Chat Completions、思考模式未关闭且存在待补全工具调用消息的请求。
function prepare(ctx, req) {
  if (ctx.format !== "openai") return null;
  const body = req.body;
  if (!isObject(body)) return null;
  if (thinkingDisabled(body)) return null;
  return buildPatch(body, configString(ctx, "placeholder", " "));
}

function result(ctx, req) {
  const patch = prepare(ctx, req);
  if (!patch) return { action: "continue" };
  return {
    action: "continue",
    effects: [{ type: "json.patch", ops: patch.ops }],
    findings: [{ rule: "deepseek.reasoning_content_filled", category: "reasoning_content", count: patch.count }],
  };
}

// 客户端直接发 Chat Completions 时在入口补全，直通渠道也能生效。
export function ingress(ctx, req) {
  return result(ctx, req);
}

// 协议转换后的上游请求再补一次，覆盖 Claude / Responses 等客户端。
// 已补全的请求不会重复改写。
export function outbound(ctx, req) {
  return result(ctx, req);
}