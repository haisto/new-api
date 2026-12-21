package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type channelModelCacheTestLog struct {
	ID           int    `gorm:"column:id;primaryKey"`
	CreatedAt    int64  `gorm:"column:created_at"`
	Type         int    `gorm:"column:type"`
	Username     string `gorm:"column:username"`
	ModelName    string `gorm:"column:model_name"`
	PromptTokens int    `gorm:"column:prompt_tokens"`
	ChannelID    int    `gorm:"column:channel_id"`
	Other        string `gorm:"column:other"`
}

func (channelModelCacheTestLog) TableName() string {
	return "logs"
}

type channelModelCacheTestChannel struct {
	ID   int    `gorm:"column:id;primaryKey"`
	Name string `gorm:"column:name"`
}

func (channelModelCacheTestChannel) TableName() string {
	return "channels"
}

func openChannelModelCacheStatsTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	previousDB, previousLogDB := DB, LOG_DB
	previousMainType, previousLogType := common.MainDatabaseType(), common.LogDatabaseType()
	previousMemoryCache := common.MemoryCacheEnabled

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&channelModelCacheTestLog{}, &channelModelCacheTestChannel{}))

	DB, LOG_DB = db, db
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	common.MemoryCacheEnabled = false
	t.Cleanup(func() {
		DB, LOG_DB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousMainType, previousLogType)
		common.MemoryCacheEnabled = previousMemoryCache
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

func createChannelModelCacheTestLog(t *testing.T, db *gorm.DB, log *channelModelCacheTestLog) {
	t.Helper()
	require.NoError(t, db.Create(log).Error)
}

func TestGetChannelModelCacheStats(t *testing.T) {
	db := openChannelModelCacheStatsTestDB(t)
	require.NoError(t, db.Create(&channelModelCacheTestChannel{ID: 1, Name: "Main Channel"}).Error)

	createChannelModelCacheTestLog(t, db, &channelModelCacheTestLog{CreatedAt: 1000, Type: LogTypeConsume, Username: "alice", ModelName: "request-a", PromptTokens: 1000, ChannelID: 1, Other: `{"upstream_model_name":"upstream-a","cache_tokens":800}`})
	createChannelModelCacheTestLog(t, db, &channelModelCacheTestLog{CreatedAt: 1100, Type: LogTypeConsume, Username: "alice", ModelName: "request-a", PromptTokens: 1000, ChannelID: 1, Other: `{"upstream_model_name":"upstream-a","cache_tokens":0}`})
	createChannelModelCacheTestLog(t, db, &channelModelCacheTestLog{CreatedAt: 1200, Type: LogTypeConsume, Username: "bob", ModelName: "request-b", PromptTokens: 2000, ChannelID: 2, Other: `{}`})
	createChannelModelCacheTestLog(t, db, &channelModelCacheTestLog{CreatedAt: 1300, Type: LogTypeConsume, Username: "bob", ModelName: "request-c", PromptTokens: 100, ChannelID: 3, Other: `{"cache_tokens":300}`})
	createChannelModelCacheTestLog(t, db, &channelModelCacheTestLog{CreatedAt: 1400, Type: LogTypeConsume, Username: "alice", ModelName: "request-d", PromptTokens: 500, ChannelID: 1, Other: ``})
	// Excluded rows: no prompt tokens, non-consume type, outside time range.
	createChannelModelCacheTestLog(t, db, &channelModelCacheTestLog{CreatedAt: 1500, Type: LogTypeConsume, Username: "alice", ModelName: "ignored-zero", PromptTokens: 0, ChannelID: 1, Other: `{"cache_tokens":100}`})
	createChannelModelCacheTestLog(t, db, &channelModelCacheTestLog{CreatedAt: 1500, Type: LogTypeTopup, Username: "alice", ModelName: "ignored-type", PromptTokens: 1000, ChannelID: 1, Other: `{"cache_tokens":100}`})
	createChannelModelCacheTestLog(t, db, &channelModelCacheTestLog{CreatedAt: 500, Type: LogTypeConsume, Username: "alice", ModelName: "ignored-range", PromptTokens: 1000, ChannelID: 1, Other: `{"cache_tokens":100}`})

	rows, err := GetChannelModelCacheStats(900, 2000, "")
	require.NoError(t, err)
	require.Len(t, rows, 4)

	assert.Equal(t, 3, rows[0].ChannelID)
	assert.Equal(t, "request-c", rows[0].UpstreamModel)
	assert.Equal(t, int64(1), rows[0].Requests)
	assert.Equal(t, int64(300), rows[0].CacheTokens)
	assert.Equal(t, int64(1), rows[0].CachedRequests)
	assert.Equal(t, 100.0, rows[0].TokenHitRatePct)
	assert.Equal(t, 100.0, rows[0].RequestHitRatePct)
	assert.Empty(t, rows[0].ChannelName)

	assert.Equal(t, 1, rows[1].ChannelID)
	assert.Equal(t, "Main Channel", rows[1].ChannelName)
	assert.Equal(t, "upstream-a", rows[1].UpstreamModel)
	assert.Equal(t, int64(2), rows[1].Requests)
	assert.Equal(t, int64(2000), rows[1].PromptTokens)
	assert.Equal(t, int64(800), rows[1].CacheTokens)
	assert.Equal(t, int64(1), rows[1].CachedRequests)
	assert.Equal(t, 40.0, rows[1].TokenHitRatePct)
	assert.Equal(t, 50.0, rows[1].RequestHitRatePct)

	assert.Equal(t, "request-d", rows[2].UpstreamModel)
	assert.Equal(t, 0.0, rows[2].TokenHitRatePct)
	assert.Equal(t, 0.0, rows[2].RequestHitRatePct)

	assert.Equal(t, "request-b", rows[3].UpstreamModel)
	assert.Empty(t, rows[3].ChannelName)

	filtered, err := GetChannelModelCacheStats(900, 2000, "alice")
	require.NoError(t, err)
	require.Len(t, filtered, 2)
	assert.Equal(t, "upstream-a", filtered[0].UpstreamModel)
	assert.Equal(t, "request-d", filtered[1].UpstreamModel)

	empty, err := GetChannelModelCacheStats(3000, 4000, "")
	require.NoError(t, err)
	assert.Empty(t, empty)
}
