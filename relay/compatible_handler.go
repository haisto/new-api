package relay

import (
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relay/requestplugin"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/samber/lo"

	"github.com/gin-gonic/gin"
)

func TextHelper(c *gin.Context, info *relaycommon.RelayInfo) (newAPIError *types.NewAPIError) {
	info.InitChannelMeta(c)

	textReq, ok := info.Request.(*dto.GeneralOpenAIRequest)
	if !ok {
		return types.NewErrorWithStatusCode(fmt.Errorf("invalid request type, expected dto.GeneralOpenAIRequest, got %T", info.Request), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}

	request, err := common.DeepCopy(textReq)
	if err != nil {
		return types.NewError(fmt.Errorf("failed to copy request to GeneralOpenAIRequest: %w", err), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}

	if request.WebSearchOptions != nil {
		c.Set("chat_completion_web_search_context_size", request.WebSearchOptions.SearchContextSize)
	}

	err = helper.ModelMappedHelper(c, info, request)
	if err != nil {
		return types.NewError(err, types.ErrorCodeChannelModelMappedError, types.ErrOptionWithSkipRetry())
	}
	if err := helper.ApplyReasoningModelSuffix(c, info, request); err != nil {
		return newConvertRequestFailedError(c, info, err)
	}
	service.ReplayReasoningForChat(info, request)

	includeUsage := true
	// 判断用户是否需要返回使用情况
	if request.StreamOptions != nil {
		includeUsage = request.StreamOptions.IncludeUsage
	}

	// 如果不支持StreamOptions，将StreamOptions设置为nil
	if !info.SupportStreamOptions || !lo.FromPtrOr(request.Stream, false) {
		request.StreamOptions = nil
	} else {
		// 如果支持StreamOptions，且请求中没有设置StreamOptions，根据配置文件设置StreamOptions
		if constant.ForceStreamOption {
			request.StreamOptions = &dto.StreamOptions{
				IncludeUsage: true,
			}
		}
	}

	info.ShouldIncludeUsage = includeUsage

	adaptor := GetAdaptor(info.ApiType)
	if adaptor == nil {
		return types.NewError(fmt.Errorf("invalid api type: %d", info.ApiType), types.ErrorCodeInvalidApiType, types.ErrOptionWithSkipRetry())
	}
	adaptor.Init(info)

	usePassThrough := info.UsePassThroughBody()
	if info.RelayMode == relayconstant.RelayModeChatCompletions &&
		!usePassThrough &&
		!info.RouteDisablesPassThrough &&
		service.ShouldChatCompletionsUseResponsesGlobal(info.ChannelId, info.ChannelType, info.OriginModelName) {
		applySystemPromptIfNeeded(c, info, request)
		usage, newApiErr := textRequestViaResponses(c, info, adaptor, request)
		if newApiErr != nil {
			return newApiErr
		}

		var containAudioTokens = usage.CompletionTokenDetails.AudioTokens > 0 || usage.PromptTokensDetails.AudioTokens > 0
		var containsAudioRatios = ratio_setting.ContainsAudioRatio(info.OriginModelName) || ratio_setting.ContainsAudioCompletionRatio(info.OriginModelName)

		if containAudioTokens && containsAudioRatios {
			service.PostAudioConsumeQuota(c, info, usage, nil)
		} else {
			service.PostTextConsumeQuota(c, info, usage, nil)
		}
		return nil
	}

	statusCodeMappingStr := c.GetString("status_code_mapping")
	send := func() (*http.Response, *types.NewAPIError, string) {
		var requestBody io.Reader
		if usePassThrough {
			storage, err := common.GetBodyStorage(c)
			if err != nil {
				return nil, types.NewErrorWithStatusCode(err, types.ErrorCodeReadRequestBodyFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry()), ""
			}
			if common.DebugEnabled {
				if debugBytes, bErr := storage.Bytes(); bErr == nil {
					logger.LogDebug(c, "requestBody: %s", debugBytes)
				}
			}
			if apiErr := requestplugin.PassThrough(c, info, storage); apiErr != nil {
				return nil, apiErr, ""
			}
			requestBody = common.NewReplayableBodyReader(storage)
		} else {
			convertedRequest, err := adaptor.ConvertOpenAIRequest(c, info, request)
			if err != nil {
				return nil, newConvertRequestFailedError(c, info, err), ""
			}
			convertedRequest = applyReasoningReplayToConvertedRequest(info, convertedRequest)
			relaycommon.AppendRequestConversionFromRequest(info, convertedRequest)

			if req, ok := convertedRequest.(*dto.GeneralOpenAIRequest); ok {
				applySystemPromptIfNeeded(c, info, req)
			}

			jsonData, err := common.Marshal(convertedRequest)
			if err != nil {
				return nil, types.NewError(err, types.ErrorCodeJsonMarshalFailed, types.ErrOptionWithSkipRetry()), ""
			}

			// remove disabled fields for OpenAI API
			jsonData, err = relaycommon.RemoveDisabledFieldsForAttempt(jsonData, info)
			if err != nil {
				return nil, types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry()), ""
			}

			var apiErr *types.NewAPIError
			if jsonData, apiErr = requestplugin.Outbound(c, info, jsonData); apiErr != nil {
				return nil, apiErr, ""
			}
			// apply param override
			if len(info.ParamOverride) > 0 {
				jsonData, err = relaycommon.ApplyParamOverrideWithRelayInfo(jsonData, info)
				if err != nil {
					return nil, newAPIErrorFromParamOverride(err), ""
				}
			}
			if jsonData, apiErr = finalizeTextRequest(c, info, adaptor, jsonData); apiErr != nil {
				return nil, apiErr, ""
			}

			logger.LogDebug(c, "text request body: %s", jsonData)

			body, closer, err := relaycommon.NewOutboundJSONBody(jsonData)
			if err != nil {
				return nil, types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry()), ""
			}
			defer closer.Close()
			jsonData = nil
			requestBody = body
		}

		resp, err := adaptor.DoRequest(c, info, requestBody)
		if err != nil {
			return nil, types.NewOpenAIError(err, types.ErrorCodeDoRequestFailed, http.StatusInternalServerError), ""
		}
		if resp == nil {
			return nil, nil, ""
		}
		httpResp := resp.(*http.Response)
		info.IsStream = info.IsStream || strings.HasPrefix(httpResp.Header.Get("Content-Type"), "text/event-stream")
		if httpResp.StatusCode != http.StatusOK {
			apiErr, errorBody := service.RelayErrorHandlerForRetry(c.Request.Context(), httpResp)
			return nil, apiErr, errorBody
		}
		return httpResp, nil, ""
	}

	httpResp, newApiErr := sendWithReasoningRecovery(send,
		func() bool {
			return service.RepairMissingReasoningForChat(info, request)
		},
		func() bool {
			return service.StripSyntheticReasoningForChat(info, request)
		},
	)
	if newApiErr != nil {
		service.ResetStatusCode(newApiErr, statusCodeMappingStr)
		return newApiErr
	}

	usage, newApiErr := adaptor.DoResponse(c, httpResp, info)
	if newApiErr == nil {
		newApiErr = WaiveEmptyStreamFailure(c, info)
	}
	if newApiErr != nil {
		// reset status code 重置状态码
		service.ResetStatusCode(newApiErr, statusCodeMappingStr)
		return newApiErr
	}

	consumeChatQuota(c, info, usage.(*dto.Usage))
	return nil
}

