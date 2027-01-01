package service

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/pkg/cachex"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/match"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/samber/hot"
)

const (
	reasoningReplayCacheNamespace = "new-api:reasoning_replay:v1"
	reasoningReplayMaxCallIDLen   = 128
)

var (
	reasoningReplayCacheMu       sync.Mutex
	reasoningReplayCache         *cachex.HybridCache[ReasoningReplayEntry]
	reasoningReplayCacheCapacity int
	reasoningReplayCacheTTL      int
)

// ReasoningReplayThinkingBlock preserves a complete Claude thinking block so
// signed blocks can be replayed unchanged.
type ReasoningReplayThinkingBlock struct {
	Text      string `json:"text"`
	Signature string `json:"signature,omitempty"`
}

// ReasoningReplayEntry is the cached reasoning text for one tool call.
type ReasoningReplayEntry struct {
	Reasoning      string                         `json:"reasoning"`
	ThinkingBlocks []ReasoningReplayThinkingBlock `json:"thinking_blocks,omitempty"`
	Model          string                         `json:"model,omitempty"`
	CreatedAt      int64                          `json:"at"`
}

func getReasoningReplayCache() *cachex.HybridCache[ReasoningReplayEntry] {
	setting := model_setting.GetReasoningReplaySetting()
	capacity := setting.MaxEntries
	if capacity <= 0 {
		capacity = 4096
	}
	ttlSeconds := setting.TTLSeconds
	if ttlSeconds <= 0 {
		ttlSeconds = 21600
	}

	reasoningReplayCacheMu.Lock()
	defer reasoningReplayCacheMu.Unlock()
	if reasoningReplayCache != nil &&
		reasoningReplayCacheCapacity == capacity &&
		reasoningReplayCacheTTL == ttlSeconds {
		return reasoningReplayCache
	}
	reasoningReplayCache = cachex.NewHybridCache[ReasoningReplayEntry](cachex.HybridCacheConfig[ReasoningReplayEntry]{
		Namespace: cachex.Namespace(reasoningReplayCacheNamespace),
		Redis:     common.RDB,
		RedisEnabled: func() bool {
			return common.RedisEnabled && common.RDB != nil
		},
		RedisCodec: cachex.JSONCodec[ReasoningReplayEntry]{},
		Memory: func() *hot.HotCache[string, ReasoningReplayEntry] {
			return hot.NewHotCache[string, ReasoningReplayEntry](hot.LRU, capacity).
				WithTTL(time.Duration(ttlSeconds) * time.Second).
				WithJanitor().
				Build()
		},
	})
	reasoningReplayCacheCapacity = capacity
	reasoningReplayCacheTTL = ttlSeconds
	return reasoningReplayCache
}

func channelAllowsUnsignedClaudeThinking(info *relaycommon.RelayInfo) bool {
	if info == nil || info.ChannelMeta == nil {
		return true
	}
	switch info.ChannelType {
	case constant.ChannelTypeAnthropic, constant.ChannelTypeAws, constant.ChannelTypeVertexAi:
		return false
	default:
		return true
	}
}

func channelAllowsSyntheticResponsesReasoning(info *relaycommon.RelayInfo) bool {
	if info == nil || info.ChannelMeta == nil {
		return true
	}
	switch info.ChannelType {
	case constant.ChannelTypeOpenAI, constant.ChannelTypeAzure, constant.ChannelTypeOpenAIMax, constant.ChannelTypeCodex:
		return false
	default:
		return true
	}
}

func reasoningReplayModel(info *relaycommon.RelayInfo) string {
	if info == nil {
		return ""
	}
	if model := strings.TrimSpace(info.UpstreamModelName); model != "" {
		return model
	}
	if model := strings.TrimSpace(info.OriginModelName); model != "" {
		return model
	}
	switch req := info.Request.(type) {
	case *dto.GeneralOpenAIRequest:
		if req != nil {
			return strings.TrimSpace(req.Model)
		}
	case *dto.OpenAIResponsesRequest:
		if req != nil {
			return strings.TrimSpace(req.Model)
		}
	case *dto.ClaudeRequest:
		if req != nil {
			return strings.TrimSpace(req.Model)
		}
	}
	return ""
}

func reasoningRepairEnabled(info *relaycommon.RelayInfo) bool {
	if info == nil {
		return false
	}
	setting := model_setting.GetReasoningReplaySetting()
	if setting == nil || !setting.Enabled {
		return false
	}
	if model_setting.GetGlobalSettings().PassThroughRequestEnabled {
		return false
	}
	if info.ChannelMeta != nil && info.ChannelSetting.PassThroughBodyEnabled {
		return false
	}
	return true
}

// ShouldReplayReasoning reports whether the gateway should remember and replay
// reasoning content for this request.
func ShouldReplayReasoning(info *relaycommon.RelayInfo) bool {
	if !reasoningRepairEnabled(info) {
		return false
	}
	setting := model_setting.GetReasoningReplaySetting()
	if len(setting.ModelPatterns) == 0 {
		return true
	}
	candidates := []string{
		strings.TrimSpace(info.UpstreamModelName),
		strings.TrimSpace(info.OriginModelName),
	}
	switch req := info.Request.(type) {
	case *dto.GeneralOpenAIRequest:
		if req != nil {
			candidates = append(candidates, strings.TrimSpace(req.Model))
		}
	case *dto.OpenAIResponsesRequest:
		if req != nil {
			candidates = append(candidates, strings.TrimSpace(req.Model))
		}
	case *dto.ClaudeRequest:
		if req != nil {
			candidates = append(candidates, strings.TrimSpace(req.Model))
		}
	}
	for _, model := range candidates {
		if model != "" && match.Regex.Any(model, setting.ModelPatterns) {
			return true
		}
	}
	return false
}

