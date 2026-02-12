// SPDX-License-Identifier: MIT
// This file implements the Drain algorithm for log parsing using Jaccard similarity.
// Based on https://github.com/logpai/logparser/blob/master/logparser/Drain/Drain.py by LogPAI team

package drain3

import "io"

// JaccardDrain implements the Drain algorithm using Jaccard similarity.
// Unlike standard Drain, it uses the first token (not token count) as the first tree level,
// and applies Jaccard set similarity for matching.
type JaccardDrain struct {
	drainBase
}

// NewJaccardDrain creates a new JaccardDrain instance.
func NewJaccardDrain(cfg DrainConfig) *JaccardDrain {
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
	return &JaccardDrain{
		drainBase: newDrainBase(cfg),
	}
}

func (d *JaccardDrain) AddLogMessage(content string) (*LogCluster, string) {
	return d.addLogMessageCommon(content, d)
}

func (d *JaccardDrain) TreeSearch(rootNode *Node, tokens []string, simTh float64, includeParams bool) *LogCluster {
	tokenCount := len(tokens)

	var tokenFirst string
	if len(tokens) == 0 {
		tokenFirst = ""
	} else {
		tokenFirst = tokens[0]
	}

	curNode, ok := rootNode.KeyToChildNode[tokenFirst]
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
	for _, token := range tokens[1:] {
		if curNodeDepth >= d.MaxNodeDepth {
			break
		}
		if curNodeDepth >= tokenCount-1 {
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

func (d *JaccardDrain) AddSeqToPrefixTree(rootNode *Node, cluster *LogCluster) {
	tokenCount := len(cluster.LogTemplateTokens)

	var tokenFirst string
	if len(cluster.LogTemplateTokens) == 0 {
		tokenFirst = ""
	} else {
		tokenFirst = cluster.LogTemplateTokens[0]
	}

	firstLayerNode, ok := rootNode.KeyToChildNode[tokenFirst]
	if !ok {
		firstLayerNode = NewNode()
		rootNode.KeyToChildNode[tokenFirst] = firstLayerNode
	}

	curNode := firstLayerNode

	// handle case of empty log string
	if tokenCount == 0 {
		curNode.ClusterIDs = []int{cluster.ClusterID}
		return
	}

	// only one word - add into current node
	if tokenCount == 1 {
		newClusterIDs := make([]int, 0)
		for _, cid := range curNode.ClusterIDs {
			if d.IDToCluster.Contains(cid) {
				newClusterIDs = append(newClusterIDs, cid)
			}
		}
		newClusterIDs = append(newClusterIDs, cluster.ClusterID)
		curNode.ClusterIDs = newClusterIDs
	}

	currentDepth := 1
	for _, token := range cluster.LogTemplateTokens[1:] {
		if currentDepth >= d.MaxNodeDepth || currentDepth >= tokenCount-1 {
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

// GetSeqDistance computes Jaccard similarity between a template and a log message.
func (d *JaccardDrain) GetSeqDistance(seq1, seq2 []string, includeParams bool) (float64, int) {
	if len(seq1) == 0 {
		return 1.0, 0
	}

	paramCount := 0
	for _, token := range seq1 {
		if token == d.ParamStr {
			paramCount++
		}
	}

	// If same length and has params, remove param positions from seq2
	workSeq2 := seq2
	if len(seq1) == len(seq2) && paramCount > 0 {
		filtered := make([]string, 0, len(seq2))
		for i, x := range seq2 {
			if seq1[i] != d.ParamStr {
				filtered = append(filtered, x)
			}
		}
		workSeq2 = filtered
	}

	// If include_params, filter out param_str from seq1
	workSeq1 := seq1
	if includeParams {
		filtered := make([]string, 0, len(seq1))
		for _, x := range seq1 {
			if x != d.ParamStr {
				filtered = append(filtered, x)
			}
		}
		workSeq1 = filtered
	}

	// Jaccard coefficient
	set1 := makeStringSet(workSeq1)
	set2 := makeStringSet(workSeq2)

	intersection := 0
	for k := range set1 {
		if _, ok := set2[k]; ok {
			intersection++
		}
	}

	union := make(map[string]bool)
	for k := range set1 {
		union[k] = true
	}
	for k := range set2 {
		union[k] = true
	}

	if len(union) == 0 {
		return 0, paramCount
	}

	retVal := float64(intersection) / float64(len(union))

	// Gain applied to calculated value
	retVal = retVal * 1.3
	if retVal > 1 {
		retVal = 1
	}

	return retVal, paramCount
}

func makeStringSet(s []string) map[string]bool {
	set := make(map[string]bool, len(s))
	for _, v := range s {
		set[v] = true
	}
	return set
}

// CreateTemplate creates a merged template from two sequences using Jaccard approach.
func (d *JaccardDrain) CreateTemplate(seq1, seq2 []string) []string {
	interSet := makeStringSet(seq1)
	for k := range interSet {
		found := false
		for _, v := range seq2 {
			if v == k {
				found = true
				break
			}
		}
		if !found {
			delete(interSet, k)
		}
	}

	if len(seq1) == len(seq2) {
		retVal := make([]string, len(seq2))
		copy(retVal, seq2)
		for i := range seq1 {
			if seq1[i] != seq2[i] {
				retVal[i] = d.ParamStr
			}
		}
		return retVal
	}

	// Take the template with longer length
	var retVal []string
	if len(seq1) > len(seq2) {
		retVal = make([]string, len(seq1))
		copy(retVal, seq1)
	} else {
		retVal = make([]string, len(seq2))
		copy(retVal, seq2)
	}
	for i, token := range retVal {
		if !interSet[token] {
			retVal[i] = d.ParamStr
		}
	}
	return retVal
}

// Match matches content against existing clusters.
func (d *JaccardDrain) Match(content string, fullSearchStrategy string) *LogCluster {
	if fullSearchStrategy != "always" && fullSearchStrategy != "never" && fullSearchStrategy != "fallback" {
		panic("fullSearchStrategy must be 'always', 'never', or 'fallback'")
	}

	requiredSimTh := 0.8
	contentTokens := d.GetContentAsTokens(content)

	fullSearch := func() *LogCluster {
		if len(contentTokens) == 0 {
			return nil
		}
		allIDs := d.GetClustersIDsForSeqLen(contentTokens[0])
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

// Override GetClustersIDsForSeqLen to use first token instead of token count
func (d *JaccardDrain) GetClustersIDsForSeqLen(seqFir string) []int {
	return d.drainBase.GetClustersIDsForSeqLen(seqFir)
}

// PrintTree prints the prefix tree structure.
func (d *JaccardDrain) PrintTree(w io.Writer, maxClusters int) {
	d.drainBase.PrintTree(w, maxClusters)
}
