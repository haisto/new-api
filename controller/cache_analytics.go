package controller

import (
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

func GetChannelModelCacheStats(c *gin.Context) {
	startTimestamp, err := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	if err != nil || startTimestamp <= 0 {
		common.ApiErrorMsg(c, "invalid start_timestamp")
		return
	}
	endTimestamp, err := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	if err != nil || endTimestamp <= 0 {
		common.ApiErrorMsg(c, "invalid end_timestamp")
		return
	}
	if endTimestamp < startTimestamp {
		common.ApiErrorMsg(c, "invalid time range")
		return
	}

	limitedStart, err := limitLogTimeRange(startTimestamp, endTimestamp)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if now := common.GetTimestamp(); endTimestamp > now {
		endTimestamp = now
	}

	stats, err := model.GetChannelModelCacheStats(limitedStart, endTimestamp, c.Query("username"))
	if err != nil {
		common.SysError(common.LogText("failed to query channel model cache stats: %s", err.Error()))
		common.ApiErrorT(c, "Failed to query statistics")
		return
	}
	common.ApiSuccess(c, stats)
}