// doTextRequest handles a single upstream attempt for the standard text
// handlers. Only transport and protocol errors participate in retries.
func doTextRequest(c *gin.Context, info *relaycommon.RelayInfo, adaptor channel.Adaptor, body io.Reader) (*dto.Usage, *types.NewAPIError) {
	raw, err := adaptor.DoRequest(c, info, body)
	if err != nil {
		if info.RelayFormat == types.RelayFormatGemini {
			logger.LogError(c, common.LogText("Do gemini request failed: %s", err.Error()))
		}
		return nil, types.NewOpenAIError(err, types.ErrorCodeDoRequestFailed, http.StatusInternalServerError)
	}
	statusCodeMapping := c.GetString("status_code_mapping")
	// SDK-backed adaptors can handle the request entirely in DoResponse.
	resp, _ := raw.(*http.Response)
	if resp != nil {
		if info.RelayMode != relayconstant.RelayModeResponses && info.RelayMode != relayconstant.RelayModeResponsesCompact {
			info.IsStream = info.IsStream || strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream")
		}
		if resp.StatusCode != http.StatusOK {
			apiErr := service.RelayErrorHandler(c.Request.Context(), resp, false)
			service.ResetStatusCode(apiErr, statusCodeMapping)
			return nil, apiErr
		}
	}
	result, apiErr := adaptor.DoResponse(c, resp, info)
	if apiErr == nil {
		apiErr = WaiveEmptyStreamFailure(c, info)
	}
	if apiErr != nil {
		service.ResetStatusCode(apiErr, statusCodeMapping)
		return nil, apiErr
	}
	return result.(*dto.Usage), nil
}

// consumeChatQuota 只选择文本或音频计价方式。即使没有输出也要继续结算，
// 由 service.settleUsageQuota 统一决定实际扣款并处理预扣额度。
func consumeChatQuota(c *gin.Context, info *relaycommon.RelayInfo, usage *dto.Usage) {
	hasAudio := usage.CompletionTokenDetails.AudioTokens > 0 || usage.PromptTokensDetails.AudioTokens > 0
	if hasAudio && (ratio_setting.ContainsAudioRatio(info.OriginModelName) || ratio_setting.ContainsAudioCompletionRatio(info.OriginModelName)) {
		service.PostAudioConsumeQuota(c, info, usage, nil)
		return
	}
	service.PostTextConsumeQuota(c, info, usage, nil)
}
