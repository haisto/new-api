package service

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestGetPreferredChannelByAffinity_IncludeUserID(t *testing.T) {
	gin.SetMode(gin.TestMode)

	rule := operation_setting.ChannelAffinityRule{
		Name:       "user-affinity",
		ModelRegex: []string{"^gpt-.*$"},
		PathRegex:  []string{"/v1/responses"},
		KeySources: []operation_setting.ChannelAffinityKeySource{
			{Type: "request_header", Key: "X-Affinity-Key"},
		},
		IncludeRuleName: true,
	}
	affinityValue := fmt.Sprintf("user-hit-%d", time.Now().UnixNano())

	withoutUserA := buildChannelAffinityCacheKeySuffix(rule, "gpt-5", "default", 101, affinityValue)
	withoutUserB := buildChannelAffinityCacheKeySuffix(rule, "gpt-5", "default", 202, affinityValue)
	require.Equal(t, withoutUserA, withoutUserB, "disabled user scope must keep the existing cache key")

	rule.IncludeUserID = true
	userAKey := buildChannelAffinityCacheKeySuffix(rule, "gpt-5", "default", 101, affinityValue)
	userBKey := buildChannelAffinityCacheKeySuffix(rule, "gpt-5", "default", 202, affinityValue)
	noUserKey := buildChannelAffinityCacheKeySuffix(rule, "gpt-5", "default", 0, affinityValue)
	require.NotEqual(t, userAKey, userBKey)
	require.Equal(t, withoutUserA, noUserKey, "a missing user ID must keep the existing cache key")

	cache := getChannelAffinityCache()
	require.NoError(t, cache.SetWithTTL(userAKey, 9528, time.Minute))
	t.Cleanup(func() {
		_, _ = cache.DeleteMany([]string{userAKey, userBKey})
	})

	setting := operation_setting.GetChannelAffinitySetting()
	originalRules := setting.Rules
	setting.Rules = append([]operation_setting.ChannelAffinityRule{rule}, originalRules...)
	t.Cleanup(func() {
		setting.Rules = originalRules
	})

	newContext := func(userID int) *gin.Context {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
		ctx.Request.Header.Set("X-Affinity-Key", affinityValue)
		if userID > 0 {
			common.SetContextKey(ctx, constant.ContextKeyUserId, userID)
		}
		return ctx
	}

	channelID, found := GetPreferredChannelByAffinity(newContext(101), "gpt-5", "default")
	require.True(t, found)
	require.Equal(t, 9528, channelID)

	channelID, found = GetPreferredChannelByAffinity(newContext(202), "gpt-5", "default")
	require.False(t, found, "another user must not reuse the cached channel")
	require.Zero(t, channelID)

	require.NoError(t, cache.SetWithTTL(userBKey, 9529, time.Minute))
	channelID, found = GetPreferredChannelByAffinity(newContext(202), "gpt-5", "default")
	require.True(t, found)
	require.Equal(t, 9529, channelID)
	require.Equal(t, 2, GetChannelAffinityCacheStats().ByRuleName["user-affinity"])

	_, found = GetPreferredChannelByAffinity(newContext(0), "gpt-5", "default")
	require.False(t, found)
}
