// SPDX-License-Identifier: MIT
//
// Interactive stdin demo for drain3.
// Reads log lines from stdin in training mode, then switches to inference mode.

package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	drain3 "github.com/rishivinkannan/go-drain"
)

func main() {
	persistenceType := "FILE" // Options: "NONE", "FILE"

	var persistence drain3.PersistenceHandler
	switch persistenceType {
	case "FILE":
		persistence = drain3.NewFilePersistence("drain3_state.bin")
	default:
		persistence = nil
	}

	config := drain3.NewTemplateMinerConfig()

	// Load config from drain3.ini relative to examples directory
	_, filename, _, _ := runtime.Caller(0)
	configPath := filepath.Join(filepath.Dir(filename), "..", "drain3.ini")
	if err := config.LoadConfig(configPath); err != nil {
		log.Printf("Warning: could not load config: %v (using defaults)", err)
	}

	config.ProfilingEnabled = false

	templateMiner := drain3.NewTemplateMiner(persistence, config)
	fmt.Printf("Drain3 started with '%s' persistence\n", persistenceType)
	fmt.Printf("%d masking instructions are in use\n", len(config.MaskingInstructions))
	fmt.Printf("Starting training mode. Reading from stdin ('q' to finish)\n")

	scanner := bufio.NewScanner(os.Stdin)

	// Training mode
	for {
		fmt.Print("> ")
		if !scanner.Scan() {
			break
		}
		logLine := scanner.Text()
		if logLine == "q" {
			break
		}

		result := templateMiner.AddLogMessage(logLine)
		resultJSON, _ := json.Marshal(result)
		fmt.Println(string(resultJSON))

		template := result["template_mined"].(string)
		params := templateMiner.ExtractParameters(template, logLine, false)
		if params != nil {
			paramStrs := make([]string, len(params))
			for i, p := range params {
				paramStrs[i] = fmt.Sprintf("{value: %q, mask_name: %q}", p.Value, p.MaskName)
			}
			fmt.Printf("Parameters: [%s]\n", strings.Join(paramStrs, ", "))
		} else {
			fmt.Println("Parameters: []")
		}
	}

	fmt.Println("Training done. Mined clusters:")
	clusters := templateMiner.Drain.Clusters()
	sort.Slice(clusters, func(i, j int) bool {
		return clusters[i].ClusterID < clusters[j].ClusterID
	})
	for _, cluster := range clusters {
		fmt.Printf("ID=%-8d : size=%-12d : %s\n", cluster.ClusterID, cluster.Size, cluster.GetTemplate())
	}

	// Inference mode
	fmt.Println("Starting inference mode, matching to pre-trained clusters. Input log lines or 'q' to finish")
	for {
		fmt.Print("> ")
		if !scanner.Scan() {
			break
		}
		logLine := scanner.Text()
		if logLine == "q" {
			break
		}

		cluster := templateMiner.Match(logLine, "never")
		if cluster == nil {
			fmt.Println("No match found")
		} else {
			template := cluster.GetTemplate()
			fmt.Printf("Matched template #%d: %s\n", cluster.ClusterID, template)
			params := templateMiner.GetParameterList(template, logLine)
			fmt.Printf("Parameters: %v\n", params)
		}
	}
}
