// SPDX-License-Identifier: MIT
// This file implements the Drain algorithm for log parsing.
// Based on https://github.com/logpai/logparser/blob/master/logparser/Drain/Drain.py by LogPAI team

package drain3

import (
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"
)

// LogCluster represents a log template cluster.
type LogCluster struct {
	LogTemplateTokens []string
	ClusterID         int
	Size              int
}

// GetTemplate returns the template string by joining tokens.
func (c *LogCluster) GetTemplate() string {
	return strings.Join(c.LogTemplateTokens, " ")
}

func (c *LogCluster) String() string {
	return fmt.Sprintf("ID=%-5d : size=%-10d: %s", c.ClusterID, c.Size, c.GetTemplate())
}

// Node represents a node in the prefix tree.
type Node struct {
	KeyToChildNode map[string]*Node
	ClusterIDs     []int
}

// NewNode creates a new prefix tree node.
func NewNode() *Node {
	return &Node{
		KeyToChildNode: make(map[string]*Node),
		ClusterIDs:     nil,
	}
}

// ClusterStore abstracts the storage of log clusters, supporting both
// unlimited (map) and limited (LRU cache) modes.
type ClusterStore interface {
	Get(key int) *LogCluster    // Get without updating eviction order
	Access(key int) *LogCluster // Get with updating eviction order
	Put(key int, cluster *LogCluster)
	Contains(key int) bool
	Len() int
	Keys() []int
	Values() []*LogCluster
}

// mapStore is an unlimited cluster store backed by a plain map.
type mapStore struct {
	m map[int]*LogCluster
}

func newMapStore() *mapStore {
	return &mapStore{m: make(map[int]*LogCluster)}
}

func (s *mapStore) Get(key int) *LogCluster          { return s.m[key] }
func (s *mapStore) Access(key int) *LogCluster       { return s.m[key] }
func (s *mapStore) Put(key int, cluster *LogCluster) { s.m[key] = cluster }
func (s *mapStore) Contains(key int) bool            { _, ok := s.m[key]; return ok }
func (s *mapStore) Len() int                         { return len(s.m) }
func (s *mapStore) Keys() []int {
	keys := make([]int, 0, len(s.m))
	for k := range s.m {
		keys = append(keys, k)
	}
	return keys
}
func (s *mapStore) Values() []*LogCluster {
	vals := make([]*LogCluster, 0, len(s.m))
	for _, v := range s.m {
		vals = append(vals, v)
	}
	return vals
}

// DrainEngine interface defines the abstract methods that Drain variants must implement.
type DrainEngine interface {
	TreeSearch(rootNode *Node, tokens []string, simTh float64, includeParams bool) *LogCluster
	AddSeqToPrefixTree(rootNode *Node, cluster *LogCluster)
	GetSeqDistance(seq1, seq2 []string, includeParams bool) (float64, int)
	CreateTemplate(seq1, seq2 []string) []string
	Match(content string, fullSearchStrategy string) *LogCluster
	AddLogMessage(content string) (*LogCluster, string)

	// Accessors for common fields
	GetStore() ClusterStore
	GetRootNode() *Node
	Clusters() []*LogCluster
	GetTotalClusterSize() int
	GetClustersCounter() int
	PrintTree(w io.Writer, maxClusters int)
}

// drainBase holds the common fields and methods shared by Drain variants.
type drainBase struct {
	LogClusterDepth          int
	MaxNodeDepth             int
	SimTh                    float64
	MaxChildren              int
	RootNode                 *Node
	Profiler                 Profiler
	ExtraDelimiters          []string
	MaxClusters              *int // nil means unlimited
	ParamStr                 string
	ParametrizeNumericTokens bool

	IDToCluster     ClusterStore
	ClustersCounter int
}

// DrainConfig holds configuration for creating a Drain instance.
type DrainConfig struct {
	Depth                    int
	SimTh                    float64
	MaxChildren              int
	MaxClusters              *int
	ExtraDelimiters          []string
	Profiler                 Profiler
	ParamStr                 string
	ParametrizeNumericTokens bool
}

// DefaultDrainConfig returns a DrainConfig with default values.
func DefaultDrainConfig() DrainConfig {
	return DrainConfig{
		Depth:                    4,
		SimTh:                    0.4,
		MaxChildren:              100,
		MaxClusters:              nil,
		ExtraDelimiters:          nil,
		Profiler:                 NewNullProfiler(),
		ParamStr:                 "<*>",
		ParametrizeNumericTokens: true,
	}
}

