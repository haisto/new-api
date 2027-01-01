const CATEGORIES = ["email", "phone", "id_card", "bank_card", "api_key", "ipv4"];
// IPv4 is off by default: version numbers and sample addresses look the same.
const DEFAULT_CATEGORIES = ["email", "phone", "id_card", "bank_card", "api_key"];

export const meta = {
  apiVersion: 1,
  key: "request-redact",
  name: { en: "Request redaction", zh: "请求脱敏" },
  description: {
    en: "Replaces personal information and keys in request text before it is sent",
    zh: "发送前替换请求文本中的个人信息和密钥",
  },
  version: "1.0.0",
  author: { name: "QuantumNous" },
  configSchema: {
    type: "object",
    properties: {
      categories: {
        type: "array",
        title: { en: "Built-in types", zh: "内置类型" },
        description: { en: "Types of information to replace", zh: "要替换的信息类型" },
        default: DEFAULT_CATEGORIES,
        uniqueItems: true,
        items: {
          type: "string",
          title: { en: "Type", zh: "类型" },
          description: { en: "Type of information", zh: "信息类型" },
          enum: CATEGORIES,
          enumTitles: [
            { en: "Email addresses", zh: "邮箱地址" },
            { en: "Phone numbers", zh: "电话号码" },
            { en: "ID card numbers", zh: "身份证号" },
            { en: "Bank card numbers", zh: "银行卡号" },
            { en: "API keys and tokens", zh: "API 密钥和令牌" },
            { en: "IPv4 addresses", zh: "IPv4 地址" },
          ],
        },
      },
      rules: {
        type: "array",
        title: { en: "Custom rules", zh: "自定义规则" },
        description: { en: "Regular expressions applied after the built-in types", zh: "在内置类型之后应用的正则表达式" },
        default: [],
        maxItems: 50,
        items: {
          type: "object",
          title: { en: "Rule", zh: "规则" },
          description: { en: "Text to replace", zh: "要替换的文本" },
          required: ["pattern"],
          properties: {
            pattern: {
              type: "string",
              format: "regex",
              title: { en: "Regular expression", zh: "正则表达式" },
              description: { en: "Text that matches is replaced", zh: "匹配到的文本会被替换" },
              minLength: 1,
              maxLength: 1024,
              examples: ["EMP-\\d{6}"],
            },
            replacement: {
              type: "string",
              title: { en: "Replacement text", zh: "替换文本" },
              description: { en: "Leave empty to use the default replacement text", zh: "留空时使用默认替换文本" },
              maxLength: 64,
              examples: ["[EMPLOYEE_ID]"],
            },
            id: {
              type: "string",
              title: { en: "Rule ID", zh: "规则 ID" },
              description: {
                en: "Recorded in logs when the rule matches; leave empty to number rules in order",
                zh: "命中时记录在日志中，留空时按顺序编号",
              },
              maxLength: 64,
              examples: ["employee-id"],
            },
          },
        },
      },
      replacement: {
        type: "string",
        title: { en: "Default replacement text", zh: "默认替换文本" },
        description: { en: "Text that replaces each match", zh: "替换每处匹配的文本" },
        default: "[REDACTED]",
        minLength: 1,
        maxLength: 64,
      },
      finalCheck: {
        type: "string",
        title: { en: "Check before sending", zh: "发送前检查" },
        description: {
          en: "Action when the request to be sent still contains such information",
          zh: "即将发送的请求仍含此类信息时的处理方式",
        },
        enum: ["reject", "off"],
        enumTitles: [
          { en: "Reject the request", zh: "拒绝请求" },
          { en: "Off", zh: "关闭" },
        ],
        default: "reject",
      },
      replies: {
        type: "boolean",
        title: { en: "Mask replies", zh: "遮盖回复" },
        description: {
          en: "Also mask these types and rules in model replies",
          zh: "同时遮盖模型回复中的这些类型和规则",
        },
        default: false,
      },
    },
  },
  samples: [
    {
      name: { en: "Email and phone number", zh: "邮箱和电话号码" },
      lang: "en",
      format: "openai",
      body: {
        model: "gpt-4o-mini",
        messages: [
          {
            role: "user",
            content: "Write a short note to jane.doe@example.com saying she can reach me at +14155550123 after 5 pm.",
          },
        ],
      },
      reply: "Hi Jane (jane.doe@example.com), feel free to call me at +14155550123 any time after 5 pm.",
    },
    {
      name: { en: "Email and phone number", zh: "邮箱和电话号码" },
      lang: "zh",
      format: "openai",
      body: {
        model: "gpt-4o-mini",
        messages: [{ role: "user", content: "帮我给 zhang.wei@example.cn 写一条消息，告诉他下午五点后可以打 13812345678 找我。" }],
      },
      reply: "张伟你好（zhang.wei@example.cn），下午五点后可以拨打 13812345678 联系我。",
    },
  ],
};

