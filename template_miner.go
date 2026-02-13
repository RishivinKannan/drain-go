// SPDX-License-Identifier: MIT

package drain3

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"regexp"
	"strings"
	"sync"
	"time"
)

const defaultConfigFilename = "drain3.ini"

// ExtractedParameter represents a parameter extracted from a log message.
type ExtractedParameter struct {
	Value    string
	MaskName string
}

// TemplateMiner is the main entry point for Drain3 log template mining.
// It wraps the Drain engine with masking, persistence, and profiling support.
type TemplateMiner struct {
	Config             *TemplateMinerConfig
	Profiler           Profiler
	PersistenceHandler PersistenceHandler
	Drain              DrainEngine
	Masker             *LogMasker

	paramExtractionCache     map[paramCacheKey]paramCacheValue
	paramExtractionCacheMu   sync.Mutex
	paramExtractionCacheSize int

	LastSaveTime time.Time
}

type paramCacheKey struct {
	template      string
	exactMatching bool
}

type paramCacheValue struct {
	templateRegex        string
	paramGroupToMaskName map[string]string
}

// NewTemplateMiner creates a new TemplateMiner.
func NewTemplateMiner(persistenceHandler PersistenceHandler, config *TemplateMinerConfig) *TemplateMiner {
	if config == nil {
		config = NewTemplateMinerConfig()
		config.LoadConfig(defaultConfigFilename)
	}

	var profiler Profiler = NewNullProfiler()
	if config.ProfilingEnabled {
		profiler = NewSimpleProfiler()
	}

	paramStr := config.MaskPrefix + "*" + config.MaskSuffix

	var drain DrainEngine
	cfg := DrainConfig{
		Depth:                    config.DrainDepth,
		SimTh:                    config.DrainSimTh,
		MaxChildren:              config.DrainMaxChildren,
		MaxClusters:              config.DrainMaxClusters,
		ExtraDelimiters:          config.DrainExtraDelimiters,
		Profiler:                 profiler,
		ParamStr:                 paramStr,
		ParametrizeNumericTokens: config.ParametrizeNumericTokens,
	}

	switch config.Engine {
	case "Drain":
		drain = NewDrain(cfg)
	case "JaccardDrain":
		drain = NewJaccardDrain(cfg)
	default:
		panic(fmt.Sprintf("Invalid engine: %s, must be either 'Drain' or 'JaccardDrain'", config.Engine))
	}

	instructions := make([]MaskingInstructor, len(config.MaskingInstructions))
	copy(instructions, config.MaskingInstructions)
	masker := NewLogMasker(instructions, config.MaskPrefix, config.MaskSuffix)

	tm := &TemplateMiner{
		Config:                   config,
		Profiler:                 profiler,
		PersistenceHandler:       persistenceHandler,
		Drain:                    drain,
		Masker:                   masker,
		paramExtractionCache:     make(map[paramCacheKey]paramCacheValue),
		paramExtractionCacheSize: config.ParameterExtractionCacheCapacity,
		LastSaveTime:             time.Now(),
	}

	if persistenceHandler != nil {
		tm.LoadState()
	}

	return tm
}

// drainState is used for JSON serialization of the Drain tree state.
type drainState struct {
	RootNode        *Node               `json:"root_node"`
	IDToCluster     map[int]*LogCluster `json:"id_to_cluster"`
	ClustersCounter int                 `json:"clusters_counter"`
}

type nodeJSON struct {
	KeyToChildNode map[string]*nodeJSON `json:"key_to_child_node"`
	ClusterIDs     []int                `json:"cluster_ids"`
}

func nodeToJSON(n *Node) *nodeJSON {
	if n == nil {
		return nil
	}
	children := make(map[string]*nodeJSON, len(n.KeyToChildNode))
	for k, v := range n.KeyToChildNode {
		children[k] = nodeToJSON(v)
	}
	return &nodeJSON{
		KeyToChildNode: children,
		ClusterIDs:     n.ClusterIDs,
	}
}

