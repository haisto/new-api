# Fork 改动需求记录

本仓库基于 upstream new-api，并长期合并 upstream/main。本文档专门记录我们有意保留的 fork 改动需求、设计约束和对应提交，后续合并上游时用于核对，避免把有意为之的行为当成 bug 修掉或合并丢失。

所有改动同时遵循 `.agents/skills/upstream-merge-friendly/SKILL.md`：优先新增 fork 自有文件，必须改上游文件时保持改动小、连续、局部。

## 1. 渠道会话密钥粘性（sticky multi-key + key affinity）

目标：多 key 渠道下，同一会话尽量固定使用同一个上游 key，减少 key 频繁切换导致的上游 prompt 缓存失效。

需求与约束：

- 渠道 `multi_key_mode` 在 `random` / `polling` 之外新增 `sticky`；前端渠道表单同步提供该模式并补齐 7 个语言包。
- 首次请求选定 key 后绑定会话；重试不得改写绑定，避免临时失败导致会话在 key 之间抖动。
- 绑定的 key 被禁用、删除或替换时视为失效，重新选择；请求实际成功时由成功回写钩子收敛到成功的 key。
- 会话指纹优先复用渠道亲和性规则；没有规则时退化为 API token 身份；无可用身份或未开启时保持原有选择逻辑。
- 不新增独立开关：跟随现有「会话亲和性」主开关 `channel_affinity_setting.enabled`；`channel_key_affinity_setting` 只保留 `ttl_seconds` / `max_entries` 调参。
- 清除亲和性缓存（全部 / 按规则）时同步清除会话 key 绑定。
- sticky 在亲和性关闭时回退轮询行为；`InitChannelCache` 同步缓存时保留 sticky 的轮询索引。

对应提交：`2481aa71a`、`345821be7`、`5479d8ba2`

主要文件：`service/channel_key_affinity.go`、`setting/operation_setting/channel_key_affinity_setting.go`、`middleware/distributor.go`、`model/channel.go`、`model/channel_cache.go`、`relay/responses_websocket.go`、`constant/multi_key_mode.go`、`web/src/features/channels/`

## 2. Reasoning replay（工具调用推理回传）

目标：上游返回的 reasoning / thinking 内容在后序请求被客户端省略时，由网关缓存并在需要时回放，解决 DeepSeek 等推理模型多轮工具调用报 `reasoning_text` 丢失的问题；不依赖模型名判断，通用生效。

需求与约束：

- 不按模型名门控：`reasoning_replay.model_patterns` 默认 `nil` 表示所有模型生效；只有显式配置正则白名单时才按模型名过滤。
- 默认配置：`enabled=true`、`missing_fallback=pass`（可选 `space`）、`ttl_seconds=21600`、`max_entries=4096`、`max_chars_per_entry=1048576`；修改 `max_entries` 需热更新重建缓存；审计只记录计数到 `admin_info.reasoning_replay`。
- 捕获/回放覆盖 OpenAI Chat / Responses（流式、Chat↔Responses 互转、buffered Responses、WebSocket accumulator）与 Claude 响应路径；relaykit 补齐 Chat↔Responses、Claude↔Chat/Responses 的 reasoning/thinking 映射。
- Claude thinking 保留 signature；严格 Claude 渠道不注入无签名的 thinking，支持 signed 回放；Responses 保留 provider-issued reasoning item，不默认自行合成。
- 错误驱动修复：invalid reasoning 清理后重试；识别非 JSON 错误体；错误匹配保持收敛；覆盖 Chat 流多 choice / 无 finish_reason、`reasoning_text` delta、WebSocket 错误修复、buffered Responses 无终态缓存以及终态 reset 保留 reasoning。

对应提交：`02f0ac679`、`3fabdf2bf`

主要文件：`setting/model_setting/reasoning_replay.go`、`service/reasoning_replay.go`、`relay/reasoning_repair.go`、`relay/responses_websocket.go`、`relaykit/relayconvert/`

## 3. Sans 字体观感对齐 v1.0.0-rc.40

目标：用户偏好 v1.0.0-rc.40 的 Sans 实际渲染观感。

需求与约束：