func newDrainBase(cfg DrainConfig) drainBase {
	if cfg.Depth < 3 {
		panic("depth argument must be at least 3")
	}
	if cfg.Profiler == nil {
		cfg.Profiler = NewNullProfiler()
	}
	if cfg.ParamStr == "" {
		cfg.ParamStr = "<*>"
	}

	var store ClusterStore
	if cfg.MaxClusters != nil {
		store = NewLogClusterCache(*cfg.MaxClusters)
	} else {
		store = newMapStore()
	}

	return drainBase{
		LogClusterDepth:          cfg.Depth,
		MaxNodeDepth:             cfg.Depth - 2,
		SimTh:                    cfg.SimTh,
		MaxChildren:              cfg.MaxChildren,
		RootNode:                 NewNode(),
		Profiler:                 cfg.Profiler,
		ExtraDelimiters:          cfg.ExtraDelimiters,
		MaxClusters:              cfg.MaxClusters,
		ParamStr:                 cfg.ParamStr,
		ParametrizeNumericTokens: cfg.ParametrizeNumericTokens,
		IDToCluster:              store,
		ClustersCounter:          0,
	}
}

func (d *drainBase) GetStore() ClusterStore  { return d.IDToCluster }
func (d *drainBase) GetRootNode() *Node      { return d.RootNode }
func (d *drainBase) GetClustersCounter() int { return d.ClustersCounter }

func (d *drainBase) Clusters() []*LogCluster {
	return d.IDToCluster.Values()
}