func nodeFromJSON(nj *nodeJSON) *Node {
	if nj == nil {
		return NewNode()
	}
	n := NewNode()
	n.ClusterIDs = nj.ClusterIDs
	for k, v := range nj.KeyToChildNode {
		n.KeyToChildNode[k] = nodeFromJSON(v)
	}
	return n
}

type serializableState struct {
	RootNode        *nodeJSON              `json:"root_node"`
	IDToCluster     map[string]*LogCluster `json:"id_to_cluster"`
	ClustersCounter int                    `json:"clusters_counter"`
}

// LoadState loads the Drain state from the persistence handler.
func (tm *TemplateMiner) LoadState() {
	if tm.PersistenceHandler == nil {
		return
	}

	state, err := tm.PersistenceHandler.LoadState()
	if err != nil {
		log.Printf("Error loading state: %v", err)
		return
	}
	if state == nil {
		log.Println("Saved state not found")
		return
	}

	if tm.Config.SnapshotCompressState {
		decoded, err := base64.StdEncoding.DecodeString(string(state))
		if err != nil {
			log.Printf("Error decoding state: %v", err)
			return
		}
		reader, err := zlib.NewReader(bytes.NewReader(decoded))
		if err != nil {
			log.Printf("Error decompressing state: %v", err)
			return
		}
		defer reader.Close()
		decompressed, err := io.ReadAll(reader)
		if err != nil {
			log.Printf("Error reading decompressed state: %v", err)
			return
		}
		state = decompressed
	}

	var loaded serializableState
	if err := json.Unmarshal(state, &loaded); err != nil {
		log.Printf("Error unmarshaling state: %v", err)
		return
	}

	// Restore drain state
	store := tm.Drain.GetStore()
	for k, v := range loaded.IDToCluster {
		var key int
		fmt.Sscanf(k, "%d", &key)
		store.Put(key, v)
	}

	// Restore root node
	if d, ok := tm.Drain.(*Drain); ok {
		d.RootNode = nodeFromJSON(loaded.RootNode)
		d.ClustersCounter = loaded.ClustersCounter
	} else if d, ok := tm.Drain.(*JaccardDrain); ok {
		d.RootNode = nodeFromJSON(loaded.RootNode)
		d.ClustersCounter = loaded.ClustersCounter
	}

	log.Printf("Restored %d clusters built from %d messages",
		len(tm.Drain.Clusters()), tm.Drain.GetTotalClusterSize())
}

// SaveState saves the Drain state to the persistence handler.
func (tm *TemplateMiner) SaveState(snapshotReason string) {
	if tm.PersistenceHandler == nil {
		return
	}

	// Build serializable state
	idToCluster := make(map[string]*LogCluster)
	for _, c := range tm.Drain.Clusters() {
		idToCluster[fmt.Sprintf("%d", c.ClusterID)] = c
	}

	var rootNode *Node
	if d, ok := tm.Drain.(*Drain); ok {
		rootNode = d.RootNode
	} else if d, ok := tm.Drain.(*JaccardDrain); ok {
		rootNode = d.RootNode
	}

	ss := serializableState{
		RootNode:        nodeToJSON(rootNode),
		IDToCluster:     idToCluster,
		ClustersCounter: tm.Drain.GetClustersCounter(),
	}

	state, err := json.Marshal(ss)
	if err != nil {
		log.Printf("Error marshaling state: %v", err)
		return
	}

	if tm.Config.SnapshotCompressState {
		var buf bytes.Buffer
		writer := zlib.NewWriter(&buf)
		writer.Write(state)
		writer.Close()
		encoded := base64.StdEncoding.EncodeToString(buf.Bytes())
		state = []byte(encoded)
	}

	log.Printf("Saving state of %d clusters with %d messages, %d bytes, reason: %s",
		len(tm.Drain.Clusters()), tm.Drain.GetTotalClusterSize(), len(state), snapshotReason)

	if err := tm.PersistenceHandler.SaveState(state); err != nil {
		log.Printf("Error saving state: %v", err)
	}
}

