// SPDX-License-Identifier: MIT

package drain3

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
)

// TemplateMinerConfig holds all configuration for the TemplateMiner.
type TemplateMinerConfig struct {
	Engine                           string
	ProfilingEnabled                 bool
	ProfilingReportSec               int
	SnapshotIntervalMinutes          int
	SnapshotCompressState            bool
	DrainExtraDelimiters             []string
	DrainSimTh                       float64
	DrainDepth                       int
	DrainMaxChildren                 int
	DrainMaxClusters                 *int
	MaskingInstructions              []MaskingInstructor
	MaskPrefix                       string
	MaskSuffix                       string
	ParameterExtractionCacheCapacity int
	ParametrizeNumericTokens         bool
}

// NewTemplateMinerConfig creates a new config with default values.
func NewTemplateMinerConfig() *TemplateMinerConfig {
	return &TemplateMinerConfig{
		Engine:                           "Drain",
		ProfilingEnabled:                 false,
		ProfilingReportSec:               60,
		SnapshotIntervalMinutes:          5,
		SnapshotCompressState:            true,
		DrainExtraDelimiters:             nil,
		DrainSimTh:                       0.4,
		DrainDepth:                       4,
		DrainMaxChildren:                 100,
		DrainMaxClusters:                 nil,
		MaskingInstructions:              nil,
		MaskPrefix:                       "<",
		MaskSuffix:                       ">",
		ParameterExtractionCacheCapacity: 3000,
		ParametrizeNumericTokens:         true,
	}
}

// parseINIFile parses an INI-style config file that supports multiline values
// (e.g., Python-style JSON arrays spanning multiple lines).
// Returns map[section]map[key]value.
func parseINIFile(filename string) (map[string]map[string]string, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	result := make(map[string]map[string]string)
	currentSection := ""
	currentKey := ""
	var valueBuilder strings.Builder

	flushKey := func() {
		if currentKey != "" && currentSection != "" {
			if result[currentSection] == nil {
				result[currentSection] = make(map[string]string)
			}
			result[currentSection][currentKey] = strings.TrimSpace(valueBuilder.String())
			currentKey = ""
			valueBuilder.Reset()
		}
	}

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)

		// Skip empty lines and comments
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
			continue
		}

		// Section header
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			flushKey()
			currentSection = trimmed[1 : len(trimmed)-1]
			continue
		}

		// Key = value line
		if idx := strings.Index(trimmed, "="); idx > 0 && currentSection != "" {
			// Check if this is a new key (not a continuation line that happens to contain =)
			potentialKey := strings.TrimSpace(trimmed[:idx])
			if !strings.Contains(potentialKey, " ") && !strings.Contains(potentialKey, "{") {
				flushKey()
				currentKey = potentialKey
				valueBuilder.WriteString(strings.TrimSpace(trimmed[idx+1:]))
				continue
			}
		}

		// Continuation line (multiline value)
		if currentKey != "" {
			valueBuilder.WriteString("\n")
			valueBuilder.WriteString(trimmed)
		}
	}
	flushKey()

	return result, scanner.Err()
}

// LoadConfig loads configuration from an INI file.
func (c *TemplateMinerConfig) LoadConfig(filename string) error {
	if _, err := os.Stat(filename); os.IsNotExist(err) {
		log.Printf("config file not found: %s", filename)
		return nil
	}

	sections, err := parseINIFile(filename)
	if err != nil {
		return fmt.Errorf("failed to load config file %s: %w", filename, err)
	}

	// DRAIN section
	if drain, ok := sections["DRAIN"]; ok {
		if v, ok := drain["engine"]; ok {
			c.Engine = v
		}
		if v, ok := drain["sim_th"]; ok {
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				c.DrainSimTh = f
			}
		}
		if v, ok := drain["depth"]; ok {
			if i, err := strconv.Atoi(v); err == nil {
				c.DrainDepth = i
			}
		}
		if v, ok := drain["max_children"]; ok {
			if i, err := strconv.Atoi(v); err == nil {
				c.DrainMaxChildren = i
			}
		}
		if v, ok := drain["max_clusters"]; ok {
			if i, err := strconv.Atoi(v); err == nil {
				c.DrainMaxClusters = &i
			}
		}
		if v, ok := drain["extra_delimiters"]; ok {
			c.DrainExtraDelimiters = parseStringList(v)
		}
		if v, ok := drain["parametrize_numeric_tokens"]; ok {
			c.ParametrizeNumericTokens = parseBool(v)
		}
	}

	// PROFILING section
	if profiling, ok := sections["PROFILING"]; ok {
		if v, ok := profiling["enabled"]; ok {
			c.ProfilingEnabled = parseBool(v)
		}
		if v, ok := profiling["report_sec"]; ok {
			if i, err := strconv.Atoi(v); err == nil {
				c.ProfilingReportSec = i
			}
		}
	}

	// SNAPSHOT section
	if snapshot, ok := sections["SNAPSHOT"]; ok {
		if v, ok := snapshot["snapshot_interval_minutes"]; ok {
			if i, err := strconv.Atoi(v); err == nil {
				c.SnapshotIntervalMinutes = i
			}
		}
		if v, ok := snapshot["compress_state"]; ok {
			c.SnapshotCompressState = parseBool(v)
		}
	}

	// MASKING section
	if masking, ok := sections["MASKING"]; ok {
		if v, ok := masking["mask_prefix"]; ok {
			c.MaskPrefix = v
		}
		if v, ok := masking["mask_suffix"]; ok {
			c.MaskSuffix = v
		}
		if v, ok := masking["parameter_extraction_cache_capacity"]; ok {
			if i, err := strconv.Atoi(v); err == nil {
				c.ParameterExtractionCacheCapacity = i
			}
		}
		if v, ok := masking["masking"]; ok {
			var maskingList []struct {
				RegexPattern string `json:"regex_pattern"`
				GrokPattern  string `json:"grok_pattern"`
				MaskWith     string `json:"mask_with"`
			}
			if err := json.Unmarshal([]byte(v), &maskingList); err == nil {
				instructions := make([]MaskingInstructor, 0, len(maskingList))
				for _, mi := range maskingList {
					if mi.GrokPattern != "" {
						grokInstr, err := NewGrokMaskingInstruction(mi.GrokPattern, mi.MaskWith, nil)
						if err != nil {
							log.Printf("Warning: failed to compile grok pattern %q: %v", mi.GrokPattern, err)
							continue
						}
						instructions = append(instructions, grokInstr)
					} else if mi.RegexPattern != "" {
						instructions = append(instructions, NewRegexMaskingInstruction(mi.RegexPattern, mi.MaskWith))
					}
				}
				c.MaskingInstructions = instructions
			} else {
				log.Printf("Warning: failed to parse masking instructions: %v", err)
			}
		}
	}

	return nil
}

func parseBool(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	return s == "true" || s == "1" || s == "yes"
}

// parseStringList parses a Python-style list string like ["_", ":"] into a Go string slice.
func parseStringList(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" || s == "[]" {
		return nil
	}

	// Try JSON parsing first
	var result []string
	if err := json.Unmarshal([]byte(s), &result); err == nil {
		return result
	}

	// Fallback: parse Python-style list
	s = strings.Trim(s, "[]")
	parts := strings.Split(s, ",")
	result = make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		p = strings.Trim(p, "'\"")
		if p != "" {
			result = append(result, p)
		}
	}
	return result
}

// intFromString converts a string to an int pointer.
func intFromString(s string) *int {
	v, err := strconv.Atoi(s)
	if err != nil {
		return nil
	}
	return &v
}