const ID_CARD_WEIGHTS = [7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2];
const ID_CARD_CHECK_CODES = "10X98765432";

// Mainland resident ID: area, birth date, sequence and the check code of
// GB 11643-1999.
function validIdCard(value) {
  const y0 = value.charCodeAt(6);
  const y1 = value.charCodeAt(7);
  if (!((y0 === 49 && (y1 === 56 || y1 === 57)) || (y0 === 50 && y1 === 48))) return false;
  const month = (value.charCodeAt(10) - 48) * 10 + value.charCodeAt(11) - 48;
  if (month < 1 || month > 12) return false;
  const day = (value.charCodeAt(12) - 48) * 10 + value.charCodeAt(13) - 48;
  if (day < 1 || day > 31) return false;
  let sum = 0;
  for (let i = 0; i < 17; i++) {
    const digit = value.charCodeAt(i) - 48;
    if (digit < 0 || digit > 9) return false;
    sum += digit * ID_CARD_WEIGHTS[i];
  }
  let last = value.charCodeAt(17);
  if (last >= 97 && last <= 122) last -= 32;
  return ID_CARD_CHECK_CODES.charCodeAt(sum % 11) === last;
}

function passesLuhn(value) {
  let sum = 0;
  let count = 0;
  for (let i = value.length - 1; i >= 0; i--) {
    const code = value.charCodeAt(i);
    if (code === 32 || code === 45) continue;
    const digit = code - 48;
    if (digit < 0 || digit > 9) return false;
    if ((count & 1) === 1) {
      const doubled = digit * 2;
      sum += doubled > 9 ? doubled - 9 : doubled;
    } else {
      sum += digit;
    }
    count++;
  }
  return sum % 10 === 0;
}

// Real keys are random and carry digits; this keeps out prose such as a long
// hyphenated name after "sk-".
function looksRandom(value) {
  let hasDigit = false;
  let hasLetter = false;
  for (let i = 0; i < value.length; i++) {
    const code = value.charCodeAt(i);
    if (code >= 48 && code <= 57) hasDigit = true;
    else if ((code >= 65 && code <= 90) || (code >= 97 && code <= 122)) hasLetter = true;
    if (hasDigit && hasLetter) return true;
  }
  return false;
}

// Asset names such as icon@2x.png have the shape of an address.
function isNotFileName(value) {
  let dot = -1;
  for (let i = value.length - 1; i >= 0; i--) {
    if (value.charCodeAt(i) === 46) {
      dot = i;
      break;
    }
  }
  if (dot < 0) return true;
  const length = value.length - dot - 1;
  if (length === 3) {
    const a = value.charCodeAt(dot + 1) | 32;
    const b = value.charCodeAt(dot + 2) | 32;
    const c = value.charCodeAt(dot + 3) | 32;
    return !((a === 112 && b === 110 && c === 103) ||
      (a === 106 && b === 112 && c === 103) ||
      (a === 103 && b === 105 && c === 102) ||
      (a === 115 && b === 118 && c === 103));
  }
  if (length === 4) {
    const a = value.charCodeAt(dot + 1) | 32;
    const b = value.charCodeAt(dot + 2) | 32;
    const c = value.charCodeAt(dot + 3) | 32;
    const d = value.charCodeAt(dot + 4) | 32;
    return !((a === 106 && b === 112 && c === 101 && d === 103) ||
      (a === 119 && b === 101 && c === 98 && d === 112));
  }
  return true;
}