// GetSnapshotReason determines if a state snapshot should be saved.
func (tm *TemplateMiner) GetSnapshotReason(changeType string, clusterID int) string {
	if changeType != "none" {
		return fmt.Sprintf("%s (%d)", changeType, clusterID)
	}

	diffTimeSec := time.Since(tm.LastSaveTime).Seconds()
	if diffTimeSec >= float64(tm.Config.SnapshotIntervalMinutes*60) {
		return "periodic"
	}

	return ""
}

// AddLogMessage processes a log message through masking, Drain parsing, and persistence.
func (tm *TemplateMiner) AddLogMessage(logMessage string) map[string]interface{} {
	tm.Profiler.StartSection("total")

	tm.Profiler.StartSection("mask")
	maskedContent := tm.Masker.Mask(logMessage)
	tm.Profiler.EndSection()

	tm.Profiler.StartSection("drain")
	cluster, changeType := tm.Drain.AddLogMessage(maskedContent)
	tm.Profiler.EndSection("drain")

	result := map[string]interface{}{
		"change_type":    changeType,
		"cluster_id":     cluster.ClusterID,
		"cluster_size":   cluster.Size,
		"template_mined": cluster.GetTemplate(),
		"cluster_count":  len(tm.Drain.Clusters()),
	}

	if tm.PersistenceHandler != nil {
		tm.Profiler.StartSection("save_state")
		snapshotReason := tm.GetSnapshotReason(changeType, cluster.ClusterID)
		if snapshotReason != "" {
			tm.SaveState(snapshotReason)
			tm.LastSaveTime = time.Now()
		}
		tm.Profiler.EndSection()
	}

	tm.Profiler.EndSection("total")
	tm.Profiler.Report(tm.Config.ProfilingReportSec)
	return result
}

// Match masks log message and matches against existing clusters.
func (tm *TemplateMiner) Match(logMessage string, fullSearchStrategy string) *LogCluster {
	maskedContent := tm.Masker.Mask(logMessage)
	return tm.Drain.Match(maskedContent, fullSearchStrategy)
}

// GetParameterList extracts parameters from a log message (deprecated, use ExtractParameters).
func (tm *TemplateMiner) GetParameterList(logTemplate, logMessage string) []string {
	extracted := tm.ExtractParameters(logTemplate, logMessage, false)
	if extracted == nil {
		return nil
	}
	result := make([]string, len(extracted))
	for i, p := range extracted {
		result[i] = p.Value
	}
	return result
}

// ExtractParameters extracts parameters from a log message according to a template.
func (tm *TemplateMiner) ExtractParameters(logTemplate, logMessage string, exactMatching bool) []ExtractedParameter {
	for _, delimiter := range tm.Config.DrainExtraDelimiters {
		logMessage = regexp.MustCompile(regexp.QuoteMeta(delimiter)).ReplaceAllString(logMessage, " ")
	}

	templateRegex, paramGroupToMaskName := tm.getTemplateParameterExtractionRegex(logTemplate, exactMatching)

	re, err := regexp.Compile(templateRegex)
	if err != nil {
		return nil
	}

	match := re.FindStringSubmatch(logMessage)
	if match == nil {
		return nil
	}

	extracted := []ExtractedParameter{}
	for i, name := range re.SubexpNames() {
		if i == 0 || name == "" {
			continue
		}
		if maskName, ok := paramGroupToMaskName[name]; ok {
			extracted = append(extracted, ExtractedParameter{
				Value:    match[i],
				MaskName: maskName,
			})
		}
	}

	return extracted
}

