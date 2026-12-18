package model_setting

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/config"
)

// ReasoningReplaySetting controls the gateway-side cache that remembers
// upstream reasoning content for tool calls and replays it when a client
// omits it on a later turn (for example after switching channels).
type ReasoningReplaySetting struct {
	Enabled bool `json:"enabled"`
	// ModelPatterns is an optional regex allow-list. Empty means every model is
	// eligible, because model IDs may be aliases or custom names that do not
	// contain the upstream provider name.
	ModelPatterns    []string `json:"model_patterns"`
	TTLSeconds       int      `json:"ttl_seconds"`
	MaxEntries       int      `json:"max_entries"`
	MaxCharsPerEntry int      `json:"max_chars_per_entry"`
	MissingFallback  string   `json:"missing_fallback"`
}

var defaultReasoningReplaySetting = ReasoningReplaySetting{
	Enabled:          true,
	ModelPatterns:    nil,
	TTLSeconds:       21600,
	MaxEntries:       4096,
	MaxCharsPerEntry: 1048576,
	MissingFallback:  "pass",
}

var reasoningReplaySetting = defaultReasoningReplaySetting

func init() {
	config.GlobalConfig.Register("reasoning_replay", &reasoningReplaySetting)
}

func GetReasoningReplaySetting() *ReasoningReplaySetting {
	return &reasoningReplaySetting
}

// ValidateReasoningReplayOption validates an option update before it is
// persisted or applied to the live setting.
func ValidateReasoningReplayOption(key, value string) error {
	switch key {
	case "reasoning_replay.enabled":
		if _, err := strconv.ParseBool(value); err != nil {
			return fmt.Errorf("reasoning_replay.enabled must be a boolean: %w", err)
		}
	case "reasoning_replay.ttl_seconds":
		n, err := strconv.Atoi(value)
		if err != nil || n <= 0 {
			return fmt.Errorf("reasoning_replay.ttl_seconds must be a positive integer")
		}
	case "reasoning_replay.max_entries":
		n, err := strconv.Atoi(value)
		if err != nil || n <= 0 {
			return fmt.Errorf("reasoning_replay.max_entries must be a positive integer")
		}
	case "reasoning_replay.max_chars_per_entry":
		n, err := strconv.Atoi(value)
		if err != nil || n <= 0 {
			return fmt.Errorf("reasoning_replay.max_chars_per_entry must be a positive integer")
		}
	case "reasoning_replay.missing_fallback":
		v := strings.ToLower(strings.TrimSpace(value))
		if v != "pass" && v != "space" {
			return fmt.Errorf("reasoning_replay.missing_fallback must be \"pass\" or \"space\"")
		}
	case "reasoning_replay.model_patterns":
		var patterns []string
		if err := common.UnmarshalJsonStr(value, &patterns); err != nil {
			return fmt.Errorf("reasoning_replay.model_patterns must be a JSON string array: %w", err)
		}
		for _, pattern := range patterns {
			if _, err := regexp.Compile(pattern); err != nil {
				return fmt.Errorf("invalid reasoning_replay.model_patterns entry %q: %w", pattern, err)
			}
		}
	}
	return nil
}
