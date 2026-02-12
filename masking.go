// SPDX-License-Identifier: MIT

package drain3

import (
	"regexp"
	"strings"
)

// MaskingInstructor defines the interface for masking instructions.
type MaskingInstructor interface {
	Mask(content, maskPrefix, maskSuffix string) string
	MaskWith() string
}

// RegexMaskingInstruction masks content using a compiled regex pattern.
// It handles Python-style lookbehind/lookahead patterns by converting them
// to Go-compatible capturing groups with boundary preservation.
type RegexMaskingInstruction struct {
	regex        *regexp.Regexp
	maskWith     string
	origPattern  string
	hasBoundary  bool // true if the pattern was converted from lookbehind/lookahead
	captureIndex int  // index of the main capture group (the value to replace)
}

// NewRegexMaskingInstruction creates a new RegexMaskingInstruction.
// It automatically converts Python lookbehind/lookahead patterns to Go-compatible equivalents.
// Patterns that are incompatible with Go's RE2 engine (e.g., backreferences) are accepted
// but will be no-ops for masking. They are still usable for parameter extraction where
// the patterns are transformed before compilation.
func NewRegexMaskingInstruction(pattern, maskWith string) *RegexMaskingInstruction {
	converted, hasBoundary, captureIdx := convertPythonRegex(pattern)
	compiled, err := regexp.Compile(converted)
	if err != nil {
		// Pattern is RE2-incompatible (e.g., backreferences). Store it for
		// extraction regex building but masking will be a no-op.
		return &RegexMaskingInstruction{
			regex:        nil,
			maskWith:     maskWith,
			origPattern:  pattern,
			hasBoundary:  hasBoundary,
			captureIndex: captureIdx,
		}
	}
	return &RegexMaskingInstruction{
		regex:        compiled,
		maskWith:     maskWith,
		origPattern:  pattern,
		hasBoundary:  hasBoundary,
		captureIndex: captureIdx,
	}
}

// convertPythonRegex converts Python-style regex with lookbehinds/lookaheads
// to Go RE2-compatible regex. Returns the converted pattern, whether it has
// boundary groups, and the 1-based index of the main capture group.
func convertPythonRegex(pattern string) (string, bool, int) {
	// Check if pattern contains lookbehind or lookahead
	hasLookbehind := strings.Contains(pattern, "(?<=") || strings.Contains(pattern, "(?<!")
	hasLookahead := strings.Contains(pattern, "(?=") || strings.Contains(pattern, "(?!")

	if !hasLookbehind && !hasLookahead {
		return pattern, false, 0
	}

	// Common Drain3 pattern:
	// ((?<=[^A-Za-z0-9])|^)(CORE_PATTERN)((?=[^A-Za-z0-9])|$)
	// Convert to: (^|[^A-Za-z0-9])(CORE_PATTERN)($|[^A-Za-z0-9])
	// where group 1 = prefix boundary, group 2 = value, group 3 = suffix boundary

	converted := pattern

	// Replace lookbehind groups: (?<=X) -> X and (?<!X) -> [^X]
	// The common pattern is ((?<=[^A-Za-z0-9])|^) -> (^|[^A-Za-z0-9])
	converted = strings.ReplaceAll(converted, "((?<=[^A-Za-z0-9])|^)", "(^|[^A-Za-z0-9])")

	// Replace lookahead groups: (?=[^A-Za-z0-9]) -> [^A-Za-z0-9]
	// The common pattern is ((?=[^A-Za-z0-9])|$) -> ($|[^A-Za-z0-9])
	converted = strings.ReplaceAll(converted, "((?=[^A-Za-z0-9])|$)", "($|[^A-Za-z0-9])")

	if converted != pattern {
		return converted, true, 2 // main capture is group 2
	}

	// Fallback: try to remove any remaining lookbehinds/lookaheads
	lookbehindRe := regexp.MustCompile(`\(\?<[!=][^)]*\)`)
	converted = lookbehindRe.ReplaceAllString(converted, "")
	lookaheadRe := regexp.MustCompile(`\(\?[!=][^)]*\)`)
	converted = lookaheadRe.ReplaceAllString(converted, "")

	return converted, false, 0
}

func (m *RegexMaskingInstruction) Pattern() string {
	return m.origPattern
}

func (m *RegexMaskingInstruction) Regex() *regexp.Regexp {
	return m.regex
}

func (m *RegexMaskingInstruction) MaskWith() string {
	return m.maskWith
}

func (m *RegexMaskingInstruction) Mask(content, maskPrefix, maskSuffix string) string {
	if m.regex == nil {
		// Pattern couldn't compile under RE2 (e.g., backreferences). No-op for masking.
		return content
	}
	mask := maskPrefix + m.maskWith + maskSuffix

	if !m.hasBoundary {
		return m.regex.ReplaceAllString(content, mask)
	}

	// For boundary-aware patterns, we need to preserve the boundary characters
	// and apply multiple passes since Go RE2 doesn't overlap matches.
	// E.g., "999 888" with boundary regex: first pass matches " 999 " but
	// the space before 888 was consumed, so 888 is missed. Apply until stable.
	for {
		newContent := m.regex.ReplaceAllStringFunc(content, func(match string) string {
			submatches := m.regex.FindStringSubmatch(match)
			if len(submatches) <= m.captureIndex {
				return match
			}
			prefix := submatches[1] // boundary prefix (e.g., " " or "")
			suffix := ""
			if len(submatches) > m.captureIndex+1 {
				suffix = submatches[m.captureIndex+1] // boundary suffix
			}
			return prefix + mask + suffix
		})
		if newContent == content {
			break
		}
		content = newContent
	}
	return content
}

// LogMasker applies a collection of masking instructions to log content.
type LogMasker struct {
	MaskPrefix             string
	MaskSuffix             string
	MaskingInstructions    []MaskingInstructor
	MaskNameToInstructions map[string][]MaskingInstructor
}

// NewLogMasker creates a new LogMasker.
func NewLogMasker(instructions []MaskingInstructor, maskPrefix, maskSuffix string) *LogMasker {
	nameToInstructions := make(map[string][]MaskingInstructor)
	for _, mi := range instructions {
		nameToInstructions[mi.MaskWith()] = append(nameToInstructions[mi.MaskWith()], mi)
	}
	return &LogMasker{
		MaskPrefix:             maskPrefix,
		MaskSuffix:             maskSuffix,
		MaskingInstructions:    instructions,
		MaskNameToInstructions: nameToInstructions,
	}
}

// Mask applies all masking instructions to the content.
func (lm *LogMasker) Mask(content string) string {
	for _, mi := range lm.MaskingInstructions {
		content = mi.Mask(content, lm.MaskPrefix, lm.MaskSuffix)
	}
	return content
}

// MaskNames returns all unique mask names.
func (lm *LogMasker) MaskNames() []string {
	names := make([]string, 0, len(lm.MaskNameToInstructions))
	for name := range lm.MaskNameToInstructions {
		names = append(names, name)
	}
	return names
}

// InstructionsByMaskName returns all instructions for a given mask name.
func (lm *LogMasker) InstructionsByMaskName(maskName string) []MaskingInstructor {
	return lm.MaskNameToInstructions[maskName]
}