- `web/src/styles/theme.css` 中 `--font-public-sans` 刻意保留为 `'Public Sans', sans-serif`，**不要改回** `'Public Sans Variable'`。
- `@fontsource-variable/public-sans` 注册的字体族名是 `Public Sans Variable`，因此该字体栈会回退到浏览器 `sans-serif`，与 rc.40 实际渲染一致；代码中已写明注释说明这是有意选择。

对应提交：`35ebd074f`

主要文件：`web/src/styles/theme.css`

## 4. 使用日志 Tokens 缓存率

目标：在日志列表 Tokens 列的「缓存↓ xxx」后显示缓存占比，便于直观看缓存效果。

需求与约束：

- 计算方式：`cache_tokens / prompt_tokens × 100`，保留 1 位小数显示为 `· xx.x%`。
- 分层染色：`≥90%` 绿色、`≥70%` 黄色、`≥50%` 橙色、`<50%` 红色（含暗色主题）。
- 桌面端 Tokens 列右对齐；悬停提示：`缓存读取 xxx / 输入 xxx · 缓存占比 xx.x%（优秀/良好/一般/偏低）`。
- 移动端日志卡片同步展示；文案补齐 7 个语言包。

对应提交：`975702e33`

主要文件：`web/src/features/usage-logs/components/token-cache-rate.tsx`、`web/src/features/usage-logs/components/columns/common-logs-columns.tsx`、`web/src/features/usage-logs/components/common-log-mobile-card.tsx`、`web/src/i18n/locales/`

## 5. 上游合并友好规范

目标：降低后续合并 upstream 的冲突成本。

需求与约束：

- 项目级技能位于 `.agents/skills/upstream-merge-friendly/SKILL.md`：编码前优先考虑新增 fork 自有文件/扩展点，尽量少改上游共享文件；必须改时保持 hunk 小且连续，不做无关格式化、重命名或重构。

对应提交：`5793d1bd5`

## 6. 使用日志界面补充

### 6.1「已处理」标记布局

目标：日志列表里的请求处理「已处理」标记不要单独占一列，也不要撑高模型列。

需求与约束：

- 标记位于模型列，与模型徽标同行，视觉顺序为：模型徽标 → 路由图标 → 已处理；不换行、不增加行高。
- 「已处理」紧跟模型徽标/路由图标，不贴到列右侧；通过最小徽标宽度和保留路由图标占位，让不同模型名与响应模型警告行保持对齐。布局与回归测试放在 fork 自有 `processed-model-badge.tsx` 及其测试文件，调用点仅替换组件。
- 通过 `ModelBadge` 的可选 `afterBadge` 插槽接入，点击标记不触发模型详情弹窗。
- 模型列宽设为 `230`，为徽标、路由图标和标记留出空间。
- 标记移除原生 `title`，只保留自定义 tooltip，避免浏览器原生提示重复出现。
- 保持最小上游冲突：只修改 3 个上游前端文件，上游测试文件不改；使用 `order-1` / `order-2` 在不移动上游 DOM 结构的情况下调整视觉顺序。

对应提交：`a042c8782`

主要文件：`web/src/features/usage-logs/components/columns/common-logs-columns.tsx`、`web/src/features/usage-logs/components/model-badge.tsx`、`web/src/features/usage-logs/components/request-plugin-record.tsx`

### 6.2 时间范围「昨天」快捷项

目标：使用日志的时间范围选择器补充「昨天」预设。

需求与约束：

- 快捷按钮顺序：今天、昨天、7 天、本周、30 天、本月。
- 「昨天」范围固定为昨天 `00:00:00` 至 `23:59:59`。
- `Yesterday` 文案补齐 7 个语言包。

对应提交：`c2719fbd9`

主要文件：`web/src/features/usage-logs/components/compact-date-time-range-picker.tsx`、`web/src/i18n/locales/`

## 7. Dashboard 快速时间范围

目标：`dashboard/models` 与 `dashboard/flow` 共用的筛选器提供与使用日志一致的快捷时间选项，同时保留 dashboard 原有按钮样式和布局。

需求与约束：

