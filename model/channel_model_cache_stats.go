package model

import (
	"fmt"
	"math"
	"sort"

	"github.com/QuantumNous/new-api/common"
)

type ChannelModelCacheStat struct {
	ChannelID         int     `json:"channel_id" gorm:"column:channel_id"`
	ChannelName       string  `json:"channel_name" gorm:"-"`
	UpstreamModel     string  `json:"upstream_model" gorm:"column:upstream_model"`
	Requests          int64   `json:"requests" gorm:"column:requests"`
	PromptTokens      int64   `json:"prompt_tokens" gorm:"column:prompt_tokens"`
	CacheTokens       int64   `json:"cache_tokens" gorm:"column:cache_tokens"`
	CachedRequests    int64   `json:"cached_requests" gorm:"column:cached_requests"`
	TokenHitRatePct   float64 `json:"token_hit_rate_pct" gorm:"-"`
	RequestHitRatePct float64 `json:"request_hit_rate_pct" gorm:"-"`
}

func GetChannelModelCacheStats(startTime int64, endTime int64, username string) ([]*ChannelModelCacheStat, error) {
	modelExpr := channelModelCacheModelExpr()
	cacheTokensExpr := channelModelCacheIntExpr("cache_tokens")
	selectClause := fmt.Sprintf(
		"logs.channel_id AS channel_id, %s AS upstream_model, COUNT(*) AS requests, COALESCE(SUM(logs.prompt_tokens), 0) AS prompt_tokens, COALESCE(SUM(%s), 0) AS cache_tokens, COALESCE(SUM(CASE WHEN %s > 0 THEN 1 ELSE 0 END), 0) AS cached_requests",
		modelExpr,
		cacheTokensExpr,
		cacheTokensExpr,
	)

	query := LOG_DB.Table("logs").
		Select(selectClause).
		Where("logs.type = ?", LogTypeConsume).
		Where("logs.prompt_tokens > 0")
	if startTime > 0 {
		query = query.Where("logs.created_at >= ?", startTime)
	}
	if endTime > 0 {
		query = query.Where("logs.created_at <= ?", endTime)
	}
	if username != "" {
		query = query.Where("logs.username = ?", username)
	}

	rows := make([]*ChannelModelCacheStat, 0)
	if err := query.Group("logs.channel_id").Group(modelExpr).Scan(&rows).Error; err != nil {
		return nil, err
	}

	for _, row := range rows {
		row.TokenHitRatePct = calculateCacheHitRatePct(row.CacheTokens, row.PromptTokens)
		row.RequestHitRatePct = calculateCacheHitRatePct(row.CachedRequests, row.Requests)
	}

	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].TokenHitRatePct != rows[j].TokenHitRatePct {
			return rows[i].TokenHitRatePct > rows[j].TokenHitRatePct
		}
		if rows[i].ChannelID != rows[j].ChannelID {
			return rows[i].ChannelID < rows[j].ChannelID
		}
		if rows[i].PromptTokens != rows[j].PromptTokens {
			return rows[i].PromptTokens > rows[j].PromptTokens
		}
		return rows[i].UpstreamModel < rows[j].UpstreamModel
	})

	if err := fillChannelModelCacheStatNames(rows); err != nil {
		return rows, err
	}
	return rows, nil
}

func channelModelCacheModelExpr() string {
	upstream := channelModelCacheStringExpr("upstream_model_name")
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		return fmt.Sprintf("if(%s != '', %s, logs.model_name)", upstream, upstream)
	}
	return fmt.Sprintf("COALESCE(NULLIF(%s, ''), logs.model_name)", upstream)
}

func channelModelCacheStringExpr(key string) string {
	switch {
	case common.UsingLogDatabase(common.DatabaseTypeClickHouse):
		return fmt.Sprintf("if(logs.other = '', '', JSONExtractString(logs.other, '%s'))", key)
	case common.UsingLogDatabase(common.DatabaseTypeMySQL):
		return fmt.Sprintf("CASE WHEN JSON_VALID(logs.other) THEN COALESCE(JSON_UNQUOTE(JSON_EXTRACT(logs.other, '$.%s')), '') ELSE '' END", key)
	case common.UsingLogDatabase(common.DatabaseTypePostgreSQL):
		return fmt.Sprintf("CASE WHEN logs.other IS NOT NULL AND logs.other <> '' THEN COALESCE((logs.other::jsonb) ->> '%s', '') ELSE '' END", key)
	default:
		return fmt.Sprintf("CASE WHEN json_valid(logs.other) THEN COALESCE(CAST(json_extract(logs.other, '$.%s') AS TEXT), '') ELSE '' END", key)
	}
}

func channelModelCacheIntExpr(key string) string {
	switch {
	case common.UsingLogDatabase(common.DatabaseTypeClickHouse):
		return fmt.Sprintf("if(logs.other = '', 0, JSONExtractInt(logs.other, '%s'))", key)
	case common.UsingLogDatabase(common.DatabaseTypeMySQL):
		return fmt.Sprintf("CASE WHEN JSON_VALID(logs.other) THEN COALESCE(CAST(JSON_UNQUOTE(JSON_EXTRACT(logs.other, '$.%s')) AS SIGNED), 0) ELSE 0 END", key)
	case common.UsingLogDatabase(common.DatabaseTypePostgreSQL):
		return fmt.Sprintf("CASE WHEN logs.other IS NOT NULL AND logs.other <> '' THEN COALESCE(NULLIF((logs.other::jsonb) ->> '%s', '')::bigint, 0) ELSE 0 END", key)
	default:
		return fmt.Sprintf("CASE WHEN json_valid(logs.other) THEN COALESCE(CAST(json_extract(logs.other, '$.%s') AS INTEGER), 0) ELSE 0 END", key)
	}
}

func calculateCacheHitRatePct(part int64, total int64) float64 {
	if total <= 0 || part <= 0 {
		return 0
	}
	rate := float64(part) / float64(total) * 100
	if rate > 100 {
		rate = 100
	}
	return math.Round(rate*10000) / 10000
}

func fillChannelModelCacheStatNames(rows []*ChannelModelCacheStat) error {
	channelIDs := make([]int, 0)
	seen := make(map[int]struct{})
	for _, row := range rows {
		if row.ChannelID <= 0 {
			continue
		}
		if _, ok := seen[row.ChannelID]; ok {
			continue
		}
		seen[row.ChannelID] = struct{}{}
		channelIDs = append(channelIDs, row.ChannelID)
	}
	if len(channelIDs) == 0 {
		return nil
	}

	channelNameByID := make(map[int]string, len(channelIDs))
	if common.MemoryCacheEnabled {
		for _, channelID := range channelIDs {
			if channel, err := CacheGetChannel(channelID); err == nil && channel != nil {
				channelNameByID[channelID] = channel.Name
			}
		}
	} else {
		var channels []struct {
			Id   int    `gorm:"column:id"`
			Name string `gorm:"column:name"`
		}
		if err := DB.Table("channels").Select("id, name").Where("id IN ?", channelIDs).Find(&channels).Error; err != nil {
			return err
		}
		for _, channel := range channels {
			channelNameByID[channel.Id] = channel.Name
		}
	}
	for _, row := range rows {
		if name := channelNameByID[row.ChannelID]; name != "" {
			row.ChannelName = name
		}
	}
	return nil
}
