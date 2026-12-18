package relay

import (
	"net/http"
	"strings"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
)

func reasoningErrorText(apiErr *types.NewAPIError, bodies []string) string {
	if apiErr == nil {
		return ""
	}
	var builder strings.Builder
	builder.WriteString(apiErr.Error())
	for _, body := range bodies {
		if body == "" {
			continue
		}
		builder.WriteString("\n")
		builder.WriteString(body)
	}
	return strings.ToLower(builder.String())
}

func reasoningMessageContains(message, word string) bool {
	// Common error envelopes use "invalid_request_error" as a type; that must
	// not make a genuine missing-reasoning error look like an invalid payload.
	cleaned := strings.ReplaceAll(message, "invalid_request_error", "")
	return strings.Contains(cleaned, word)
}

func reasoningErrorStatusAllowed(apiErr *types.NewAPIError) bool {
	if apiErr == nil {
		return false
	}
	return apiErr.StatusCode == http.StatusBadRequest || apiErr.StatusCode == http.StatusUnprocessableEntity
}

// isMissingReasoningError reports whether an upstream 400/422 error says that
// prior reasoning/thinking content must be passed back. It intentionally does
// not depend on a model name: the upstream error itself is the signal.
func isMissingReasoningError(apiErr *types.NewAPIError, bodies ...string) bool {
	if !reasoningErrorStatusAllowed(apiErr) {
		return false
	}
	message := reasoningErrorText(apiErr, bodies)
	if message == "" {
		return false
	}
	if strings.Contains(message, "reasoning_text") || strings.Contains(message, "reasoning_content") {
		if strings.Contains(message, "signature") ||
			strings.Contains(message, "unsupported") || strings.Contains(message, "not allowed") ||
			reasoningMessageContains(message, "invalid") {
			return false
		}
		return true
	}
	if !strings.Contains(message, "reasoning") && !strings.Contains(message, "thinking") {
		return false
	}
	if strings.Contains(message, "must be passed back") ||
		strings.Contains(message, "must be passed") ||
		strings.Contains(message, "has to be passed") ||
		strings.Contains(message, "needs to be passed") ||
		strings.Contains(message, "should be passed back") ||
		strings.Contains(message, "cannot be empty") ||
		strings.Contains(message, "cannot be blank") {
		return true
	}
	if strings.Contains(message, "reasoning is required") ||
		strings.Contains(message, "reasoning content is required") ||
		strings.Contains(message, "reasoning text is required") ||
		strings.Contains(message, "reasoning is missing") ||
		strings.Contains(message, "reasoning content is missing") ||
		strings.Contains(message, "reasoning text is missing") {
		return true
	}
	if strings.Contains(message, "thinking block is missing") ||
		strings.Contains(message, "thinking block is required") ||
		strings.Contains(message, "thinking is required") ||
		strings.Contains(message, "thinking block cannot be empty") ||
		strings.Contains(message, "thinking block cannot be blank") ||
		strings.Contains(message, "thinking cannot be empty") ||
		strings.Contains(message, "thinking cannot be blank") {
		return true
	}
	return false
}

// isInvalidReasoningError reports whether an upstream rejected a reasoning or
// thinking payload as invalid/unsupported (for example an unsigned Claude
// thinking block or a gateway-synthesized Responses reasoning item).
func isInvalidReasoningError(apiErr *types.NewAPIError, bodies ...string) bool {
	if !reasoningErrorStatusAllowed(apiErr) {
		return false
	}
	message := reasoningErrorText(apiErr, bodies)
	if message == "" || (!strings.Contains(message, "reasoning") && !strings.Contains(message, "thinking")) {
		return false
	}
	if strings.Contains(message, "signature") {
		return true
	}
	for _, word := range []string{
		"invalid", "unsupported", "not allowed", "unexpected", "unrecognized",
		"unknown parameter", "cannot be modified", "must be preserved",
	} {
		if strings.Contains(message, word) {
			return true
		}
	}
	if strings.Contains(message, "reasoning") &&
		(strings.Contains(message, "encrypted_content") ||
			strings.Contains(message, "reasoning item id") ||
			strings.Contains(message, "reasoning id") ||
			strings.Contains(message, "reasoning.id")) &&
		(strings.Contains(message, "required") || strings.Contains(message, "missing")) {
		return true
	}
	return false
}

// sendWithReasoningRecovery executes send and, when the upstream rejects the
// request because prior reasoning is missing or invalid, repairs the parsed
// request once and resends it to the same upstream. The optional body is the
// raw error body for classification; it is never exposed to the client.
func sendWithReasoningRecovery(
	send func() (*http.Response, *types.NewAPIError, string),
	repairMissing func() bool,
	repairInvalid func() bool,
) (*http.Response, *types.NewAPIError) {
	resp, apiErr, body := send()
	if apiErr == nil {
		return resp, nil
	}
	if isMissingReasoningError(apiErr, body) && repairMissing != nil && repairMissing() {
		resp, apiErr, _ = send()
		return resp, apiErr
	}
	if isInvalidReasoningError(apiErr, body) && repairInvalid != nil && repairInvalid() {
		resp, apiErr, _ = send()
		return resp, apiErr
	}
	return nil, apiErr
}

// applyReasoningReplayToConvertedRequest injects cached signed Claude thinking
// blocks after a Chat/Responses request has been converted to Claude Messages.
func applyReasoningReplayToConvertedRequest(info *relaycommon.RelayInfo, convertedRequest any) any {
	switch req := convertedRequest.(type) {
	case *dto.ClaudeRequest:
		service.ReplayReasoningForClaude(info, req)
	case dto.ClaudeRequest:
		service.ReplayReasoningForClaude(info, &req)
		return req
	}
	return convertedRequest
}

// sendWithReasoningRepair executes send and, when the upstream rejects the
// request because prior reasoning is missing, repairs the parsed request once
// and resends it to the same upstream.
func sendWithReasoningRepair(send func() (*http.Response, *types.NewAPIError), repair func() bool) (*http.Response, *types.NewAPIError) {
	wrapped := func() (*http.Response, *types.NewAPIError, string) {
		resp, apiErr := send()
		return resp, apiErr, ""
	}
	return sendWithReasoningRecovery(wrapped, repair, nil)
}
