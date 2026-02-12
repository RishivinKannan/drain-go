// SPDX-License-Identifier: MIT
//
// Batch file processing demo for drain3.
// Downloads the SSH.log dataset and processes it, showing throughput and clusters.

package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	drain3 "github.com/rishivinkannan/go-drain"
)

func main() {
	inGzFile := "SSH.tar.gz"
	inLogFile := "SSH.log"

	// Download and extract if needed
	if _, err := os.Stat(inLogFile); os.IsNotExist(err) {
		fmt.Printf("Downloading file %s\n", inGzFile)
		if err := downloadFile(inGzFile, fmt.Sprintf("https://zenodo.org/record/3227177/files/%s", inGzFile)); err != nil {
			log.Fatalf("Failed to download: %v", err)
		}
		fmt.Printf("Extracting file %s\n", inGzFile)
		cmd := exec.Command("tar", "-xvzf", inGzFile)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			log.Fatalf("Failed to extract: %v", err)
		}
	}

	config := drain3.NewTemplateMinerConfig()

	// Load config from drain3.ini relative to examples directory
	_, filename, _, _ := runtime.Caller(0)
	configPath := filepath.Join(filepath.Dir(filename), "..", "drain3.ini")
	if err := config.LoadConfig(configPath); err != nil {
		log.Printf("Warning: could not load config: %v (using defaults)", err)
	}

	config.ProfilingEnabled = true

	templateMiner := drain3.NewTemplateMiner(nil, config)

	// Read all lines
	f, err := os.Open(inLogFile)
	if err != nil {
		log.Fatalf("Failed to open file: %v", err)
	}
	defer f.Close()

	var lines []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}

	startTime := time.Now()
	batchStartTime := startTime
	batchSize := 10000
	lineCount := 0

	for _, line := range lines {
		line = strings.TrimRight(line, "\r\n")
		// Extract message after ": " separator (like the Python version)
		if idx := strings.Index(line, ": "); idx >= 0 {
			line = line[idx+2:]
		}

		result := templateMiner.AddLogMessage(line)
		lineCount++

		if lineCount%batchSize == 0 {
			timeTook := time.Since(batchStartTime).Seconds()
			rate := float64(batchSize) / timeTook
			fmt.Printf("Processing line: %d, rate %.1f lines/sec, %d clusters so far.\n",
				lineCount, rate, len(templateMiner.Drain.Clusters()))
			batchStartTime = time.Now()
		}

		if changeType, ok := result["change_type"].(string); ok && changeType != "none" {
			resultJSON, _ := json.Marshal(result)
			fmt.Printf("Input (%d): %s\n", lineCount, line)
			fmt.Printf("Result: %s\n", string(resultJSON))
		}
	}

	timeTook := time.Since(startTime).Seconds()
	rate := float64(lineCount) / timeTook
	fmt.Printf("--- Done processing file in %.2f sec. Total of %d lines, rate %.1f lines/sec, %d clusters\n",
		timeTook, lineCount, rate, len(templateMiner.Drain.Clusters()))

	// Sort clusters by size (descending)
	clusters := templateMiner.Drain.Clusters()
	sort.Slice(clusters, func(i, j int) bool {
		return clusters[i].Size > clusters[j].Size
	})
	for _, cluster := range clusters {
		fmt.Printf("ID=%-8d : size=%-12d : %s\n", cluster.ClusterID, cluster.Size, cluster.GetTemplate())
	}

	fmt.Println("Prefix Tree:")
	templateMiner.Drain.PrintTree(os.Stdout, 0)

	templateMiner.Profiler.Report(0)
}

func downloadFile(filepath string, url string) error {
	resp, err := http.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	out, err := os.Create(filepath)
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, resp.Body)
	return err
}