func reasoningReplayScope(info *relaycommon.RelayInfo) (string, bool) {
	if info == nil || (info.UserId == 0 && info.TokenId == 0) {
		return "", false
	}
	return fmt.Sprintf("u%d:t%d", info.UserId, info.TokenId), true
}

func normalizeReasoningReplayCallID(callID string) string {
	callID = strings.TrimSpace(callID)
	if len(callID) > reasoningReplayMaxCallIDLen {
		callID = callID[:reasoningReplayMaxCallIDLen]
	}
	return callID
}

func reasoningReplayAuditFor(info *relaycommon.RelayInfo) *relaycommon.ReasoningReplayAudit {
	if info == nil {
		return nil
	}
	if info.ReasoningReplayAudit == nil {
		info.ReasoningReplayAudit = &relaycommon.ReasoningReplayAudit{}
	}
	return info.ReasoningReplayAudit
}

func reasoningReplayMissingFallbackIsSpace(setting *model_setting.ReasoningReplaySetting) bool {
	return setting != nil && strings.EqualFold(strings.TrimSpace(setting.MissingFallback), "space")
}

func reasoningCaptureStreamFailed(info *relaycommon.RelayInfo) bool {
	if info == nil || info.StreamStatus == nil {
		return false
	}
	snapshot := info.StreamStatus.OutcomeSnapshot()
	if snapshot.HasErrors {
		return true
	}
	switch snapshot.Response {
	case relaycommon.ResponseOutcomeFailed,
		relaycommon.ResponseOutcomeIncomplete,
		relaycommon.ResponseOutcomeCancelled:
		return true
	}
	switch snapshot.EndReason {
	case relaycommon.StreamEndReasonTimeout,
		relaycommon.StreamEndReasonClientGone,
		relaycommon.StreamEndReasonScannerErr,
		relaycommon.StreamEndReasonHandlerStop,
		relaycommon.StreamEndReasonPanic:
		return true
	default:
		return false
	}
}

// RememberReasoning stores reasoning content under every tool call id. It
// returns the number of cache entries written.
func RememberReasoning(info *relaycommon.RelayInfo, callIDs []string, reasoning string, model string) int {
	return rememberReasoningEntry(info, callIDs, ReasoningReplayEntry{
		Reasoning: reasoning,
		Model:     model,
		CreatedAt: time.Now().Unix(),
	})
}

func rememberReasoningEntry(info *relaycommon.RelayInfo, callIDs []string, entry ReasoningReplayEntry) int {
	if strings.TrimSpace(entry.Reasoning) == "" || !ShouldReplayReasoning(info) {
		return 0
	}
	setting := model_setting.GetReasoningReplaySetting()
	if setting.MaxCharsPerEntry > 0 && len(entry.Reasoning) > setting.MaxCharsPerEntry {
		return 0
	}
	scope, ok := reasoningReplayScope(info)
	if !ok {
		return 0
	}
	ttlSeconds := setting.TTLSeconds
	if ttlSeconds <= 0 {
		ttlSeconds = 21600
	}
	ttl := time.Duration(ttlSeconds) * time.Second
	cache := getReasoningReplayCache()
	if entry.CreatedAt == 0 {
		entry.CreatedAt = time.Now().Unix()
	}
	seen := make(map[string]struct{}, len(callIDs))
	stored := 0
	for _, rawCallID := range callIDs {
		callID := normalizeReasoningReplayCallID(rawCallID)
		if callID == "" {
			continue
		}
		if _, duplicate := seen[callID]; duplicate {
			continue
		}
		seen[callID] = struct{}{}
		if err := cache.SetWithTTL(scope+":"+callID, entry, ttl); err != nil {
			common.SysLog("reasoning replay cache store failed: " + err.Error())
			continue
		}
		stored++
	}
	if stored > 0 {
		reasoningReplayAuditFor(info).Stored += stored
	}
	return stored
}

func recallReasoningEntry(info *relaycommon.RelayInfo, callIDs []string) (ReasoningReplayEntry, bool) {
	scope, ok := reasoningReplayScope(info)
	if !ok {
		return ReasoningReplayEntry{}, false
	}
	cache := getReasoningReplayCache()
	for _, rawCallID := range callIDs {
		callID := normalizeReasoningReplayCallID(rawCallID)
		if callID == "" {
			continue
		}
		entry, found, err := cache.Get(scope + ":" + callID)
		if err != nil {
			common.SysLog("reasoning replay cache read failed: " + err.Error())
			continue
		}
		if found && (entry.Reasoning != "" || len(entry.ThinkingBlocks) > 0) {
			return entry, true
		}
	}
	return ReasoningReplayEntry{}, false
}

func recallReasoning(info *relaycommon.RelayInfo, callIDs []string) (string, bool) {
	entry, ok := recallReasoningEntry(info, callIDs)
	if !ok {
		return "", false
	}
	if entry.Reasoning != "" {
		return entry.Reasoning, true
	}
	var text strings.Builder
	for _, block := range entry.ThinkingBlocks {
		if block.Text != "" {
			text.WriteString(block.Text)
		}
	}
	if text.Len() > 0 {
		return text.String(), true
	}
	return "", false
}

// RecallReasoning returns the first cached reasoning text for the given tool
// call ids.
func RecallReasoning(info *relaycommon.RelayInfo, callIDs []string) (string, bool) {
	if !ShouldReplayReasoning(info) {
		return "", false
	}
	return recallReasoning(info, callIDs)
}