// HasNumbers returns true if the string contains at least one digit.
func HasNumbers(s string) bool {
	for _, r := range s {
		if unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

// FastMatch finds the best match for tokens among the given cluster IDs.
func (d *drainBase) FastMatch(clusterIDs []int, tokens []string, simTh float64, includeParams bool, engine DrainEngine) *LogCluster {
	var maxSim float64 = -1
	maxParamCount := -1
	var maxCluster *LogCluster

	for _, clusterID := range clusterIDs {
		cluster := d.IDToCluster.Get(clusterID)
		if cluster == nil {
			continue
		}
		curSim, paramCount := engine.GetSeqDistance(cluster.LogTemplateTokens, tokens, includeParams)
		if curSim > maxSim || (curSim == maxSim && paramCount > maxParamCount) {
			maxSim = curSim
			maxParamCount = paramCount
			maxCluster = cluster
		}
	}

	if maxSim >= simTh {
		return maxCluster
	}
	return nil
}

// PrintTree prints the prefix tree structure.
func (d *drainBase) PrintTree(w io.Writer, maxClusters int) {
	if w == nil {
		w = os.Stdout
	}
	d.printNode("root", d.RootNode, 0, w, maxClusters)
}

func (d *drainBase) printNode(token string, node *Node, depth int, w io.Writer, maxClusters int) {
	indent := strings.Repeat("\t", depth)

	var outStr string
	if depth == 0 {
		outStr = fmt.Sprintf("%s<%s>", indent, token)
	} else if depth == 1 {
		isDigit := true
		for _, r := range token {
			if !unicode.IsDigit(r) {
				isDigit = false
				break
			}
		}
		if isDigit {
			outStr = fmt.Sprintf("%s<L=%s>", indent, token)
		} else {
			outStr = fmt.Sprintf("%s<%s>", indent, token)
		}
	} else {
		outStr = fmt.Sprintf("%s\"%s\"", indent, token)
	}

	if len(node.ClusterIDs) > 0 {
		outStr += fmt.Sprintf(" (cluster_count=%d)", len(node.ClusterIDs))
	}

	fmt.Fprintln(w, outStr)

	for childToken, child := range node.KeyToChildNode {
		d.printNode(childToken, child, depth+1, w, maxClusters)
	}

	limit := maxClusters
	if limit > len(node.ClusterIDs) {
		limit = len(node.ClusterIDs)
	}
	for _, cid := range node.ClusterIDs[:limit] {
		cluster := d.IDToCluster.Access(cid)
		if cluster != nil {
			fmt.Fprintf(w, "%s%s\n", strings.Repeat("\t", depth+1), cluster.String())
		}
	}
}

// GetContentAsTokens splits content into tokens using whitespace and extra delimiters.
func (d *drainBase) GetContentAsTokens(content string) []string {
	content = strings.TrimSpace(content)
	for _, delimiter := range d.ExtraDelimiters {
		content = strings.ReplaceAll(content, delimiter, " ")
	}
	if content == "" {
		return []string{}
	}
	return strings.Fields(content)
}

// addLogMessageCommon implements the common add_log_message logic that delegates to the engine.
func (d *drainBase) addLogMessageCommon(content string, engine DrainEngine) (*LogCluster, string) {
	contentTokens := d.GetContentAsTokens(content)

	d.Profiler.StartSection("tree_search")
	matchCluster := engine.TreeSearch(d.RootNode, contentTokens, d.SimTh, false)
	d.Profiler.EndSection()

	if matchCluster == nil {
		d.Profiler.StartSection("create_cluster")
		d.ClustersCounter++
		clusterID := d.ClustersCounter
		matchCluster = &LogCluster{
			LogTemplateTokens: make([]string, len(contentTokens)),
			ClusterID:         clusterID,
			Size:              1,
		}
		copy(matchCluster.LogTemplateTokens, contentTokens)
		d.IDToCluster.Put(clusterID, matchCluster)
		engine.AddSeqToPrefixTree(d.RootNode, matchCluster)
		d.Profiler.EndSection()
		return matchCluster, "cluster_created"
	}

	d.Profiler.StartSection("cluster_exist")
	newTemplateTokens := engine.CreateTemplate(contentTokens, matchCluster.LogTemplateTokens)
	updateType := "none"
	if !tokensEqual(newTemplateTokens, matchCluster.LogTemplateTokens) {
		matchCluster.LogTemplateTokens = newTemplateTokens
		updateType = "cluster_template_changed"
	}
	matchCluster.Size++
	// Touch cluster to update its state in the cache
	d.IDToCluster.Put(matchCluster.ClusterID, matchCluster)
	d.Profiler.EndSection()
	return matchCluster, updateType
}

func tokensEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// GetTotalClusterSize returns the total size of all clusters.
func (d *drainBase) GetTotalClusterSize() int {
	size := 0
	for _, c := range d.IDToCluster.Values() {
		size += c.Size
	}
	return size
}

// GetClustersIDsForSeqLen returns all cluster IDs under the node for the given first token.
func (d *drainBase) GetClustersIDsForSeqLen(seqFir string) []int {
	curNode, ok := d.RootNode.KeyToChildNode[seqFir]
	if !ok {
		return nil
	}

	var target []int
	appendClustersRecursive(curNode, &target)
	return target
}

func appendClustersRecursive(node *Node, idList *[]int) {
	*idList = append(*idList, node.ClusterIDs...)
	for _, child := range node.KeyToChildNode {
		appendClustersRecursive(child, idList)
	}
}

// Drain implements the standard Drain algorithm.
type Drain struct {
	drainBase
}

// NewDrain creates a new Drain instance with the given config.
func NewDrain(cfg DrainConfig) *Drain {
	if cfg.Depth == 0 {
		cfg.Depth = 4
	}
	if cfg.SimTh == 0 {
		cfg.SimTh = 0.4
	}
	if cfg.MaxChildren == 0 {
		cfg.MaxChildren = 100
	}
	if cfg.ParamStr == "" {
		cfg.ParamStr = "<*>"
	}
	return &Drain{
		drainBase: newDrainBase(cfg),
	}
}

func (d *Drain) AddLogMessage(content string) (*LogCluster, string) {
	return d.addLogMessageCommon(content, d)
}

func (d *Drain) TreeSearch(rootNode *Node, tokens []string, simTh float64, includeParams bool) *LogCluster {
	tokenCount := len(tokens)
	curNode, ok := rootNode.KeyToChildNode[fmt.Sprintf("%d", tokenCount)]
	if !ok {
		return nil
	}

	// handle case of empty log string
	if tokenCount == 0 {
		if len(curNode.ClusterIDs) > 0 {
			return d.IDToCluster.Get(curNode.ClusterIDs[0])
		}
		return nil
	}

	curNodeDepth := 1
	for _, token := range tokens {
		if curNodeDepth >= d.MaxNodeDepth {
			break
		}
		if curNodeDepth >= tokenCount {
			break
		}

		if next, ok := curNode.KeyToChildNode[token]; ok {
			curNode = next
		} else if next, ok := curNode.KeyToChildNode[d.ParamStr]; ok {
			curNode = next
		} else {
			return nil
		}
		curNodeDepth++
	}

	return d.FastMatch(curNode.ClusterIDs, tokens, simTh, includeParams, d)
}

func (d *Drain) AddSeqToPrefixTree(rootNode *Node, cluster *LogCluster) {
	tokenCount := len(cluster.LogTemplateTokens)
	tokenCountStr := fmt.Sprintf("%d", tokenCount)

	firstLayerNode, ok := rootNode.KeyToChildNode[tokenCountStr]
	if !ok {
		firstLayerNode = NewNode()
		rootNode.KeyToChildNode[tokenCountStr] = firstLayerNode
	}

	curNode := firstLayerNode

	// handle case of empty log string
	if tokenCount == 0 {
		curNode.ClusterIDs = []int{cluster.ClusterID}
		return
	}

	currentDepth := 1
	for _, token := range cluster.LogTemplateTokens {
		if currentDepth >= d.MaxNodeDepth || currentDepth >= tokenCount {
			// clean up stale clusters before adding
			newClusterIDs := make([]int, 0)
			for _, cid := range curNode.ClusterIDs {
				if d.IDToCluster.Contains(cid) {
					newClusterIDs = append(newClusterIDs, cid)
				}
			}
			newClusterIDs = append(newClusterIDs, cluster.ClusterID)
			curNode.ClusterIDs = newClusterIDs
			break
		}

		if _, exists := curNode.KeyToChildNode[token]; !exists {
			if d.ParametrizeNumericTokens && HasNumbers(token) {
				if _, hasParam := curNode.KeyToChildNode[d.ParamStr]; !hasParam {
					newNode := NewNode()
					curNode.KeyToChildNode[d.ParamStr] = newNode
					curNode = newNode
				} else {
					curNode = curNode.KeyToChildNode[d.ParamStr]
				}
			} else {
				if _, hasParam := curNode.KeyToChildNode[d.ParamStr]; hasParam {
					if len(curNode.KeyToChildNode) < d.MaxChildren {
						newNode := NewNode()
						curNode.KeyToChildNode[token] = newNode
						curNode = newNode
					} else {
						curNode = curNode.KeyToChildNode[d.ParamStr]
					}
				} else {
					if len(curNode.KeyToChildNode)+1 < d.MaxChildren {
						newNode := NewNode()
						curNode.KeyToChildNode[token] = newNode
						curNode = newNode
					} else if len(curNode.KeyToChildNode)+1 == d.MaxChildren {
						newNode := NewNode()
						curNode.KeyToChildNode[d.ParamStr] = newNode
						curNode = newNode
					} else {
						curNode = curNode.KeyToChildNode[d.ParamStr]
					}
				}
			}
		} else {
			curNode = curNode.KeyToChildNode[token]
		}

		currentDepth++
	}
}

// GetSeqDistance computes token-level similarity between a template and a log message.
func (d *Drain) GetSeqDistance(seq1, seq2 []string, includeParams bool) (float64, int) {
	if len(seq1) != len(seq2) {
		panic(fmt.Sprintf("seq1 and seq2 must have equal length, got %d and %d", len(seq1), len(seq2)))
	}

	if len(seq1) == 0 {
		return 1.0, 0
	}

	simTokens := 0
	paramCount := 0

	for i := range seq1 {
		if seq1[i] == d.ParamStr {
			paramCount++
			continue
		}
		if seq1[i] == seq2[i] {
			simTokens++
		}
	}

	if includeParams {
		simTokens += paramCount
	}

	return float64(simTokens) / float64(len(seq1)), paramCount
}

// CreateTemplate creates a merged template from two token sequences.
func (d *Drain) CreateTemplate(seq1, seq2 []string) []string {
	if len(seq1) != len(seq2) {
		panic("seq1 and seq2 must have equal length")
	}
	result := make([]string, len(seq1))
	for i := range seq1 {
		if seq1[i] == seq2[i] {
			result[i] = seq2[i]
		} else {
			result[i] = d.ParamStr
		}
	}
	return result
}

// Match matches content against existing clusters without creating new ones.
func (d *Drain) Match(content string, fullSearchStrategy string) *LogCluster {
	if fullSearchStrategy != "always" && fullSearchStrategy != "never" && fullSearchStrategy != "fallback" {
		panic("fullSearchStrategy must be 'always', 'never', or 'fallback'")
	}

	requiredSimTh := 1.0
	contentTokens := d.GetContentAsTokens(content)

	fullSearch := func() *LogCluster {
		allIDs := d.GetClustersIDsForSeqLen(fmt.Sprintf("%d", len(contentTokens)))
		return d.FastMatch(allIDs, contentTokens, requiredSimTh, true, d)
	}

	if fullSearchStrategy == "always" {
		return fullSearch()
	}

	matchCluster := d.TreeSearch(d.RootNode, contentTokens, requiredSimTh, true)
	if matchCluster != nil {
		return matchCluster
	}

	if fullSearchStrategy == "never" {
		return nil
	}

	return fullSearch()
}
