// SPDX-License-Identifier: MIT

package drain3

import (
	"regexp"
	"strings"
	"testing"
)

func TestCompileGrokPatternSimple(t *testing.T) {
	tests := []struct {
		name    string
		grok    string
		wantErr bool
		input   string
		match   bool
	}{
		{
			name:  "IP pattern matches IPv4",
			grok:  "%{IP}",
			input: "192.168.1.1",
			match: true,
		},
		{
			name:  "INT pattern matches positive",
			grok:  "%{INT}",
			input: "42",
			match: true,
		},
		{
			name:  "INT pattern matches negative",
			grok:  "%{INT}",
			input: "-100",
			match: true,
		},
		{
			name:  "NUMBER matches float",
			grok:  "%{NUMBER}",
			input: "3.14",
			match: true,
		},
		{
			name:  "BASE16NUM matches hex",
			grok:  "%{BASE16NUM}",
			input: "0xDEAD",
			match: true,
		},
		{
			name:  "UUID matches",
			grok:  "%{UUID}",
			input: "550e8400-e29b-41d4-a716-446655440000",
			match: true,
		},
		{
			name:  "MAC matches colon format",
			grok:  "%{MAC}",
			input: "00:11:22:33:44:55",
			match: true,
		},
		{
			name:  "LOGLEVEL matches INFO",
			grok:  "%{LOGLEVEL}",
			input: "INFO",
			match: true,
		},
		{
			name:  "LOGLEVEL matches warning",
			grok:  "%{LOGLEVEL}",
			input: "Warning",
			match: true,
		},
		{
			name:    "unknown pattern errors",
			grok:    "%{DOESNOTEXIST}",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiled, err := CompileGrokPattern(tt.grok, nil)
			if tt.wantErr {
				if err == nil {
					t.Error("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.input != "" {
				re, err := compileForTest(compiled)
				if err != nil {
					t.Fatalf("compiled pattern %q failed to compile as regex: %v", compiled, err)
				}
				got := re.MatchString(tt.input)
				if got != tt.match {
					t.Errorf("pattern %q against %q: got match=%v, want %v (regex: %s)",
						tt.grok, tt.input, got, tt.match, compiled)
				}
			}
		})
	}
}

func TestCompileGrokPatternNested(t *testing.T) {
	// HOSTPORT is %{IPORHOST}:%{POSINT} which itself references %{IP} and %{HOSTNAME}
	compiled, err := CompileGrokPattern("%{HOSTPORT}", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	re, err := compileForTest(compiled)
	if err != nil {
		t.Fatalf("compiled pattern failed to compile: %v", err)
	}

	if !re.MatchString("192.168.1.1:8080") {
		t.Error("expected HOSTPORT to match 192.168.1.1:8080")
	}
	if !re.MatchString("example.com:443") {
		t.Error("expected HOSTPORT to match example.com:443")
	}
}

func TestCompileGrokPatternWithFieldName(t *testing.T) {
	compiled, err := CompileGrokPattern("%{IP:client_ip}:%{POSINT:port}", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Should contain named capture groups
	if !strings.Contains(compiled, "(?P<client_ip>") {
		t.Errorf("expected named group client_ip in: %s", compiled)
	}
	if !strings.Contains(compiled, "(?P<port>") {
		t.Errorf("expected named group port in: %s", compiled)
	}

	re, err := compileForTest(compiled)
	if err != nil {
		t.Fatalf("compiled pattern failed to compile: %v", err)
	}

	match := re.FindStringSubmatch("192.168.1.1:8080")
	if match == nil {
		t.Fatal("expected match")
	}

	names := re.SubexpNames()
	var clientIP, port string
	for i, name := range names {
		switch name {
		case "client_ip":
			clientIP = match[i]
		case "port":
			port = match[i]
		}
	}
	if clientIP != "192.168.1.1" {
		t.Errorf("client_ip = %q, want 192.168.1.1", clientIP)
	}
	if port != "8080" {
		t.Errorf("port = %q, want 8080", port)
	}
}

func TestCompileGrokPatternCustom(t *testing.T) {
	custom := map[string]string{
		"MYPATTERN": `\[ERROR\]`,
	}
	compiled, err := CompileGrokPattern("^%{MYPATTERN} %{GREEDYDATA}", custom)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	re, err := compileForTest(compiled)
	if err != nil {
		t.Fatalf("compiled pattern failed to compile: %v", err)
	}
	if !re.MatchString("[ERROR] something went wrong") {
		t.Error("expected match")
	}
}

func TestGrokMaskingInstruction(t *testing.T) {
	tests := []struct {
		name     string
		grok     string
		maskWith string
		input    string
		prefix   string
		suffix   string
		want     string
	}{
		{
			name:     "mask IP with grok",
			grok:     "%{IPV4}",
			maskWith: "IP",
			input:    "connected to 192.168.1.1 from 10.0.0.1",
			prefix:   "<:",
			suffix:   ":>",
			want:     "connected to <:IP:> from <:IP:>",
		},
		{
			name:     "mask hex with grok",
			grok:     "%{BASE16NUM}",
			maskWith: "HEX",
			input:    "value is 0xDEAD and 0xFF",
			prefix:   "<",
			suffix:   ">",
			want:     "value is <HEX> and <HEX>",
		},
		{
			name:     "mask UUID with grok",
			grok:     "%{UUID}",
			maskWith: "ID",
			input:    "request 550e8400-e29b-41d4-a716-446655440000 processed",
			prefix:   "<",
			suffix:   ">",
			want:     "request <ID> processed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			instr, err := NewGrokMaskingInstruction(tt.grok, tt.maskWith, nil)
			if err != nil {
				t.Fatalf("failed to create instruction: %v", err)
			}
			got := instr.Mask(tt.input, tt.prefix, tt.suffix)
			if got != tt.want {
				t.Errorf("Mask() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestGrokMaskingInMiner(t *testing.T) {
	config := NewTemplateMinerConfig()
	config.MaskPrefix = "<:"
	config.MaskSuffix = ":>"

	ipInstr, err := NewGrokMaskingInstruction("%{IPV4}", "IP", nil)
	if err != nil {
		t.Fatalf("failed to create IP instruction: %v", err)
	}
	numInstr, err := NewGrokMaskingInstruction("%{INT}", "NUM", nil)
	if err != nil {
		t.Fatalf("failed to create NUM instruction: %v", err)
	}
	config.MaskingInstructions = []MaskingInstructor{ipInstr, numInstr}

	miner := NewTemplateMiner(nil, config)

	result1 := miner.AddLogMessage("connected to 10.0.0.1")
	template1 := result1["template_mined"].(string)
	if template1 != "connected to <:IP:>" {
		t.Errorf("template = %q, want 'connected to <:IP:>'", template1)
	}

	result2 := miner.AddLogMessage("connected to 192.168.0.1")
	if result2["change_type"].(string) != "none" {
		t.Errorf("expected change_type=none, got %s", result2["change_type"])
	}
}

func compileForTest(pattern string) (*regexpWrapper, error) {
	return regexpCompile(pattern)
}

// regexpWrapper and regexpCompile are thin wrappers for testing compiled Grok patterns.
type regexpWrapper struct {
	inner *regexp.Regexp
}

func regexpCompile(pattern string) (*regexpWrapper, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	return &regexpWrapper{inner: re}, nil
}

func (rw *regexpWrapper) MatchString(s string) bool {
	return rw.inner.MatchString(s)
}

func (rw *regexpWrapper) FindStringSubmatch(s string) []string {
	return rw.inner.FindStringSubmatch(s)
}

func (rw *regexpWrapper) SubexpNames() []string {
	return rw.inner.SubexpNames()
}