func chatToolCallIDs(msg *dto.Message) []string {
	if msg == nil {
		return nil
	}
	toolCalls := msg.ParseToolCalls()
	if len(toolCalls) == 0 {
		return nil
	}
	ids := make([]string, 0, len(toolCalls))
	for _, toolCall := range toolCalls {
		if id := strings.TrimSpace(toolCall.ID); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// RememberReasoningFromChatResponse captures reasoning and tool call ids from
// a non-streaming Chat Completions response.
func RememberReasoningFromChatResponse(info *relaycommon.RelayInfo, resp *dto.OpenAITextResponse) {
	if !ShouldReplayReasoning(info) || resp == nil {
		return
	}
	model := reasoningReplayModel(info)
	for i := range resp.Choices {
		msg := &resp.Choices[i].Message
		reasoning := msg.GetReasoningContent()
		if reasoning == "" {
			continue
		}
		RememberReasoning(info, chatToolCallIDs(msg), reasoning, model)
	}
}

type chatReasoningChoiceCapture struct {
	index       int
	reasoning   strings.Builder
	callIDs     []string
	seenCallIDs map[string]struct{}
}

func (c *chatReasoningChoiceCapture) addCallID(callID string) {
	callID = strings.TrimSpace(callID)
	if callID == "" {
		return
	}
	if _, exists := c.seenCallIDs[callID]; exists {
		return
	}
	c.seenCallIDs[callID] = struct{}{}
	c.callIDs = append(c.callIDs, callID)
}

// ChatReasoningCapture accumulates reasoning and tool call ids from a
// streaming Chat Completions response, keeping choices separate.
type ChatReasoningCapture struct {
	info      *relaycommon.RelayInfo
	enabled   bool
	choices   map[int]*chatReasoningChoiceCapture
	completed bool
}

func NewChatReasoningCapture(info *relaycommon.RelayInfo) *ChatReasoningCapture {
	return &ChatReasoningCapture{
		info:    info,
		enabled: ShouldReplayReasoning(info),
		choices: make(map[int]*chatReasoningChoiceCapture),
	}
}

func (c *ChatReasoningCapture) choiceState(index int) *chatReasoningChoiceCapture {
	state, ok := c.choices[index]
	if !ok {
		state = &chatReasoningChoiceCapture{index: index, seenCallIDs: make(map[string]struct{})}
		c.choices[index] = state
	}
	return state
}

func (c *ChatReasoningCapture) ObserveChunk(chunk *dto.ChatCompletionsStreamResponse) {
	if c == nil || !c.enabled || chunk == nil {
		return
	}
	for i := range chunk.Choices {
		choice := &chunk.Choices[i]
		state := c.choiceState(choice.Index)
		if reasoning := choice.Delta.GetReasoningContent(); reasoning != "" {
			state.reasoning.WriteString(reasoning)
		}
		for j := range choice.Delta.ToolCalls {
			state.addCallID(choice.Delta.ToolCalls[j].ID)
		}
		if choice.FinishReason != nil && *choice.FinishReason != "" {
			c.completed = true
		}
	}
}

func (c *ChatReasoningCapture) ObserveRawChunk(data string) {
	if c == nil || !c.enabled {
		return
	}
	var chunk dto.ChatCompletionsStreamResponse
	if err := common.UnmarshalJsonStr(data, &chunk); err != nil {
		return
	}
	c.ObserveChunk(&chunk)
}

func (c *ChatReasoningCapture) Finish() {
	if c == nil || !c.enabled {
		return
	}
	if reasoningCaptureStreamFailed(c.info) {
		return
	}
	indices := make([]int, 0, len(c.choices))
	for index := range c.choices {
		indices = append(indices, index)
	}
	sort.Ints(indices)
	model := reasoningReplayModel(c.info)
	for _, index := range indices {
		state := c.choices[index]
		if state.reasoning.Len() == 0 || len(state.callIDs) == 0 {
			continue
		}
		RememberReasoning(c.info, state.callIDs, state.reasoning.String(), model)
	}
}

func responsesReasoningItemText(item *dto.ResponsesOutput) string {
	if item == nil {
		return ""
	}
	var content strings.Builder
	for i := range item.Content {
		part := &item.Content[i]
		if part.Type == "reasoning_text" && part.Text != "" {
			content.WriteString(part.Text)
		}
	}
	if content.Len() > 0 {
		return content.String()
	}
	var summary strings.Builder
	for i := range item.Summary {
		if item.Summary[i].Text != "" {
			summary.WriteString(item.Summary[i].Text)
		}
	}
	return summary.String()
}

func isResponsesToolCallItemType(itemType string) bool {
	return itemType == "function_call" || itemType == "custom_tool_call"
}

func responsesOutputReasoningText(output []dto.ResponsesOutput) string {
	var builder strings.Builder
	for i := range output {
		if output[i].Type != "reasoning" {
			continue
		}
		if text := responsesReasoningItemText(&output[i]); text != "" {
			builder.WriteString(text)
		}
	}
	return builder.String()
}

func responsesOutputCallIDs(output []dto.ResponsesOutput) []string {
	ids := make([]string, 0)
	for i := range output {
		if !isResponsesToolCallItemType(output[i].Type) {
			continue
		}
		if callID := strings.TrimSpace(output[i].CallId); callID != "" {
			ids = append(ids, callID)
		}
	}
	return ids
}

func isResponsesResponseFailed(resp *dto.OpenAIResponsesResponse) bool {
	if resp == nil {
		return true
	}
	if oaiErr := resp.GetOpenAIError(); oaiErr != nil && oaiErr.Type != "" {
		return true
	}
	if len(resp.Status) > 0 {
		var status string
		if err := common.Unmarshal(resp.Status, &status); err == nil {
			switch strings.ToLower(strings.TrimSpace(status)) {
			case "failed", "incomplete", "cancelled", "canceled":
				return true
			}
		}
	}
	return false
}

// RememberReasoningFromResponsesResponse captures reasoning and tool call ids
// from a non-streaming Responses response.
func RememberReasoningFromResponsesResponse(info *relaycommon.RelayInfo, resp *dto.OpenAIResponsesResponse) {
	if !ShouldReplayReasoning(info) || resp == nil || isResponsesResponseFailed(resp) {
		return
	}
	reasoning := responsesOutputReasoningText(resp.Output)
	callIDs := responsesOutputCallIDs(resp.Output)
	if reasoning == "" || len(callIDs) == 0 {
		return
	}
	RememberReasoning(info, callIDs, reasoning, reasoningReplayModel(info))
}

// ResponsesReasoningCapture accumulates reasoning and tool call ids from a
// streaming Responses response.
type ResponsesReasoningCapture struct {
	info           *relaycommon.RelayInfo
	enabled        bool
	reasoning      strings.Builder
	deltaReasoning strings.Builder
	callIDs        []string
	seenCallIDs    map[string]struct{}
	completed      bool
	failed         bool
}

func NewResponsesReasoningCapture(info *relaycommon.RelayInfo) *ResponsesReasoningCapture {
	return &ResponsesReasoningCapture{
		info:        info,
		enabled:     ShouldReplayReasoning(info),
		seenCallIDs: make(map[string]struct{}),
	}
}

func (c *ResponsesReasoningCapture) reset() {
	c.reasoning.Reset()
	c.deltaReasoning.Reset()
	c.callIDs = c.callIDs[:0]
	c.seenCallIDs = make(map[string]struct{})
}

func (c *ResponsesReasoningCapture) addCallID(callID string) {
	callID = strings.TrimSpace(callID)
	if callID == "" {
		return
	}
	if _, exists := c.seenCallIDs[callID]; exists {
		return
	}
	c.seenCallIDs[callID] = struct{}{}
	c.callIDs = append(c.callIDs, callID)
}

func (c *ResponsesReasoningCapture) observeItem(item *dto.ResponsesOutput) {
	if item == nil {
		return
	}
	switch item.Type {
	case "reasoning":
		if text := responsesReasoningItemText(item); text != "" {
			c.reasoning.WriteString(text)
		}
	case "function_call", "custom_tool_call":
		c.addCallID(item.CallId)
	}
}

func (c *ResponsesReasoningCapture) ObserveEvent(event *dto.ResponsesStreamResponse) {
	if c == nil || !c.enabled || event == nil {
		return
	}
	switch event.Type {
	case "response.failed", "response.error", "error", "response.incomplete", "response.cancelled", "response.canceled":
		c.failed = true
	case "response.reasoning_text.delta", "response.reasoning_summary_text.delta":
		if event.Delta != "" {
			c.deltaReasoning.WriteString(event.Delta)
		}
	case dto.ResponsesOutputTypeItemDone:
		c.observeItem(event.Item)
	case "response.completed", "response.done":
		if event.Response != nil {
			if isResponsesResponseFailed(event.Response) {
				c.failed = true
			}
			if len(event.Response.Output) > 0 {
				if responsesOutputReasoningText(event.Response.Output) != "" {
					c.reasoning.Reset()
					c.deltaReasoning.Reset()
					for i := range event.Response.Output {
						c.observeItem(&event.Response.Output[i])
					}
				} else {
					for i := range event.Response.Output {
						if isResponsesToolCallItemType(event.Response.Output[i].Type) {
							c.addCallID(event.Response.Output[i].CallId)
						}
					}
				}
			}
		}
		c.completed = true
	}
}

func (c *ResponsesReasoningCapture) Finish() {
	if c == nil || !c.enabled || !c.completed || c.failed {
		return
	}
	if reasoningCaptureStreamFailed(c.info) {
		return
	}
	reasoning := c.reasoning.String()
	if reasoning == "" {
		reasoning = c.deltaReasoning.String()
	}
	if reasoning == "" || len(c.callIDs) == 0 {
		return
	}
	RememberReasoning(c.info, c.callIDs, reasoning, reasoningReplayModel(c.info))
}

// ReplayReasoningForChat fills missing reasoning_content on assistant tool
// call messages from the replay cache. Existing client-provided reasoning is
// never overwritten.
func replayReasoningForChat(info *relaycommon.RelayInfo, req *dto.GeneralOpenAIRequest, spaceFallback bool) bool {
	if req == nil {
		return false
	}
	changed := false
	for i := range req.Messages {
		msg := &req.Messages[i]
		if msg.Role != "assistant" || msg.GetReasoningContent() != "" {
			continue
		}
		callIDs := chatToolCallIDs(msg)
		if len(callIDs) == 0 {
			continue
		}
		if reasoning, ok := recallReasoning(info, callIDs); ok {
			msg.ReasoningContent = &reasoning
			reasoningReplayAuditFor(info).Replayed++
			changed = true
			continue
		}
		reasoningReplayAuditFor(info).Missed++
		if spaceFallback {
			space := " "
			msg.ReasoningContent = &space
			reasoningReplayAuditFor(info).Repaired++
			changed = true
		}
	}
	return changed
}

func ReplayReasoningForChat(info *relaycommon.RelayInfo, req *dto.GeneralOpenAIRequest) {
	if info == nil || info.SkipReasoningReplay || !ShouldReplayReasoning(info) || req == nil {
		return
	}
	replayReasoningForChat(info, req, reasoningReplayMissingFallbackIsSpace(model_setting.GetReasoningReplaySetting()))
}

// RepairMissingReasoningForChat is the error-driven repair path. It ignores the
// optional model-name allow-list and fills missing reasoning with a minimal
// placeholder when no cached reasoning is available.
func RepairMissingReasoningForChat(info *relaycommon.RelayInfo, req *dto.GeneralOpenAIRequest) bool {
	if !reasoningRepairEnabled(info) || req == nil {
		return false
	}
	return replayReasoningForChat(info, req, true)
}

// StripSyntheticReasoningForChat removes reasoning fields from assistant
// messages after an upstream explicitly rejects reasoning content.
func StripSyntheticReasoningForChat(info *relaycommon.RelayInfo, req *dto.GeneralOpenAIRequest) bool {
	if !reasoningRepairEnabled(info) || req == nil {
		return false
	}
	changed := false
	for i := range req.Messages {
		msg := &req.Messages[i]
		if msg.Role != "assistant" {
			continue
		}
		if msg.ReasoningContent != nil {
			msg.ReasoningContent = nil
			changed = true
		}
		if msg.Reasoning != nil {
			msg.Reasoning = nil
			changed = true
		}
	}
	if changed {
		info.SkipReasoningReplay = true
		reasoningReplayAuditFor(info).Repaired++
	}
	return changed
}

type responsesReplayItemMeta struct {
	Type   string `json:"type"`
	Role   string `json:"role"`
	CallID string `json:"call_id"`
}

func isResponsesAssistantStepItem(meta responsesReplayItemMeta) bool {
	switch meta.Type {
	case "reasoning", "function_call", "custom_tool_call":
		return true
	case "message", "":
		return meta.Role == "assistant"
	}
	return false
}

func responsesReasoningItemMapText(item map[string]any) string {
	if content, ok := item["content"].(string); ok && content != "" {
		return content
	}
	var contentText strings.Builder
	if content, ok := item["content"].([]any); ok {
		for _, rawPart := range content {
			part, ok := rawPart.(map[string]any)
			if !ok {
				continue
			}
			partType, _ := part["type"].(string)
			if partType != "reasoning_text" {
				continue
			}
			if text, _ := part["text"].(string); text != "" {
				contentText.WriteString(text)
			}
		}
	}
	if contentText.Len() > 0 {
		return contentText.String()
	}
	var summaryText strings.Builder
	if summary, ok := item["summary"].([]any); ok {
		for _, rawPart := range summary {
			part, ok := rawPart.(map[string]any)
			if !ok {
				continue
			}
			if text, _ := part["text"].(string); text != "" {
				summaryText.WriteString(text)
			}
		}
	}
	return summaryText.String()
}

func responsesReasoningItemHasProviderIdentity(item map[string]any) bool {
	for _, key := range []string{"id", "encrypted_content", "signature"} {
		if _, ok := item[key]; ok {
			return true
		}
	}
	return false
}

func responsesReasoningItemIsProviderIssued(raw json.RawMessage) bool {
	var item map[string]any
	if err := common.Unmarshal(raw, &item); err != nil {
		return false
	}
	return responsesReasoningItemHasProviderIdentity(item)
}

func normalizeResponsesReplayReasoningItem(raw json.RawMessage) (json.RawMessage, string, bool) {
	var item map[string]any
	if err := common.Unmarshal(raw, &item); err != nil {
		return raw, "", false
	}
	if responsesReasoningItemHasProviderIdentity(item) {
		return raw, responsesReasoningItemMapText(item), false
	}

	if content, ok := item["content"].(string); ok && content != "" {
		item["content"] = []any{map[string]any{"type": "reasoning_text", "text": content}}
		encoded, err := common.Marshal(item)
		if err != nil {
			return raw, content, false
		}
		return encoded, content, true
	}

	text := responsesReasoningItemMapText(item)
	if text == "" {
		return raw, "", false
	}
	if content, ok := item["content"].([]any); ok && len(content) > 0 {
		return raw, text, false
	}
	item["content"] = []any{map[string]any{"type": "reasoning_text", "text": text}}
	encoded, err := common.Marshal(item)
	if err != nil {
		return raw, text, false
	}
	return encoded, text, true
}

func buildResponsesReplayReasoningItem(text string) json.RawMessage {
	encoded, _ := common.Marshal(map[string]any{
		"type": "reasoning",
		"content": []any{
			map[string]any{"type": "reasoning_text", "text": text},
		},
	})
	return encoded
}

func processResponsesReplayStep(info *relaycommon.RelayInfo, step []json.RawMessage, metas []responsesReplayItemMeta, spaceFallback bool, allowSynthetic bool) ([]json.RawMessage, bool) {
	callIDs := make([]string, 0)
	for i := range metas {
		if !isResponsesToolCallItemType(metas[i].Type) {
			continue
		}
		if callID := strings.TrimSpace(metas[i].CallID); callID != "" {
			callIDs = append(callIDs, callID)
		}
	}
	if len(callIDs) == 0 {
		return step, false
	}

	items := make([]json.RawMessage, len(step))
	copy(items, step)
	changed := false
	validReasoningIdx := -1
	invalidReasoning := make(map[int]struct{})

	for i := range step {
		if metas[i].Type != "reasoning" {
			continue
		}
		if responsesReasoningItemIsProviderIssued(step[i]) {
			if validReasoningIdx == -1 {
				validReasoningIdx = i
			}
			continue
		}
		normalized, text, normalizedChanged := normalizeResponsesReplayReasoningItem(step[i])
		if normalizedChanged {
			items[i] = normalized
			changed = true
		}
		if text != "" && validReasoningIdx == -1 {
			validReasoningIdx = i
			continue
		}
		if text == "" {
			invalidReasoning[i] = struct{}{}
		}
	}

	if validReasoningIdx >= 0 {
		reordered := make([]json.RawMessage, 0, len(items))
		reordered = append(reordered, items[validReasoningIdx])
		if validReasoningIdx != 0 {
			changed = true
		}
		for i := range items {
			if i == validReasoningIdx {
				continue
			}
			if _, drop := invalidReasoning[i]; drop {
				changed = true
				continue
			}
			reordered = append(reordered, items[i])
		}
		return reordered, changed
	}

	if !allowSynthetic {
		reasoningReplayAuditFor(info).Missed++
		return items, changed
	}
	reasoning, found := recallReasoning(info, callIDs)
	if !found && !spaceFallback {
		reasoningReplayAuditFor(info).Missed++
		return items, changed
	}
	if found {
		reasoningReplayAuditFor(info).Replayed++
	} else {
		reasoningReplayAuditFor(info).Missed++
		reasoningReplayAuditFor(info).Repaired++
		reasoning = " "
	}

	cleaned := make([]json.RawMessage, 0, len(items)+1)
	cleaned = append(cleaned, buildResponsesReplayReasoningItem(reasoning))
	for i := range items {
		if _, drop := invalidReasoning[i]; drop {
			continue
		}
		cleaned = append(cleaned, items[i])
	}
	return cleaned, true
}

// ReplayReasoningForResponses fills missing reasoning input items for
// assistant tool-call steps from the replay cache. Existing valid reasoning
// items are preserved and ordered before the rest of the assistant step.
func replayReasoningForResponses(info *relaycommon.RelayInfo, req *dto.OpenAIResponsesRequest, spaceFallback bool, allowSynthetic bool) bool {
	if req == nil || len(req.Input) == 0 {
		return false
	}
	if common.GetJsonType(req.Input) != "array" {
		return false
	}
	var items []json.RawMessage
	if err := common.Unmarshal(req.Input, &items); err != nil {
		return false
	}
	metas := make([]responsesReplayItemMeta, len(items))
	for i := range items {
		_ = common.Unmarshal(items[i], &metas[i])
	}

	result := make([]json.RawMessage, 0, len(items))
	changed := false
	for i := 0; i < len(items); {
		if !isResponsesAssistantStepItem(metas[i]) {
			result = append(result, items[i])
			i++
			continue
		}
		end := i
		for end < len(items) && isResponsesAssistantStepItem(metas[end]) {
			end++
		}
		processed, stepChanged := processResponsesReplayStep(info, items[i:end], metas[i:end], spaceFallback, allowSynthetic)
		result = append(result, processed...)
		if stepChanged {
			changed = true
		}
		i = end
	}
	if !changed {
		return false
	}
	encoded, err := common.Marshal(result)
	if err != nil {
		return false
	}
	req.Input = encoded
	return true
}

func ReplayReasoningForResponses(info *relaycommon.RelayInfo, req *dto.OpenAIResponsesRequest) {
	if info == nil || info.SkipReasoningReplay || !ShouldReplayReasoning(info) || req == nil {
		return
	}
	replayReasoningForResponses(info, req, reasoningReplayMissingFallbackIsSpace(model_setting.GetReasoningReplaySetting()), channelAllowsSyntheticResponsesReasoning(info))
}

// RepairMissingReasoningForResponses is the error-driven repair path. It
// ignores the optional model-name allow-list and inserts a minimal placeholder
// when no cached reasoning is available.
func RepairMissingReasoningForResponses(info *relaycommon.RelayInfo, req *dto.OpenAIResponsesRequest) bool {
	if !reasoningRepairEnabled(info) || req == nil {
		return false
	}
	return replayReasoningForResponses(info, req, true, true)
}

// StripSyntheticReasoningForResponses removes gateway-synthesized reasoning
// items while preserving provider-issued items (identified by id, encrypted
// content, or signature). It is used when an upstream rejects synthetic items.
func StripSyntheticReasoningForResponses(info *relaycommon.RelayInfo, req *dto.OpenAIResponsesRequest) bool {
	if !reasoningRepairEnabled(info) || req == nil || len(req.Input) == 0 || common.GetJsonType(req.Input) != "array" {
		return false
	}
	var items []json.RawMessage
	if err := common.Unmarshal(req.Input, &items); err != nil {
		return false
	}
	result := make([]json.RawMessage, 0, len(items))
	changed := false
	for _, raw := range items {
		var item map[string]any
		if err := common.Unmarshal(raw, &item); err != nil {
			result = append(result, raw)
			continue
		}
		itemType, _ := item["type"].(string)
		if itemType == "reasoning" && !responsesReasoningItemHasProviderIdentity(item) {
			changed = true
			continue
		}
		result = append(result, raw)
	}
	if !changed {
		return false
	}
	encoded, err := common.Marshal(result)
	if err != nil {
		return false
	}
	req.Input = encoded
	info.SkipReasoningReplay = true
	reasoningReplayAuditFor(info).Repaired++
	return true
}

func claudeContentReasoningText(blocks []dto.ClaudeMediaMessage) string {
	var reasoning strings.Builder
	for i := range blocks {
		block := &blocks[i]
		if block.Type == "thinking" && block.Thinking != nil {
			reasoning.WriteString(*block.Thinking)
		}
	}
	return reasoning.String()
}

func claudeContentToolUseIDs(blocks []dto.ClaudeMediaMessage) []string {
	ids := make([]string, 0)
	for i := range blocks {
		block := &blocks[i]
		if block.Type != "tool_use" {
			continue
		}
		if id := strings.TrimSpace(block.Id); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func claudeThinkingReplayBlocks(blocks []dto.ClaudeMediaMessage) []ReasoningReplayThinkingBlock {
	result := make([]ReasoningReplayThinkingBlock, 0, len(blocks))
	for i := range blocks {
		block := &blocks[i]
		if block.Type != "thinking" || block.Thinking == nil || *block.Thinking == "" {
			continue
		}
		result = append(result, ReasoningReplayThinkingBlock{
			Text:      *block.Thinking,
			Signature: block.Signature,
		})
	}
	return result
}

func rememberClaudeReasoning(info *relaycommon.RelayInfo, callIDs []string, blocks []ReasoningReplayThinkingBlock, model string) int {
	if len(blocks) == 0 {
		return 0
	}
	var text strings.Builder
	filtered := make([]ReasoningReplayThinkingBlock, 0, len(blocks))
	for _, block := range blocks {
		if block.Text == "" {
			continue
		}
		text.WriteString(block.Text)
		filtered = append(filtered, block)
	}
	if len(filtered) == 0 {
		return 0
	}
	return rememberReasoningEntry(info, callIDs, ReasoningReplayEntry{
		Reasoning:      text.String(),
		ThinkingBlocks: filtered,
		Model:          model,
		CreatedAt:      time.Now().Unix(),
	})
}

func claudeThinkingMediaMessages(info *relaycommon.RelayInfo, entry ReasoningReplayEntry) []dto.ClaudeMediaMessage {
	allowUnsigned := channelAllowsUnsignedClaudeThinking(info)
	if len(entry.ThinkingBlocks) > 0 {
		blocks := make([]dto.ClaudeMediaMessage, 0, len(entry.ThinkingBlocks))
		for _, block := range entry.ThinkingBlocks {
			if block.Text == "" || (block.Signature == "" && !allowUnsigned) {
				continue
			}
			text := block.Text
			blocks = append(blocks, dto.ClaudeMediaMessage{
				Type:      "thinking",
				Thinking:  &text,
				Signature: block.Signature,
			})
		}
		return blocks
	}
	if allowUnsigned && entry.Reasoning != "" {
		text := entry.Reasoning
		return []dto.ClaudeMediaMessage{{
			Type:     "thinking",
			Thinking: &text,
		}}
	}
	return nil
}

func claudeContentHasUnsignedThinking(blocks []dto.ClaudeMediaMessage) bool {
	for i := range blocks {
		block := &blocks[i]
		if block.Type == "thinking" && block.Thinking != nil && *block.Thinking != "" && block.Signature == "" {
			return true
		}
	}
	return false
}

func claudeContentHasSignedThinking(blocks []dto.ClaudeMediaMessage) bool {
	for i := range blocks {
		block := &blocks[i]
		if block.Type == "thinking" && block.Thinking != nil && *block.Thinking != "" && block.Signature != "" {
			return true
		}
	}
	return false
}

// RememberReasoningFromClaudeResponse captures thinking blocks and tool_use
// ids from a non-streaming Claude Messages response.
func RememberReasoningFromClaudeResponse(info *relaycommon.RelayInfo, resp *dto.ClaudeResponse) {
	if !ShouldReplayReasoning(info) || resp == nil {
		return
	}
	if claudeErr := resp.GetClaudeError(); claudeErr != nil && claudeErr.Type != "" {
		return
	}
	blocks := claudeThinkingReplayBlocks(resp.Content)
	callIDs := claudeContentToolUseIDs(resp.Content)
	if len(blocks) == 0 || len(callIDs) == 0 {
		return
	}
	rememberClaudeReasoning(info, callIDs, blocks, reasoningReplayModel(info))
}

// ClaudeReasoningCapture accumulates thinking blocks (including signatures)
// and tool_use ids from a streaming Claude Messages response.
type ClaudeReasoningCapture struct {
	info         *relaycommon.RelayInfo
	enabled      bool
	blocks       []ReasoningReplayThinkingBlock
	blockIndexes map[int]int
	callIDs      []string
	seenCallIDs  map[string]struct{}
	completed    bool
	failed       bool
}

func NewClaudeReasoningCapture(info *relaycommon.RelayInfo) *ClaudeReasoningCapture {
	return &ClaudeReasoningCapture{
		info:         info,
		enabled:      ShouldReplayReasoning(info),
		blockIndexes: make(map[int]int),
		seenCallIDs:  make(map[string]struct{}),
	}
}

func (c *ClaudeReasoningCapture) addCallID(callID string) {
	callID = strings.TrimSpace(callID)
	if callID == "" {
		return
	}
	if _, exists := c.seenCallIDs[callID]; exists {
		return
	}
	c.seenCallIDs[callID] = struct{}{}
	c.callIDs = append(c.callIDs, callID)
}

func (c *ClaudeReasoningCapture) ensureBlock(index int) *ReasoningReplayThinkingBlock {
	if idx, ok := c.blockIndexes[index]; ok {
		return &c.blocks[idx]
	}
	c.blocks = append(c.blocks, ReasoningReplayThinkingBlock{})
	idx := len(c.blocks) - 1
	c.blockIndexes[index] = idx
	return &c.blocks[idx]
}

func (c *ClaudeReasoningCapture) ObserveEvent(event *dto.ClaudeResponse) {
	if c == nil || !c.enabled || event == nil {
		return
	}
	if claudeErr := event.GetClaudeError(); claudeErr != nil && claudeErr.Type != "" {
		c.failed = true
		return
	}
	switch event.Type {
	case "content_block_start":
		if event.ContentBlock == nil {
			return
		}
		switch event.ContentBlock.Type {
		case "thinking":
			block := c.ensureBlock(event.GetIndex())
			if event.ContentBlock.Thinking != nil {
				block.Text += *event.ContentBlock.Thinking
			}
			if event.ContentBlock.Signature != "" {
				block.Signature = event.ContentBlock.Signature
			}
		case "tool_use":
			c.addCallID(event.ContentBlock.Id)
		}
	case "content_block_delta":
		if event.Delta != nil {
			index := event.GetIndex()
			if event.Delta.Type == "thinking_delta" || event.Delta.Thinking != nil {
				if event.Delta.Thinking != nil {
					c.ensureBlock(index).Text += *event.Delta.Thinking
				}
			}
			if event.Delta.Signature != "" || event.Delta.Type == "signature_delta" {
				if event.Delta.Signature != "" {
					c.ensureBlock(index).Signature += event.Delta.Signature
				}
			}
		}
	case "message_stop":
		c.completed = true
	case "error":
		c.failed = true
	}
}

func (c *ClaudeReasoningCapture) ObserveRawEvent(data string) {
	if c == nil || !c.enabled {
		return
	}
	var event dto.ClaudeResponse
	if err := common.UnmarshalJsonStr(data, &event); err != nil {
		return
	}
	c.ObserveEvent(&event)
}

func (c *ClaudeReasoningCapture) Finish() {
	if c == nil || !c.enabled || !c.completed || c.failed {
		return
	}
	if reasoningCaptureStreamFailed(c.info) {
		return
	}
	if len(c.blocks) == 0 || len(c.callIDs) == 0 {
		return
	}
	rememberClaudeReasoning(c.info, c.callIDs, c.blocks, reasoningReplayModel(c.info))
}

// ReplayReasoningForClaude inserts missing thinking blocks on assistant tool
// use messages from the replay cache. Signed cached blocks are replayed
// unchanged; unsigned synthesis is limited to channels that accept it.
func replayReasoningForClaude(info *relaycommon.RelayInfo, req *dto.ClaudeRequest, spaceFallback bool) bool {
	if req == nil {
		return false
	}
	allowUnsigned := channelAllowsUnsignedClaudeThinking(info)
	changed := false
	for i := range req.Messages {
		msg := &req.Messages[i]
		if msg.Role != "assistant" {
			continue
		}
		blocks, err := msg.ParseContent()
		if err != nil || len(blocks) == 0 {
			continue
		}
		callIDs := claudeContentToolUseIDs(blocks)
		if len(callIDs) == 0 {
			continue
		}
		entry, _ := recallReasoningEntry(info, callIDs)
		replayBlocks := claudeThinkingMediaMessages(info, entry)
		if claudeContentReasoningText(blocks) != "" {
			if !claudeContentHasUnsignedThinking(blocks) || !claudeContentHasSignedThinking(replayBlocks) {
				continue
			}
			upgraded := make([]dto.ClaudeMediaMessage, 0, len(blocks)+len(replayBlocks))
			upgraded = append(upgraded, replayBlocks...)
			for _, block := range blocks {
				if block.Type == "thinking" && block.Signature == "" {
					continue
				}
				upgraded = append(upgraded, block)
			}
			msg.Content = upgraded
			reasoningReplayAuditFor(info).Replayed++
			changed = true
			continue
		}
		if len(replayBlocks) > 0 {
			msg.Content = append(replayBlocks, blocks...)
			reasoningReplayAuditFor(info).Replayed++
			changed = true
			continue
		}
		reasoningReplayAuditFor(info).Missed++
		if spaceFallback && allowUnsigned {
			space := " "
			thinking := dto.ClaudeMediaMessage{Type: "thinking", Thinking: &space}
			msg.Content = append([]dto.ClaudeMediaMessage{thinking}, blocks...)
			reasoningReplayAuditFor(info).Repaired++
			changed = true
		}
	}
	return changed
}

func ReplayReasoningForClaude(info *relaycommon.RelayInfo, req *dto.ClaudeRequest) {
	if info == nil || info.SkipReasoningReplay || !ShouldReplayReasoning(info) || req == nil {
		return
	}
	replayReasoningForClaude(info, req, reasoningReplayMissingFallbackIsSpace(model_setting.GetReasoningReplaySetting()))
}

// RepairMissingReasoningForClaude is the error-driven repair path. It ignores
// the optional model-name allow-list and replays signed cached blocks, or a
// minimal placeholder on channels that accept unsigned thinking.
func RepairMissingReasoningForClaude(info *relaycommon.RelayInfo, req *dto.ClaudeRequest) bool {
	if !reasoningRepairEnabled(info) || req == nil {
		return false
	}
	return replayReasoningForClaude(info, req, channelAllowsUnsignedClaudeThinking(info))
}

// StripUnsignedThinkingForClaude removes unsigned thinking blocks after an
// upstream rejects them, while preserving provider-signed blocks.
func StripUnsignedThinkingForClaude(info *relaycommon.RelayInfo, req *dto.ClaudeRequest) bool {
	if !reasoningRepairEnabled(info) || req == nil {
		return false
	}
	changed := false
	for i := range req.Messages {
		msg := &req.Messages[i]
		if msg.Role != "assistant" {
			continue
		}
		blocks, err := msg.ParseContent()
		if err != nil || len(blocks) == 0 {
			continue
		}
		kept := make([]dto.ClaudeMediaMessage, 0, len(blocks))
		msgChanged := false
		for _, block := range blocks {
			if block.Type == "thinking" && block.Signature == "" {
				msgChanged = true
				continue
			}
			kept = append(kept, block)
		}
		if !msgChanged {
			continue
		}
		if len(kept) == 0 {
			placeholder := "..."
			kept = append(kept, dto.ClaudeMediaMessage{Type: "text", Text: &placeholder})
		}
		msg.Content = kept
		changed = true
	}
	if changed {
		info.SkipReasoningReplay = true
		reasoningReplayAuditFor(info).Repaired++
	}
	return changed
}
