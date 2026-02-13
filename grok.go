// SPDX-License-Identifier: MIT

package drain3

import (
	"fmt"
	"regexp"
)

// builtinGrokPatterns contains standard Grok patterns matching Logstash defaults.
// Patterns can reference other patterns via %{NAME} syntax.
var builtinGrokPatterns = map[string]string{
	// General
	"USERNAME":     `[a-zA-Z0-9._-]+`,
	"USER":         `%{USERNAME}`,
	"INT":          `(?:[+-]?(?:[0-9]+))`,
	"BASE10NUM":    `(?:[+-]?(?:(?:[0-9]+(?:\.[0-9]+)?)|\.[0-9]+))`,
	"NUMBER":       `(?:%{BASE10NUM})`,
	"BASE16NUM":    `(?:0[xX]?[0-9a-fA-F]+)`,
	"BASE16FLOAT":  `\b(?:[+-]?(?:0x)?(?:(?:[0-9a-fA-F]+(?:\.[0-9a-fA-F]*)?)|(?:\.[0-9a-fA-F]+)))\b`,
	"POSINT":       `\b(?:[1-9][0-9]*)\b`,
	"NONNEGINT":    `\b(?:[0-9]+)\b`,
	"WORD":         `\b\w+\b`,
	"NOTSPACE":     `\S+`,
	"SPACE":        `\s*`,
	"DATA":         `.*?`,
	"GREEDYDATA":   `.*`,
	"QUOTEDSTRING": `"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'`,

	// Networking
	"CISCOMAC":   `(?:[A-Fa-f0-9]{4}\.){2}[A-Fa-f0-9]{4}`,
	"WINDOWSMAC": `(?:[A-Fa-f0-9]{2}-){5}[A-Fa-f0-9]{2}`,
	"COMMONMAC":  `(?:[A-Fa-f0-9]{2}:){5}[A-Fa-f0-9]{2}`,
	"MAC":        `(?:%{CISCOMAC}|%{WINDOWSMAC}|%{COMMONMAC})`,
	"IPV4":       `(?:(?:25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\.){3}(?:25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)`,
	"IPV6":       `(?:[0-9a-fA-F]{1,4}:){7}[0-9a-fA-F]{1,4}|(?:[0-9a-fA-F]{1,4}:){1,7}:|::(?:[0-9a-fA-F]{1,4}:){0,5}[0-9a-fA-F]{1,4}`,
	"IP":         `(?:%{IPV6}|%{IPV4})`,
	"HOSTNAME":   `\b[0-9A-Za-z][0-9A-Za-z-]{0,62}(?:\.[0-9A-Za-z][0-9A-Za-z-]{0,62})*\.?\b`,
	"IPORHOST":   `(?:%{IP}|%{HOSTNAME})`,
	"HOSTPORT":   `%{IPORHOST}:%{POSINT}`,
	"PORT":       `%{POSINT}`,

	// Paths
	"UNIXPATH":     `(?:/[\w_%!$@:.,+~-]*)+`,
	"WINPATH":      `(?:[A-Za-z]+:|\\)(?:\\[^\\\?*]*)+`,
	"PATH":         `(?:%{UNIXPATH}|%{WINPATH})`,
	"URIPROTO":     `[A-Za-z][A-Za-z0-9+\-.]+`,
	"URIHOST":      `%{IPORHOST}(?::%{POSINT})?`,
	"URIPATH":      `(?:/[A-Za-z0-9$.+!*'(){},~:;=@#%&_\-]*)+`,
	"URIQUERY":     `[A-Za-z0-9$.+!*'|(){},~@#%&/=:;_?\-\[\]<>]*`,
	"URIPARAM":     `\?%{URIQUERY}`,
	"URIPATHPARAM": `%{URIPATH}(?:%{URIPARAM})?`,
	"URI":          `%{URIPROTO}://(?:%{USER}(?::[^@]*)?@)?(?:%{URIHOST})?(?:%{URIPATHPARAM})?`,

	// Dates/Times
	"MONTH":             `\b(?:Jan(?:uary)?|Feb(?:ruary)?|Mar(?:ch)?|Apr(?:il)?|May|Jun(?:e)?|Jul(?:y)?|Aug(?:ust)?|Sep(?:tember)?|Oct(?:ober)?|Nov(?:ember)?|Dec(?:ember)?)\b`,
	"MONTHNUM":          `(?:0[1-9]|1[0-2])`,
	"MONTHDAY":          `(?:0[1-9]|[12][0-9]|3[01])`,
	"DAY":               `(?:Mon(?:day)?|Tue(?:sday)?|Wed(?:nesday)?|Thu(?:rsday)?|Fri(?:day)?|Sat(?:urday)?|Sun(?:day)?)`,
	"YEAR":              `(?:\d\d){1,2}`,
	"HOUR":              `(?:2[0123]|[01]?[0-9])`,
	"MINUTE":            `(?:[0-5][0-9])`,
	"SECOND":            `(?:(?:[0-5]?[0-9]|60)(?:[:.,][0-9]+)?)`,
	"TIME":              `%{HOUR}:%{MINUTE}(?::%{SECOND})?`,
	"DATE_US":           `%{MONTHNUM}[/-]%{MONTHDAY}[/-]%{YEAR}`,
	"DATE_EU":           `%{MONTHDAY}[./-]%{MONTHNUM}[./-]%{YEAR}`,
	"ISO8601_TZ":        `(?:Z|[+-]%{HOUR}(?::?%{MINUTE}))`,
	"ISO8601_SEC":       `%{SECOND}`,
	"TIMESTAMP_ISO8601": `%{YEAR}-%{MONTHNUM}-%{MONTHDAY}[T ]%{HOUR}:?%{MINUTE}(?::?%{SECOND})?%{ISO8601_TZ}?`,
	"DATE":              `%{DATE_US}|%{DATE_EU}`,
	"DATESTAMP":         `%{DATE}[- ]%{TIME}`,

	// Syslog
	"SYSLOGTIMESTAMP": `%{MONTH} +%{MONTHDAY} %{TIME}`,
	"PROG":            `[\w._/%-]+`,
	"SYSLOGPROG":      `%{PROG}(?:\[%{POSINT}\])?`,
	"SYSLOGHOST":      `%{IPORHOST}`,
	"SYSLOGFACILITY":  `<%{NONNEGINT}\.%{NONNEGINT}>`,

	// Log levels
	"LOGLEVEL": `(?:[Aa]lert|ALERT|[Tt]race|TRACE|[Dd]ebug|DEBUG|[Nn]otice|NOTICE|[Ii]nfo(?:rmation)?|INFO(?:RMATION)?|[Ww]arn(?:ing)?|WARN(?:ING)?|[Ee]rr(?:or)?|ERR(?:OR)?|[Cc]rit(?:ical)?|CRIT(?:ICAL)?|[Ff]atal|FATAL|[Ss]evere|SEVERE|EMERG(?:ENCY)?|[Ee]merg(?:ency)?)`,

	// UUIDs
	"UUID": `[A-Fa-f0-9]{8}-(?:[A-Fa-f0-9]{4}-){3}[A-Fa-f0-9]{12}`,

	// Email
	"EMAILLOCAL":   `[a-zA-Z0-9._%+-]+`,
	"EMAILADDRESS": `%{EMAILLOCAL}@%{HOSTNAME}`,
}

