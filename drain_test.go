// SPDX-License-Identifier: MIT

package drain3

import (
	"strings"
	"testing"
)

func TestAddShorterThanDepthMessage(t *testing.T) {
	model := NewDrain(DrainConfig{Depth: 4, SimTh: 0.4, MaxChildren: 100, ParamStr: "<*>"})
	cluster, changeType := model.AddLogMessage("hello")
	if changeType != "cluster_created" {
		t.Errorf("expected cluster_created, got %s", changeType)
	}
	t.Log(cluster)

	cluster, changeType = model.AddLogMessage("hello")
	if changeType != "none" {
		t.Errorf("expected none, got %s", changeType)
	}

	cluster, changeType = model.AddLogMessage("otherword")
	if changeType != "cluster_created" {
		t.Errorf("expected cluster_created, got %s", changeType)
	}

	if model.GetStore().Len() != 2 {
		t.Errorf("expected 2 clusters, got %d", model.GetStore().Len())
	}
}

func TestAddLogMessage(t *testing.T) {
	model := NewDrain(DefaultDrainConfig())
	entries := strings.Split(strings.TrimSpace(`
Dec 10 07:07:38 LabSZ sshd[24206]: input_userauth_request: invalid user test9 [preauth]
Dec 10 07:08:28 LabSZ sshd[24208]: input_userauth_request: invalid user webmaster [preauth]
Dec 10 09:12:32 LabSZ sshd[24490]: Failed password for invalid user ftpuser from 0.0.0.0 port 62891 ssh2
Dec 10 09:12:35 LabSZ sshd[24492]: Failed password for invalid user pi from 0.0.0.0 port 49289 ssh2
Dec 10 09:12:44 LabSZ sshd[24501]: Failed password for invalid user ftpuser from 0.0.0.0 port 60836 ssh2
Dec 10 07:28:03 LabSZ sshd[24245]: input_userauth_request: invalid user pgadmin [preauth]`), "\n")

	expected := strings.Split(strings.TrimSpace(`
Dec 10 07:07:38 LabSZ sshd[24206]: input_userauth_request: invalid user test9 [preauth]
Dec 10 <*> LabSZ <*> input_userauth_request: invalid user <*> [preauth]
Dec 10 09:12:32 LabSZ sshd[24490]: Failed password for invalid user ftpuser from 0.0.0.0 port 62891 ssh2
Dec 10 <*> LabSZ <*> Failed password for invalid user <*> from 0.0.0.0 port <*> ssh2
Dec 10 <*> LabSZ <*> Failed password for invalid user <*> from 0.0.0.0 port <*> ssh2
Dec 10 <*> LabSZ <*> input_userauth_request: invalid user <*> [preauth]`), "\n")

	var actual []string
	for _, entry := range entries {
		cluster, _ := model.AddLogMessage(strings.TrimSpace(entry))
		actual = append(actual, cluster.GetTemplate())
	}

	for i := range expected {
		exp := strings.TrimSpace(expected[i])
		if actual[i] != exp {
			t.Errorf("entry %d: expected %q, got %q", i, exp, actual[i])
		}
	}

	if model.GetTotalClusterSize() != 6 {
		t.Errorf("expected total cluster size 6, got %d", model.GetTotalClusterSize())
	}
}

func TestAddLogMessageSim75(t *testing.T) {
	model := NewDrain(DrainConfig{
		Depth:       4,
		SimTh:       0.75,
		MaxChildren: 100,
		ParamStr:    "<*>",
	})
	entries := strings.Split(strings.TrimSpace(`
Dec 10 07:07:38 LabSZ sshd[24206]: input_userauth_request: invalid user test9 [preauth]
Dec 10 07:08:28 LabSZ sshd[24208]: input_userauth_request: invalid user webmaster [preauth]
Dec 10 09:12:32 LabSZ sshd[24490]: Failed password for invalid user ftpuser from 0.0.0.0 port 62891 ssh2
Dec 10 09:12:35 LabSZ sshd[24492]: Failed password for invalid user pi from 0.0.0.0 port 49289 ssh2
Dec 10 09:12:44 LabSZ sshd[24501]: Failed password for invalid user ftpuser from 0.0.0.0 port 60836 ssh2
Dec 10 07:28:03 LabSZ sshd[24245]: input_userauth_request: invalid user pgadmin [preauth]`), "\n")

	expected := strings.Split(strings.TrimSpace(`
Dec 10 07:07:38 LabSZ sshd[24206]: input_userauth_request: invalid user test9 [preauth]
Dec 10 07:08:28 LabSZ sshd[24208]: input_userauth_request: invalid user webmaster [preauth]
Dec 10 09:12:32 LabSZ sshd[24490]: Failed password for invalid user ftpuser from 0.0.0.0 port 62891 ssh2
Dec 10 <*> LabSZ <*> Failed password for invalid user <*> from 0.0.0.0 port <*> ssh2
Dec 10 <*> LabSZ <*> Failed password for invalid user <*> from 0.0.0.0 port <*> ssh2
Dec 10 07:28:03 LabSZ sshd[24245]: input_userauth_request: invalid user pgadmin [preauth]`), "\n")

	var actual []string
	for _, entry := range entries {
		cluster, _ := model.AddLogMessage(strings.TrimSpace(entry))
		actual = append(actual, cluster.GetTemplate())
	}

	for i := range expected {
		exp := strings.TrimSpace(expected[i])
		if actual[i] != exp {
			t.Errorf("entry %d: expected %q, got %q", i, exp, actual[i])
		}
	}

	if model.GetTotalClusterSize() != 6 {
		t.Errorf("expected total cluster size 6, got %d", model.GetTotalClusterSize())
	}
}