- 快速范围按钮顺序：今天、昨天、7 天、本周、30 天、本月。
- 今天、昨天为完整自然日 `00:00:00` 至 `23:59:59.999`；7 天 / 30 天为包含今天向前 7 / 30 天；本周 / 本月为完整自然周 / 月。
- 粒度：今天 / 昨天使用小时，7 天 / 本周使用天，30 天 / 本月使用周。
- 按钮保持原有 dashboard `outline` / 选中 `default` + `ring` 样式，不套用使用日志的 `secondary` 小按钮样式。
- 遵循 `upstream-merge-friendly`：预设与选中判断放在 fork 自有文件 `quick-range-presets.ts`，按钮组件放在 `quick-range-selector.tsx`；上游 `models-filter-dialog.tsx` 只保留薄接入点。

对应提交：`090088794`

主要文件：`web/src/features/dashboard/lib/quick-range-presets.ts`、`web/src/features/dashboard/components/models/quick-range-selector.tsx`、`web/src/features/dashboard/components/models/models-filter-dialog.tsx`

## 8. Dashboard 模型统计缓存率

目标：在 `dashboard/models` 的「缓存读取」统计卡片底部说明行补充一个小缓存率。

需求与约束：

- 计算方式：`cache_read_tokens / total_tokens × 100`，结果限制在 `0%`～`100%`，最大只能 100%。
- 显示在卡片底部说明行：`统计 Token 数 · xx.x%`，小号继承说明行样式，悬停显示缓存率提示。
- `usage-logs/common` 的 `TokenCacheRate` 同步限制最大 100%，并新增回归测试：`cacheReadTokens=1500 / promptTokens=1000` 时显示 `100.0%`。
- 遵循 `upstream-merge-friendly`：新增 fork 自有文件 `cache-hit-rate.tsx`，上游 `log-stat-cards.tsx` 只做局部接入。

对应提交：`34155662b`

主要文件：`web/src/features/dashboard/components/models/cache-hit-rate.tsx`、`web/src/features/dashboard/components/models/log-stat-cards.tsx`、`web/src/features/usage-logs/components/token-cache-rate.tsx`

## 9. Dashboard 渠道模型缓存率

目标：Dashboard 新增管理员可见的「缓存分析」分区 Tab，按渠道聚合展示各上游模型的缓存命中率。

需求与约束：

- 新增分区 `/dashboard/cache`，仅管理员可见；普通用户不显示入口。
- 后端新增 `GET /api/data/cache-stats`（AdminAuth），基于消费日志按 `channel_id + upstream_model` 聚合，返回请求数、输入 Tokens、缓存读取、请求命中数、Token 命中率、请求命中率；命中率限制在 `0%～100%`。
- 支持 Dashboard 时间范围与用户名筛选，时间范围受日志最大范围限制；缓存分析筛选器隐藏不参与聚合的时间粒度选项。`other` JSON 按 SQLite/MySQL/PostgreSQL/ClickHouse 方言提取，渠道名从主库/渠道缓存补齐，已删除渠道由前端 i18n 兜底。
- 前端按渠道聚合：总览指标、渠道横向条形图、渠道分组可折叠明细表（默认折叠）；复用现有筛选器、Table、IconBadge、数字格式化与 i18n。
- 遵循 `upstream-merge-friendly`：后端新增 fork 自有 model/controller 文件，路由单行接入；前端新增 `components/cache/` 自有目录，上游 dashboard 文件仅保留最小 section 注册、懒加载与筛选器接入。
- 回归测试使用 SQLite 内存库验证查询、筛选、命中率截断与渠道聚合；前端验证聚合、折叠展开与已删除渠道兜底。

对应提交：`ff67be58e`、`72201fa6f`

主要文件：`model/channel_model_cache_stats.go`、`controller/cache_analytics.go`、`web/src/features/dashboard/components/cache/`、`web/src/features/dashboard/index.tsx`、`web/src/features/dashboard/section-registry.tsx`

## 10. 渠道亲和规则按当前用户隔离

目标：会话亲和规则支持选择「包含当前用户」，按请求用户 ID 隔离同一亲和键对应的渠道缓存。

需求与约束：