// grokPatternRe matches %{PATTERN_NAME} or %{PATTERN_NAME:field_name} in Grok syntax.
var grokPatternRe = regexp.MustCompile(`%\{(\w+)(?::(\w+))?\}`)

// CompileGrokPattern expands a Grok pattern string into a regular expression.
// It recursively resolves %{NAME} and %{NAME:field} references using the
// built-in pattern library.
// If a field name is provided (e.g. %{IP:client_ip}), the corresponding group
// becomes a named capture group (?P<client_ip>...).
// Custom patterns can be provided to extend or override built-in patterns.
func CompileGrokPattern(pattern string, customPatterns map[string]string) (string, error) {
	return expandGrok(pattern, customPatterns, 0)
}

const maxGrokRecursion = 20

func expandGrok(pattern string, custom map[string]string, depth int) (string, error) {
	if depth > maxGrokRecursion {
		return "", fmt.Errorf("grok pattern recursion limit exceeded (depth %d)", depth)
	}

	result := grokPatternRe.ReplaceAllStringFunc(pattern, func(match string) string {
		submatch := grokPatternRe.FindStringSubmatch(match)
		name := submatch[1]
		field := submatch[2]

		// Look up pattern: custom first, then built-in
		var pat string
		if custom != nil {
			if p, ok := custom[name]; ok {
				pat = p
			}
		}
		if pat == "" {
			if p, ok := builtinGrokPatterns[name]; ok {
				pat = p
			}
		}
		if pat == "" {
			// Unknown pattern — leave as-is so caller sees the error
			return match
		}

		// Recursively expand nested patterns
		expanded, err := expandGrok(pat, custom, depth+1)
		if err != nil {
			return match
		}

		// If a field name is specified, wrap in a named capture group
		if field != "" {
			return fmt.Sprintf("(?P<%s>%s)", field, expanded)
		}
		// Otherwise wrap in a non-capturing group
		return fmt.Sprintf("(?:%s)", expanded)
	})

	// Check if any unresolved patterns remain
	if grokPatternRe.MatchString(result) && depth == 0 {
		unresolved := grokPatternRe.FindString(result)
		return "", fmt.Errorf("unknown grok pattern: %s", unresolved)
	}

	return result, nil
}

// GrokMaskingInstruction masks content using a Grok pattern.
// It compiles the Grok pattern to regex and delegates to RegexMaskingInstruction.
type GrokMaskingInstruction struct {
	grokPattern string
	inner       *RegexMaskingInstruction
}

// NewGrokMaskingInstruction creates a masking instruction from a Grok pattern.
// customPatterns may be nil to use only the built-in Grok patterns.
func NewGrokMaskingInstruction(grokPattern, maskWith string, customPatterns map[string]string) (*GrokMaskingInstruction, error) {
	regexStr, err := CompileGrokPattern(grokPattern, customPatterns)
	if err != nil {
		return nil, fmt.Errorf("failed to compile grok pattern %q: %w", grokPattern, err)
	}

	inner := NewRegexMaskingInstruction(regexStr, maskWith)
	return &GrokMaskingInstruction{
		grokPattern: grokPattern,
		inner:       inner,
	}, nil
}

// Mask applies the grok-pattern-based mask to the content.
func (g *GrokMaskingInstruction) Mask(content, maskPrefix, maskSuffix string) string {
	return g.inner.Mask(content, maskPrefix, maskSuffix)
}

// MaskWith returns the mask replacement name.
func (g *GrokMaskingInstruction) MaskWith() string {
	return g.inner.MaskWith()
}

// GrokPattern returns the original Grok pattern string.
func (g *GrokMaskingInstruction) GrokPattern() string {
	return g.grokPattern
}

// Pattern returns the compiled regex pattern string.
func (g *GrokMaskingInstruction) Pattern() string {
	return g.inner.Pattern()
}

// Regex returns the compiled regexp, or nil if it couldn't be compiled under RE2.
func (g *GrokMaskingInstruction) Regex() *regexp.Regexp {
	return g.inner.Regex()
}
