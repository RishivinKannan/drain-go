// SPDX-License-Identifier: MIT

package drain3

import (
	"testing"
)

func TestInstructionsByMaskName(t *testing.T) {
	a := NewRegexMaskingInstruction("a", "1")
	b := NewRegexMaskingInstruction("b", "1")
	c := NewRegexMaskingInstruction("c", "2")
	d := NewRegexMaskingInstruction("d", "3")
	x := NewRegexMaskingInstruction("x", "something else")
	y := NewRegexMaskingInstruction("y", "something else")

	instructions := []MaskingInstructor{a, b, c, d, x, y}
	masker := NewLogMasker(instructions, "", "")

	maskNames := masker.MaskNames()
	expectedNames := map[string]bool{"1": true, "2": true, "3": true, "something else": true}
	if len(maskNames) != len(expectedNames) {
		t.Errorf("expected %d mask names, got %d", len(expectedNames), len(maskNames))
	}
	for _, name := range maskNames {
		if !expectedNames[name] {
			t.Errorf("unexpected mask name: %s", name)
		}
	}

	check := func(name string, expected []MaskingInstructor) {
		actual := masker.InstructionsByMaskName(name)
		if len(actual) != len(expected) {
			t.Errorf("mask name %q: expected %d instructions, got %d", name, len(expected), len(actual))
		}
	}

	check("1", []MaskingInstructor{a, b})
	check("2", []MaskingInstructor{c})
	check("3", []MaskingInstructor{d})
	check("something else", []MaskingInstructor{x, y})
}

func TestMask(t *testing.T) {
	s := "D9 test 999 888 1A ccc 3"
	// This Python-style lookbehind pattern is automatically converted to Go-compatible regex
	mi := NewRegexMaskingInstruction(`((?<=[^A-Za-z0-9])|^)([\-\+]?\d+)((?=[^A-Za-z0-9])|$)`, "NUM")
	masker := NewLogMasker([]MaskingInstructor{mi}, "<!", "!>")
	masked := masker.Mask(s)
	expected := "D9 test <!NUM!> <!NUM!> 1A ccc <!NUM!>"
	if masked != expected {
		t.Errorf("expected %q, got %q", expected, masked)
	}
}