- `ChannelAffinityRule` 新增 `include_user_id`（JSON 字段同名），默认关闭，兼容旧规则与原有缓存键前缀。
- 仅当 `include_user_id=true` 且当前请求上下文 userID > 0 时，在亲和缓存键后缀中加入 userID；关闭或缺失 userID 时缓存键保持原格式。
- 规则编辑器新增「包含当前用户 / Include Current User」开关，规则列表 Scope 增加 User 标记；补齐 7 个语言包文案。
- 缓存统计解析兼容可选 userID 段；新增后端 userID 隔离/缓存统计测试与前端开关回归测试。
- 遵循 `upstream-merge-friendly`：新增用户范围测试放在独立测试文件，上游文件只保留必要局部接入，不修改已有开关的无关属性。

对应提交：`759d93fc1`

主要文件：`setting/operation_setting/channel_affinity_setting.go`、`service/channel_affinity.go`、`service/channel_affinity_user_scope_test.go`、`web/src/features/system-settings/general/channel-affinity/`、`web/src/i18n/locales/`

## 11. Profile 空右列修复

目标：`/profile` 在签到和侧边栏模块都不可见时，不再保留空白右列。

需求与约束：

- 仅在签到启用或侧边栏模块可见时启用双列网格并渲染右列；否则单列铺满。
- 遵循 `upstream-merge-friendly`：仅对上游 `web/src/features/profile/index.tsx` 做局部条件渲染，新增 fork 自有测试 `web/src/features/profile/__tests__/layout.test.tsx`。

对应提交：`c7d3644c1`

主要文件：`web/src/features/profile/index.tsx`、`web/src/features/profile/__tests__/layout.test.tsx`

## 12. 用量明细列颜色对齐

目标：Dashboard 用量明细表在不同主题（尤其 Anthropic preset）下，固定列/活动列颜色与卡片背景保持一致。

需求与约束：

- 用量明细区域通过 scoped CSS 变量让 pinned 列和表头使用 `--card` 背景。
- 移除当前指标列 `bg-primary/5` 的强调底色，避免主题主色形成色条。

对应提交：`809a2b928`

主要文件：`web/src/features/dashboard/components/ui/usage-breakdown.tsx`

## 13. 缓存分析新样式与表格列稳定

目标：缓存分析顶部统计卡片同步上游新统计卡片样式；展开渠道明细时列宽不跳动。

需求与约束：

- 顶部 4 个统计卡片改为独立圆角卡片 + 圆形 `IconBadge` + 间距网格，移动端 2 列、宽屏 4 列，保持 loading 骨架。
- 缓存明细表改为 `table-fixed`，首列固定 `32%` 并设置最小表宽，渠道名/模型名允许收缩截断，避免展开后列位移。
- 遵循 `upstream-merge-friendly`：改动集中在 fork 自有 `components/cache/` 目录。

对应提交：当前工作区未提交

主要文件：`web/src/features/dashboard/components/cache/channel-cache-analytics.tsx`、`web/src/features/dashboard/components/cache/__tests__/channel-cache-analytics.test.tsx`

## 14. 模型调用分析性能健康位置调整

目标：管理员“性能健康”状态栏从页面底部移到统计卡片和图表之间。

需求与约束：

- `ModelCharts` 增加可选 `status` 插槽，渲染在 `LogStatCards` 与图表之间；loading/error 状态同样保留。
- `dashboard/index.tsx` 将懒加载 `PerformanceOverview` 通过 `status` 传入，不再在 `ModelCharts` 下方单独渲染。
- 遵循 `upstream-merge-friendly`：上游文件只增加一个插槽参数和最小调用点调整。

对应提交：当前工作区未提交

主要文件：`web/src/features/dashboard/components/models/model-charts.tsx`、`web/src/features/dashboard/index.tsx`

## 当前基线

- 当前分支基于 upstream/main `ed47b314c`（合并提交 `018882dc2`）
- 当前版本号：`v1.0.0`（`common/constants.go`，提交 `87181f99c`）
- 最近提交：`809a2b928 fix(dashboard): align usage breakdown column colors`
- 当前工作区另有未提交的缓存分析样式/列宽与性能健康位置调整