func (tm *TemplateMiner) getTemplateParameterExtractionRegex(logTemplate string, exactMatching bool) (string, map[string]string) {
	key := paramCacheKey{template: logTemplate, exactMatching: exactMatching}

	tm.paramExtractionCacheMu.Lock()
	if cached, ok := tm.paramExtractionCache[key]; ok {
		tm.paramExtractionCacheMu.Unlock()
		return cached.templateRegex, cached.paramGroupToMaskName
	}
	tm.paramExtractionCacheMu.Unlock()

	paramGroupToMaskName := make(map[string]string)
	paramNameCounter := 0

	getNextParamName := func() string {
		name := fmt.Sprintf("p_%d", paramNameCounter)
		paramNameCounter++
		return name
	}

	createCaptureRegex := func(maskName string) string {
		var allowedPatterns []string

		if exactMatching {
			instructions := tm.Masker.InstructionsByMaskName(maskName)
			for _, mi := range instructions {
				rmi, ok := mi.(*RegexMaskingInstruction)
				if ok {
					pattern := rmi.Pattern()
					// Replace named groups to avoid conflicts
					namedGroupRe := regexp.MustCompile(`\(\?P<([^>]+)>`)
					groupNames := namedGroupRe.FindAllStringSubmatch(pattern, -1)
					for _, gn := range groupNames {
						oldName := gn[1]
						newName := getNextParamName()
						pattern = strings.ReplaceAll(pattern,
							fmt.Sprintf("(?P<%s>", oldName),
							fmt.Sprintf("(?P<%s>", newName))
					}

					// Replace named backreferences (?P=name) with non-capturing wildcard
					// since Go RE2 doesn't support backreferences
					namedBackRefRe := regexp.MustCompile(`\(\?P=[^)]+\)`)
					pattern = namedBackRefRe.ReplaceAllString(pattern, "(?:.+?)")

					// Replace unnamed back-references
					backRefRe := regexp.MustCompile(`\\[1-9]\d?`)
					pattern = backRefRe.ReplaceAllString(pattern, "(?:.+?)")

					allowedPatterns = append(allowedPatterns, pattern)
				} else {
					allowedPatterns = append(allowedPatterns, ".+?")
				}
			}
		}

		if !exactMatching || maskName == "*" {
			allowedPatterns = append(allowedPatterns, ".+?")
		}

		paramGroupName := getNextParamName()
		paramGroupToMaskName[paramGroupName] = maskName
		joinedPatterns := strings.Join(allowedPatterns, "|")
		return fmt.Sprintf("(?P<%s>%s)", paramGroupName, joinedPatterns)
	}

	maskNames := make(map[string]bool)
	for _, name := range tm.Masker.MaskNames() {
		maskNames[name] = true
	}
	maskNames["*"] = true

	escapedPrefix := regexp.QuoteMeta(tm.Masker.MaskPrefix)
	escapedSuffix := regexp.QuoteMeta(tm.Masker.MaskSuffix)
	templateRegex := regexp.QuoteMeta(logTemplate)

	for maskName := range maskNames {
		searchStr := escapedPrefix + regexp.QuoteMeta(maskName) + escapedSuffix
		for {
			repStr := createCaptureRegex(maskName)
			newRegex := strings.Replace(templateRegex, searchStr, repStr, 1)
			if newRegex == templateRegex {
				break
			}
			templateRegex = newRegex
		}
	}

	// Match multiple spaces or whitespace chars between tokens
	templateRegex = strings.ReplaceAll(templateRegex, "\\ ", "\\s+")
	templateRegex = "^" + templateRegex + "$"

	tm.paramExtractionCacheMu.Lock()
	if len(tm.paramExtractionCache) >= tm.paramExtractionCacheSize {
		// Simple eviction: clear cache
		tm.paramExtractionCache = make(map[paramCacheKey]paramCacheValue)
	}
	tm.paramExtractionCache[key] = paramCacheValue{
		templateRegex:        templateRegex,
		paramGroupToMaskName: paramGroupToMaskName,
	}
	tm.paramExtractionCacheMu.Unlock()

	return templateRegex, paramGroupToMaskName
}