// Email validation for the loose token matcher: local part length, domain
// labels and the final alphabetic TLD, and still reject asset names such as
// icon@2x.png.
function validEmail(value) {
  const at = value.indexOf("@");
  if (at < 1 || at > 64) return false;
  if (!isNotFileName(value)) return false;
  let labelStart = at + 1;
  let labels = 0;
  let dot = value.indexOf(".", labelStart);
  if (dot === -1) return false;
  while (dot !== -1) {
    const length = dot - labelStart;
    if (length < 1 || length > 63) return false;
    for (let i = labelStart; i < dot; i++) {
      const code = value.charCodeAt(i);
      if (!((code >= 48 && code <= 57) || (code >= 65 && code <= 90) || (code >= 97 && code <= 122) || code === 45)) return false;
    }
    labels++;
    if (labels > 9) return false;
    labelStart = dot + 1;
    dot = value.indexOf(".", labelStart);
  }
  const tldLength = value.length - labelStart;
  if (tldLength < 2 || tldLength > 24) return false;
  for (let i = labelStart; i < value.length; i++) {
    const code = value.charCodeAt(i);
    if (!((code >= 65 && code <= 90) || (code >= 97 && code <= 122))) return false;
  }
  return true;
}

// Loopback and unspecified addresses identify no one.
function isRoutableAddress(value) {
  if (value.charCodeAt(0) === 48 && value.charCodeAt(1) === 46) return false;
  if (value.charCodeAt(0) === 49 && value.charCodeAt(1) === 50 && value.charCodeAt(2) === 55 && value.charCodeAt(3) === 46) return false;
  return true;
}

const DIGIT_RE = /[0-9]/;
// An 18-character ID card always carries 17 consecutive digits.
const ID_DIGITS_RE = /[0-9]{17}/;