func TestMaxClusters(t *testing.T) {
	maxClusters := 1
	model := NewDrain(DrainConfig{
		Depth:       4,
		SimTh:       0.4,
		MaxChildren: 100,
		MaxClusters: &maxClusters,
		ParamStr:    "<*>",
	})
	entries := []string{
		"A format 1",
		"A format 2",
		"B format 1",
		"B format 2",
		"A format 3",
	}
	expected := []string{
		"A format 1",
		"A format <*>",
		"B format 1",
		"B format <*>",
		"A format 3",
	}

	var actual []string
	for _, entry := range entries {
		cluster, _ := model.AddLogMessage(strings.TrimSpace(entry))
		actual = append(actual, cluster.GetTemplate())
	}

	for i := range expected {
		if actual[i] != expected[i] {
			t.Errorf("entry %d: expected %q, got %q", i, expected[i], actual[i])
		}
	}

	if model.GetTotalClusterSize() != 1 {
		t.Errorf("expected total cluster size 1, got %d", model.GetTotalClusterSize())
	}
}

func TestMaxClustersLRUMultipleLeafNodes(t *testing.T) {
	maxClusters := 2
	model := NewDrain(DrainConfig{
		Depth:       4,
		SimTh:       0.4,
		MaxChildren: 100,
		MaxClusters: &maxClusters,
		ParamStr:    "*",
	})
	entries := []string{
		"A A A",
		"A A B",
		"B A A",
		"B A B",
		"C A A",
		"C A B",
		"B A A",
		"A A A",
	}
	expected := []string{
		"A A A",
		"A A *",
		"B A A",
		"B A *",
		"C A A",
		"C A *",
		"B A *",
		"A A A",
	}

	var actual []string
	for _, entry := range entries {
		cluster, _ := model.AddLogMessage(entry)
		actual = append(actual, cluster.GetTemplate())
	}

	for i := range expected {
		if actual[i] != expected[i] {
			t.Errorf("entry %d: expected %q, got %q", i, expected[i], actual[i])
		}
	}

	if model.GetTotalClusterSize() != 4 {
		t.Errorf("expected total cluster size 4, got %d", model.GetTotalClusterSize())
	}
}

func TestMaxClustersLRUSingleLeafNode(t *testing.T) {
	maxClusters := 2
	model := NewDrain(DrainConfig{
		Depth:       4,
		SimTh:       0.4,
		MaxChildren: 100,
		MaxClusters: &maxClusters,
		ParamStr:    "*",
	})
	entries := []string{
		"A A A",
		"A A B",
		"A B A",
		"A B B",
		"A C A",
		"A C B",
		"A B A",
		"A A A",
	}
	expected := []string{
		"A A A",
		"A A *",
		"A B A",
		"A B *",
		"A C A",
		"A C *",
		"A B *",
		"A A A",
	}

	var actual []string
	for _, entry := range entries {
		cluster, _ := model.AddLogMessage(entry)
		actual = append(actual, cluster.GetTemplate())
	}

	for i := range expected {
		if actual[i] != expected[i] {
			t.Errorf("entry %d: expected %q, got %q", i, expected[i], actual[i])
		}
	}
}

func TestMatchOnly(t *testing.T) {
	model := NewDrain(DefaultDrainConfig())
	model.AddLogMessage("aa aa aa")
	model.AddLogMessage("aa aa bb")
	model.AddLogMessage("aa aa cc")
	model.AddLogMessage("xx yy zz")

	c := model.Match("aa aa tt", "never")
	if c == nil || c.ClusterID != 1 {
		t.Errorf("expected cluster 1, got %v", c)
	}

	c = model.Match("xx yy zz", "never")
	if c == nil || c.ClusterID != 2 {
		t.Errorf("expected cluster 2, got %v", c)
	}

	c = model.Match("xx yy rr", "never")
	if c != nil {
		t.Errorf("expected nil, got %v", c)
	}

	c = model.Match("nothing", "never")
	if c != nil {
		t.Errorf("expected nil, got %v", c)
	}
}

func TestCreateTemplate(t *testing.T) {
	model := NewDrain(DrainConfig{Depth: 4, SimTh: 0.4, MaxChildren: 100, ParamStr: "*"})

	seq1 := []string{"aa", "bb", "dd"}
	seq2 := []string{"aa", "bb", "cc"}

	template := model.CreateTemplate(seq1, seq2)
	expected := []string{"aa", "bb", "*"}
	for i := range expected {
		if template[i] != expected[i] {
			t.Errorf("expected %v, got %v", expected, template)
			break
		}
	}

	template = model.CreateTemplate(seq1, seq1)
	for i := range seq1 {
		if template[i] != seq1[i] {
			t.Errorf("expected %v, got %v", seq1, template)
			break
		}
	}

	// Test for unequal length - should panic
	defer func() {
		if r := recover(); r == nil {
			t.Errorf("expected panic for unequal lengths")
		}
	}()
	model.CreateTemplate(seq1, []string{"aa"})
}
