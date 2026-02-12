// SPDX-License-Identifier: MIT
// Based on https://github.com/davidohana/SimpleProfiler

package drain3

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"
)

// Profiler defines the interface for profiling code sections.
type Profiler interface {
	StartSection(sectionName string)
	EndSection(sectionName ...string)
	Report(periodSec int)
}

// NullProfiler is a no-op profiler.
type NullProfiler struct{}

func (n *NullProfiler) StartSection(sectionName string)  {}
func (n *NullProfiler) EndSection(sectionName ...string) {}
func (n *NullProfiler) Report(periodSec int)             {}

// ProfiledSectionStats holds stats for a profiled section.
type ProfiledSectionStats struct {
	SectionName       string
	StartTime         time.Time
	SampleCount       int
	TotalTimeSec      float64
	SampleCountBatch  int
	TotalTimeSecBatch float64
	started           bool
}

func (s *ProfiledSectionStats) ToString(enclosingTimeSec float64, includeBatchRates bool) string {
	tookSecText := fmt.Sprintf("%8.2f s", s.TotalTimeSec)
	if enclosingTimeSec > 0 {
		tookSecText += fmt.Sprintf(" (%6.2f%%)", 100*s.TotalTimeSec/enclosingTimeSec)
	}

	msPerKSamples := fmt.Sprintf(" %7.2f", 1000000*s.TotalTimeSec/float64(s.SampleCount))

	var samplesPerSec string
	if s.TotalTimeSec > 0 {
		samplesPerSec = fmt.Sprintf(" %15.2f", float64(s.SampleCount)/s.TotalTimeSec)
	} else {
		samplesPerSec = "N/A"
	}

	if includeBatchRates {
		msPerKSamples += fmt.Sprintf(" (%7.2f)", 1000000*s.TotalTimeSecBatch/float64(s.SampleCountBatch))
		if s.TotalTimeSecBatch > 0 {
			samplesPerSec += fmt.Sprintf(" (%15.2f)", float64(s.SampleCountBatch)/s.TotalTimeSecBatch)
		} else {
			samplesPerSec += " (N/A)"
		}
	}

	return fmt.Sprintf("%-15s: took %s, %10d samples, %s ms / 1000 samples, %s hz",
		s.SectionName, tookSecText, s.SampleCount, msPerKSamples, samplesPerSec)
}

// SimpleProfiler provides basic profiling of code sections.
type SimpleProfiler struct {
	Printer                func(string)
	EnclosingSectionName   string
	ResetAfterSampleCount  int
	ReportSec              int
	SectionToStats         map[string]*ProfiledSectionStats
	LastReportTimestamp    time.Time
	LastStartedSectionName string
}

// NewSimpleProfiler creates a new SimpleProfiler.
func NewSimpleProfiler(opts ...func(*SimpleProfiler)) *SimpleProfiler {
	p := &SimpleProfiler{
		Printer:              func(s string) { fmt.Fprintln(os.Stdout, s) },
		EnclosingSectionName: "total",
		ReportSec:            30,
		SectionToStats:       make(map[string]*ProfiledSectionStats),
		LastReportTimestamp:  time.Now(),
	}
	for _, opt := range opts {
		opt(p)
	}
	return p
}

func (p *SimpleProfiler) StartSection(sectionName string) {
	if sectionName == "" {
		panic("Section name is empty")
	}
	p.LastStartedSectionName = sectionName

	section, ok := p.SectionToStats[sectionName]
	if !ok {
		section = &ProfiledSectionStats{SectionName: sectionName}
		p.SectionToStats[sectionName] = section
	}

	if section.started {
		panic(fmt.Sprintf("Section %s is already started", sectionName))
	}

	section.StartTime = time.Now()
	section.started = true
}

func (p *SimpleProfiler) EndSection(sectionName ...string) {
	now := time.Now()

	name := ""
	if len(sectionName) > 0 {
		name = sectionName[0]
	}
	if name == "" {
		name = p.LastStartedSectionName
	}
	if name == "" {
		panic("Neither section name is specified nor a section is started")
	}

	section, ok := p.SectionToStats[name]
	if !ok {
		panic(fmt.Sprintf("Section %s does not exist", name))
	}
	if !section.started {
		panic(fmt.Sprintf("Section %s was not started", name))
	}

	tookSec := now.Sub(section.StartTime).Seconds()
	if p.ResetAfterSampleCount > 0 && section.SampleCount == p.ResetAfterSampleCount {
		section.SampleCountBatch = 0
		section.TotalTimeSecBatch = 0
	}

	section.SampleCount++
	section.TotalTimeSec += tookSec
	section.SampleCountBatch++
	section.TotalTimeSecBatch += tookSec
	section.started = false
}

func (p *SimpleProfiler) Report(periodSec int) {
	if time.Since(p.LastReportTimestamp).Seconds() < float64(periodSec) {
		return
	}

	var enclosingTimeSec float64
	if p.EnclosingSectionName != "" {
		if s, ok := p.SectionToStats[p.EnclosingSectionName]; ok {
			enclosingTimeSec = s.TotalTimeSec
		}
	}

	includeBatchRates := p.ResetAfterSampleCount > 0

	sections := make([]*ProfiledSectionStats, 0, len(p.SectionToStats))
	for _, s := range p.SectionToStats {
		sections = append(sections, s)
	}
	sort.Slice(sections, func(i, j int) bool {
		return sections[i].TotalTimeSec > sections[j].TotalTimeSec
	})

	lines := make([]string, len(sections))
	for i, s := range sections {
		lines[i] = s.ToString(enclosingTimeSec, includeBatchRates)
	}

	p.Printer(strings.Join(lines, "\n"))
	p.LastReportTimestamp = time.Now()
}

// NewNullProfiler returns a no-op profiler.
func NewNullProfiler() Profiler {
	return &NullProfiler{}
}

// PrintToWriter returns a printer that writes to the given writer.
func PrintToWriter(w io.Writer) func(string) {
	return func(s string) {
		fmt.Fprintln(w, s)
	}
}