// Conservative shapes: each one needs a boundary on both sides, and numbers
// pass their check digit before anything is replaced. Order matters: an
// email such as 13812345678@qq.com is replaced whole before the phone rule
// runs.
const BUILT_IN_RULES = {
  api_key: {
    regex:
      /\b(?:sk-[A-Za-z0-9_-]{20,}|AKIA[0-9A-Z]{16}|AIza[0-9A-Za-z_-]{35}|gh[opsur]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{22,}|xox[abposr]-[A-Za-z0-9-]{10,})(?![A-Za-z0-9_-])|\b([Bb]earer[ \t]+)[A-Za-z0-9._~+/-]{20,}=*/g,
    valid: looksRandom,
    keepPrefix: true,
  },
  email: {
    hint: "at",
    regex: /\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\b/g,
    valid: validEmail,
  },
  id_card: {
    hint: "digit17",
    regex: /\b[1-8]\d{16}[\dXx]\b/g,
    valid: validIdCard,
  },
  // Payment cards start with 2-6, which also keeps out millisecond timestamps.
  // Plain and grouped cards are separate scans: an alternation makes Goja's
  // backtracking engine retry both branches at every digit.
  bank_card: {
    hint: "digit",
    regexes: [
      /\b[2-6]\d{12,18}\b/g,
      /\b[2-6]\d{3}(?:[ -]\d{4}){3}(?:[ -]\d{1,3})?\b/g,
    ],
    valid: passesLuhn,
  },
  // Mainland mobile numbers, optionally grouped 3-4-4, and E.164 numbers
  // with their leading plus.
  phone: {
    hint: "digit",
    regexes: [
      /(?<![A-Za-z0-9_+])\+[1-9]\d{7,14}\b/g,
      /\b1[3-9]\d(?:[ -]?\d{4}){2}\b/g,
    ],
  },
  ipv4: {
    hint: "dotdigit",
    regex: /(?<![A-Za-z0-9_.])(?:(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)\.){3}(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(?![A-Za-z0-9_]|\.\d)/g,
    valid: isRoutableAddress,
  },
};
const BUILT_IN_ORDER = ["api_key", "email", "id_card", "bank_card", "phone", "ipv4"];

const TEXT_PART_TYPES = ["text", "input_text", "output_text"];
const MEDIA_PLACEHOLDER = /^\[media:\d+\]$/;

function isObject(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function pushText(fields, path, value) {
  if (typeof value === "string" && value !== "" && !MEDIA_PLACEHOLDER.test(value)) {
    fields.push({ path: path, text: value });
  }
}

// Message content: a string, or parts in the OpenAI, Responses, Claude or
// Gemini shape. Claude tool results nest their own content, and a Claude
// document may carry its text in the body.
function collectContent(fields, path, content) {
  if (typeof content === "string") {
    pushText(fields, path, content);
    return;
  }
  if (!Array.isArray(content)) return;
  for (let i = 0; i < content.length; i++) {
    const part = content[i];
    const partPath = path + "/" + i;
    if (typeof part === "string") {
      pushText(fields, partPath, part);
      continue;
    }
    if (!isObject(part) || part.thought === true) continue;
    if (typeof part.text === "string" && (part.type === undefined || TEXT_PART_TYPES.includes(part.type))) {
      pushText(fields, partPath + "/text", part.text);
    } else if (part.type === "tool_result") {
      collectContent(fields, partPath + "/content", part.content);
    } else if (part.type === "document" && isObject(part.source)) {
      if (part.source.type === "text") pushText(fields, partPath + "/source/data", part.source.data);
      else if (part.source.type === "content") collectContent(fields, partPath + "/source/content", part.source.content);
    }
  }
}

// Task text fields beside prompt: negative prompts, and song lyrics and
// descriptions.
const TASK_TEXT_KEYS = ["negative_prompt", "negativePrompt", "lyrics", "gpt_description_prompt"];

// The user-visible text of a request in any of the four formats, with the
// JSON Pointer of each string: chat messages, Claude system, Responses
// instructions and input, Gemini contents and system instruction, and the
// prompt of image and completion requests. Task submissions add their
// prompts: at the top level, under input or parameters, in instances and in
// content parts.
function collectTexts(body) {
  const fields = [];
  if (!isObject(body)) return fields;
  if (Array.isArray(body.messages)) {
    for (let i = 0; i < body.messages.length; i++) {
      const message = body.messages[i];
      if (isObject(message)) collectContent(fields, "/messages/" + i + "/content", message.content);
    }
  }
  collectContent(fields, "/system", body.system);
  pushText(fields, "/instructions", body.instructions);
  collectContent(fields, "/prompt", body.prompt);
  if (typeof body.input === "string") pushText(fields, "/input", body.input);
  else if (Array.isArray(body.input)) {
    for (let i = 0; i < body.input.length; i++) {
      const item = body.input[i];
      const itemPath = "/input/" + i;
      if (typeof item === "string") {
        pushText(fields, itemPath, item);
        continue;
      }
      if (!isObject(item)) continue;
      if (item.content !== undefined) collectContent(fields, itemPath + "/content", item.content);
      else if (item.type === "function_call_output") collectContent(fields, itemPath + "/output", item.output);
      else if (TEXT_PART_TYPES.includes(item.type)) pushText(fields, itemPath + "/text", item.text);
    }
  }
  if (Array.isArray(body.contents)) {
    for (let i = 0; i < body.contents.length; i++) {
      const content = body.contents[i];
      if (isObject(content)) collectContent(fields, "/contents/" + i + "/parts", content.parts);
    }
  }
  for (const key of ["systemInstruction", "system_instruction"]) {
    if (isObject(body[key])) collectContent(fields, "/" + key + "/parts", body[key].parts);
  }
  for (const key of TASK_TEXT_KEYS) collectContent(fields, "/" + key, body[key]);
  if (isObject(body.input)) {
    collectContent(fields, "/input/prompt", body.input.prompt);
    pushText(fields, "/input/negative_prompt", body.input.negative_prompt);
    if (Array.isArray(body.input.messages)) {
      for (let i = 0; i < body.input.messages.length; i++) {
        const message = body.input.messages[i];
        if (isObject(message)) collectContent(fields, "/input/messages/" + i + "/content", message.content);
      }
    }
  }
  if (isObject(body.parameters)) pushText(fields, "/parameters/negative_prompt", body.parameters.negative_prompt);
  if (Array.isArray(body.instances)) {
    for (let i = 0; i < body.instances.length; i++) {
      if (isObject(body.instances[i])) pushText(fields, "/instances/" + i + "/prompt", body.instances[i].prompt);
    }
  }
  if (Array.isArray(body.content)) collectContent(fields, "/content", body.content);
  return fields;
}

// Built-in types in their fixed order, then the custom rules. A custom rule
// without an id is named by its position in the list: rule-1, rule-2. Go-style
// patterns often start with (?i); JavaScript takes it as a flag.
function activeRules(config) {
  const defaultReplacement = config.replacement || "[REDACTED]";
  const categories = config.categories || DEFAULT_CATEGORIES;
  const rules = [];
  for (const category of BUILT_IN_ORDER) {
    if (!categories.includes(category)) continue;
    const builtIn = BUILT_IN_RULES[category];
    rules.push({
      id: category,
      category: category,
      hint: builtIn.hint || "",
      regexes: builtIn.regexes || [builtIn.regex],
      valid: builtIn.valid,
      keepPrefix: builtIn.keepPrefix === true,
      replacement: defaultReplacement,
      count: 0,
      lastCount: 0,
    });
  }
  const customRules = config.rules || [];
  for (let i = 0; i < customRules.length; i++) {
    const rule = customRules[i];
    if (!isObject(rule) || !rule.pattern) continue;
    const id = rule.id || "rule-" + (i + 1);
    let source = rule.pattern;
    let flags = "g";
    if (source.startsWith("(?i)")) {
      source = source.slice(4);
      flags = "gi";
    }
    let regex;
    try {
      regex = new RegExp(source, flags);
    } catch (error) {
      throw new Error('Rule "' + id + '" has an invalid regular expression');
    }
    rules.push({
      id: id,
      category: "custom",
      hint: "",
      regexes: [regex],
      keepPrefix: false,
      replacement: rule.replacement || defaultReplacement,
      count: 0,
      lastCount: 0,
    });
  }
  return rules;
}

function hintMask(rules, text) {
  let mask = 0;
  for (let i = 0; i < rules.length; i++) {
    const hint = rules[i].hint;
    if (!hint) continue;
    if (hint === "at") {
      if ((mask & 2) === 0 && text.indexOf("@") !== -1) mask |= 2;
    } else if (hint === "digit") {
      if ((mask & 1) === 0 && DIGIT_RE.test(text)) mask |= 1;
    } else if (hint === "digit17") {
      if ((mask & 8) === 0 && ID_DIGITS_RE.test(text)) mask |= 8;
    } else if (hint === "dotdigit") {
      if ((mask & 1) === 0 && DIGIT_RE.test(text)) mask |= 1;
      if ((mask & 4) === 0 && text.indexOf(".") !== -1) mask |= 4;
    }
  }
  return mask;
}

function hintAllows(hint, mask) {
  if (!hint) return true;
  if (hint === "at") return (mask & 2) !== 0;
  if (hint === "digit") return (mask & 1) !== 0;
  if (hint === "digit17") return (mask & 8) !== 0;
  if (hint === "dotdigit") return (mask & 5) === 5;
  return true;
}

function applyRule(text, rule, mask) {
  if (rule.hint && !hintAllows(rule.hint, mask)) {
    rule.lastCount = 0;
    return text;
  }
  let count = 0;
  const valid = rule.valid;
  const keepPrefix = rule.keepPrefix;
  const replacement = rule.replacement;
  const regexes = rule.regexes;
  let lastMatch = null;
  let lastValid = false;
  for (let r = 0; r < regexes.length; r++) {
    const regex = regexes[r];
    let result;
    if (!valid && !keepPrefix) {
      result = text.replace(regex, function (match) {
        if (match === "") return match;
        count++;
        return replacement;
      });
    } else if (!valid) {
      result = text.replace(regex, function (match, prefix) {
        if (match === "") return match;
        count++;
        return (prefix ? prefix : "") + replacement;
      });
    } else if (!keepPrefix) {
      result = text.replace(regex, function (match) {
        if (match === "") return match;
        if (match === lastMatch) {
          if (!lastValid) return match;
        } else {
          lastMatch = match;
          lastValid = valid(match);
          if (!lastValid) return match;
        }
        count++;
        return replacement;
      });
    } else {
      result = text.replace(regex, function (match, prefix) {
        if (match === "") return match;
        if (match === lastMatch) {
          if (!lastValid) return match;
        } else {
          lastMatch = match;
          lastValid = valid(match);
          if (!lastValid) return match;
        }
        count++;
        return (prefix ? prefix : "") + replacement;
      });
    }
    text = result;
  }
  rule.lastCount = count;
  rule.count += count;
  return text;
}

// Runs when an instance is saved, so a rule that cannot compile is refused
// there instead of failing every request.
export function validateConfig(config) {
  activeRules(config || {});
}

// redact applies every rule to text and returns the new text and the id of
// the first rule that matched, "" when none did.
function redact(rules, text) {
  let first = "";
  const mask = hintMask(rules, text);
  for (let i = 0; i < rules.length; i++) {
    const rule = rules[i];
    text = applyRule(text, rule, mask);
    if (rule.lastCount > 0 && first === "") first = rule.id;
  }
  return { text: text, ruleId: first };
}

// Literal prompt text can spell the host's media placeholder. A json.patch
// value carrying that spelling is rejected as a file reference, so break the
// spelling with a zero-width space when writing changed text.
function protectLiteralMediaPlaceholders(text) {
  if (text.indexOf("[media:") === -1) return text;
  return text.replace(/\[media:(\d+)\]/g, "[\u200bmedia:$1]");
}

// Documents go by the same rules: text, PDF and DOCX files, as far as the
// host reads them. A text file read whole takes the new text. Any other file
// that holds a match cannot be rewritten: with the check before sending on,
// that rejects the request; off, the file goes as it is and the record says
// it could not be rewritten. Images and files the request only names are
// left alone.
function redactAttachments(rules, finalCheck, effects) {
  for (const attachment of utils.attachments()) {
    if (!attachment.ref || attachment.kind !== "document") continue;
    const read = utils.mediaText(attachment.ref);
    if (!read || typeof read.text !== "string") continue;
    const redacted = redact(rules, read.text);
    if (redacted.ruleId === "") continue;
    if (finalCheck !== "off" && (attachment.rewritable !== true || read.truncated)) return redacted.ruleId;
    if (effects.length >= MAX_EFFECTS) {
      if (finalCheck !== "off") return redacted.ruleId;
      continue;
    }
    effects.push({ type: "media.text", media: Number(attachment.ref.slice(7, -1)), text: protectLiteralMediaPlaceholders(redacted.text) });
  }
  return "";
}

// The host takes at most this many json.patch operations from one result.
const MAX_PATCH_OPS = 512;
// The host takes at most 32 effects in one result. A rewritten attachment is
// one media.text effect, so excess attachments cannot all be rewritten.
const MAX_EFFECTS = 32;
// A json.patch value must not hold a file reference.
const FILE_REF = /\[media:\d+\]/;
// The body member that holds an array while its file items are moved into
// it.
const SCRATCH = "__request_redact";

// foldedOps returns the operations that write value, already changed, at
// path, as few as it can: a value without files is replaced whole, and
// otherwise the changed members or items below it are written on their own.
// A replace cannot carry a file, so an array held by an object member may
// instead go into the scratch member without its file items, take them back
// by move in their order and then replace the member.
function foldedOps(path, value, changed, inObject) {
  if (value === null || typeof value !== "object" || !FILE_REF.test(JSON.stringify(value))) {
    return [{ op: "replace", path: path, value: value }];
  }
  const isArray = Array.isArray(value);
  const separate = [];
  const fileItemOps = [];
  const fileItems = [];
  const rest = [];
  for (const key of Object.keys(value)) {
    const itemPath = path + "/" + key;
    const ops = changed.has(itemPath) ? foldedOps(itemPath, value[key], changed, !isArray) : [];
    separate.push(...ops);
    if (isArray && FILE_REF.test(JSON.stringify(value[key]))) {
      fileItems.push(Number(key));
      fileItemOps.push(...ops);
    } else if (isArray) {
      rest.push(value[key]);
    }
  }
  if (!isArray || !inObject || fileItems.length + fileItemOps.length + 2 >= separate.length) return separate;
  const merged = [{ op: "add", path: "/" + SCRATCH, value: rest }];
  // Each move takes an item out of the old array, which shifts the later
  // ones down by one.
  fileItems.forEach((index, moved) => merged.push({ op: "move", from: path + "/" + (index - moved), path: "/" + SCRATCH + "/" + index }));
  merged.push({ op: "move", from: "/" + SCRATCH, path: path });
  return merged.concat(fileItemOps);
}

export function ingress(ctx, req) {
  const config = ctx.config || {};
  const rules = activeRules(config);
  if (rules.length === 0) return { action: "continue" };
  const changes = [];
  for (const field of collectTexts(req.body)) {
    const text = redact(rules, field.text).text;
    if (text !== field.text) changes.push({ path: field.path, text: protectLiteralMediaPlaceholders(text) });
  }
  let ops = changes.map((change) => ({ op: "replace", path: change.path, value: change.text }));
  // Past the host's limit the changes are written into the body and folded
  // into the members that hold them. A form body takes only replaces of its
  // text fields. When they still do not fit, the request is rejected, or with
  // the check before sending off the first changes are made and the rest
  // goes as it is.
  if (ops.length > MAX_PATCH_OPS) {
    let folded = null;
    if (req.form !== true && !(SCRATCH in req.body)) {
      const changed = new Set();
      for (const change of changes) {
        const keys = change.path.split("/").slice(1);
        let parent = req.body;
        for (let i = 0; i < keys.length - 1; i++) {
          changed.add("/" + keys.slice(0, i + 1).join("/"));
          parent = parent[keys[i]];
        }
        parent[keys[keys.length - 1]] = change.text;
        changed.add(change.path);
      }
      folded = [];
      for (const key of Object.keys(req.body)) {
        if (changed.has("/" + key)) folded.push(...foldedOps("/" + key, req.body[key], changed, true));
      }
    }
    if (folded !== null && folded.length <= MAX_PATCH_OPS) ops = folded;
    else if (config.finalCheck !== "off") return { action: "reject", code: "sensitive_content", ruleId: rules.find((rule) => rule.count > 0).id };
    else ops = ops.slice(0, MAX_PATCH_OPS);
  }
  const effects = ops.length > 0 ? [{ type: "json.patch", ops: ops }] : [];
  const ruleId = redactAttachments(rules, config.finalCheck, effects);
  if (ruleId !== "") return { action: "reject", code: "sensitive_content", ruleId: ruleId };
  const findings = rules.filter((rule) => rule.count > 0).map((rule) => ({ rule: rule.id, category: rule.category, count: rule.count }));
  return { action: "continue", effects: effects, findings: findings };
}

// The final body may carry text added after ingress, such as a channel's
// parameter override, or come from a channel whose instance never ran at
// ingress.
function hasRuleMatch(text, rule, mask) {
  if (rule.hint && !hintAllows(rule.hint, mask)) return false;
  const regexes = rule.regexes;
  for (let r = 0; r < regexes.length; r++) {
    const regex = regexes[r];
    if (!rule.valid) {
      regex.lastIndex = 0;
      if (regex.test(text)) return true;
      continue;
    }
    regex.lastIndex = 0;
    let match;
    while ((match = regex.exec(text)) !== null) {
      if (match[0] === "") {
        regex.lastIndex++;
        continue;
      }
      if (rule.valid(match[0])) return true;
    }
  }
  return false;
}

export function egress(ctx, req) {
  const config = ctx.config || {};
  if (config.finalCheck === "off") return { action: "continue" };
  const rules = activeRules(config);
  for (const field of collectTexts(req.body)) {
    const mask = hintMask(rules, field.text);
    for (let i = 0; i < rules.length; i++) {
      const rule = rules[i];
      if (hasRuleMatch(field.text, rule, mask)) {
        return { action: "reject", code: "sensitive_content", ruleId: rule.id };
      }
    }
  }
  return { action: "continue" };
}

// A stream holds back this much text, so a match split across two chunks is
// still found whole.
const REPLY_HOLD = 128;

// With replies on, the same types and rules are masked in the reply.
export function reply(ctx, res) {
  const config = ctx.config || {};
  if (config.replies !== true) return { action: "pass" };
  const rules = activeRules(config);
  if (rules.length === 0) return { action: "pass" };
  const mask = [];
  for (const output of res.outputs) {
    const flags = hintMask(rules, output.text);
    for (const rule of rules) {
      if (rule.hint && !hintAllows(rule.hint, flags)) continue;
      const spans = [];
      for (const regex of rule.regexes) {
        for (const match of output.text.matchAll(regex)) {
          if (match[0] === "" || (rule.valid && !rule.valid(match[0]))) continue;
          const start = match.index + (rule.keepPrefix && match[1] ? match[1].length : 0);
          const end = match.index + match[0].length;
          let covered = false;
          for (let i = 0; i < spans.length; i++) {
            if (start < spans[i][1] && spans[i][0] < end) {
              covered = true;
              break;
            }
          }
          if (!covered) spans.push([start, end]);
        }
      }
      for (let i = 0; i < spans.length; i++) {
        mask.push({ index: output.index, start: spans[i][0], end: spans[i][1], category: rule.category });
      }
    }
  }
  return { action: "continue", mask: mask, hold: res.stream ? REPLY_HOLD : 0 };
}
