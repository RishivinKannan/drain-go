# go-drain

A Go implementation of the [Drain3](https://github.com/logpai/Drain3) online log template mining algorithm. **Zero external dependencies** — only the Go standard library.

Drain is a streaming log parser that extracts templates (clusters) from a stream of log messages in real time. It uses a fixed-depth parse tree to efficiently group log messages into clusters, replacing variable parts with wildcards.

## How It Works

For the input:

```
connected to 10.0.0.1
connected to 192.168.0.1
Hex number 0xDEADBEAF
user davidoh logged in
user eranr logged in
```

Drain extracts the following templates:

```
ID=1     : size=2         : connected to <:IP:>
ID=2     : size=1         : Hex number <:HEX:>
ID=3     : size=2         : user <:*:> logged in
```

Variable parts like IP addresses and usernames are automatically detected and replaced with named wildcards. The algorithm learns incrementally — each new log message either matches an existing cluster or creates a new one.

### Algorithm Overview

```
                    ┌──────────────┐
    Log Message ───►│  Masking      │  Replace known patterns (IPs, numbers, hex)
                    │  (regex)      │  with named placeholders
                    └──────┬───────┘
                           │
                    ┌──────▼───────┐
                    │  Prefix Tree  │  Walk tree by token length → first token
                    │  Search       │  → find candidate cluster by similarity
                    └──────┬───────┘
                           │
              ┌────────────┼────────────┐
              │            │            │
        Match Found   Template Changed   New Cluster
        (none)        (update tokens)   (create leaf)
```

1. **Masking** — Regex-based replacement of known variable patterns (IPs, numbers, hex values) with named placeholders before parsing.
2. **Prefix Tree Search** — Messages are routed through a fixed-depth tree: first by token count, then by leading tokens. This narrows the search space dramatically.
3. **Similarity Matching** — Candidate clusters are compared using token-level similarity. If above the threshold (`sim_th`), the message joins the cluster and the template is updated.
4. **Template Evolution** — When a message matches a cluster but differs in some tokens, those tokens become wildcards (`<*>`), making the template more general over time.

## Installation

```bash
go get github.com/rishivinkannan/go-drain
```

## Quick Start

```go
package main

import (
    "fmt"
    drain3 "github.com/rishivinkannan/go-drain"
)

func main() {
    config := drain3.NewTemplateMinerConfig()
    miner := drain3.NewTemplateMiner(nil, config)

    logs := []string{
        "connected to 10.0.0.1",
        "connected to 192.168.0.1",
        "user davidoh logged in",
        "user eranr logged in",
    }

    for _, line := range logs {
        result := miner.AddLogMessage(line)
        fmt.Printf("[%s] cluster %d: %s\n",
            result["change_type"], result["cluster_id"], result["template_mined"])
    }

    fmt.Println("\nMined clusters:")
    for _, cluster := range miner.Drain.Clusters() {
        fmt.Printf("  ID=%-4d : size=%-4d : %s\n",
            cluster.ClusterID, cluster.Size, cluster.GetTemplate())
    }
}
```

Output:
```
[cluster_created] cluster 1: connected to 10.0.0.1
[cluster_template_changed] cluster 1: connected to <*>
[cluster_created] cluster 2: user davidoh logged in
[cluster_template_changed] cluster 2: user <*> logged in

Mined clusters:
  ID=1    : size=2    : connected to <*>
  ID=2    : size=2    : user <*> logged in
```

## Features

### Masking

Replace known variable patterns (IPs, numbers, hex values, etc.) with named placeholders before parsing. This dramatically improves template accuracy.

```go
config := drain3.NewTemplateMinerConfig()

// Add masking instructions
config.MaskingInstructions = []drain3.MaskingInstructor{
    drain3.NewRegexMaskingInstruction(`(\d{1,3}\.){3}\d{1,3}`, "IP"),
    drain3.NewRegexMaskingInstruction(`0[xX][a-fA-F0-9]+`, "HEX"),
    drain3.NewRegexMaskingInstruction(
        `((?<=[^A-Za-z0-9])|^)([\-\+]?\d+)((?=[^A-Za-z0-9])|$)`, "NUM"),
}
config.MaskPrefix = "<:"
config.MaskSuffix = ":>"

miner := drain3.NewTemplateMiner(nil, config)
result := miner.AddLogMessage("connected to 10.0.0.1")
// template_mined: "connected to <:IP:>"
```

> [!NOTE]
> Python lookbehind/lookahead regex patterns (like `(?<=...)` and `(?=...)`) are automatically converted to Go RE2-compatible equivalents at construction time.

### Configuration via INI File

Load configuration from an INI file matching the Python Drain3 format:

```ini
[SNAPSHOT]
snapshot_interval_minutes = 10
compress_state = True

[MASKING]
masking = [
    {"regex_pattern":"((?<=[^A-Za-z0-9])|^)(\\d{1,3}\\.\\d{1,3}\\.\\d{1,3}\\.\\d{1,3})((?=[^A-Za-z0-9])|$)", "mask_with": "IP"},
    {"regex_pattern":"((?<=[^A-Za-z0-9])|^)([\\-\\+]?\\d+)((?=[^A-Za-z0-9])|$)", "mask_with": "NUM"}
    ]
mask_prefix = <:
mask_suffix = :>

[DRAIN]
sim_th = 0.4
depth = 4
max_children = 100
max_clusters = 1024
extra_delimiters = ["_"]

[PROFILING]
enabled = True
report_sec = 30
```

```go
config := drain3.NewTemplateMinerConfig()
config.LoadConfig("drain3.ini")
miner := drain3.NewTemplateMiner(nil, config)
```

#### Configuration Parameters

| Section | Parameter | Default | Description |
|---------|-----------|---------|-------------|
| `DRAIN` | `sim_th` | `0.4` | Similarity threshold. Below this, a new cluster is created |
| `DRAIN` | `depth` | `4` | Max depth of the prefix tree (minimum 3) |
| `DRAIN` | `max_children` | `100` | Max children per internal tree node |
| `DRAIN` | `max_clusters` | unlimited | Max tracked clusters. Uses LRU eviction when reached |
| `DRAIN` | `extra_delimiters` | none | Additional delimiters for tokenization, e.g. `["_", ":"]` |
| `DRAIN` | `engine` | `Drain` | Algorithm variant: `Drain` or `JaccardDrain` |
| `MASKING` | `masking` | none | JSON array of `{"regex_pattern": "...", "mask_with": "..."}` |
| `MASKING` | `mask_prefix` / `mask_suffix` | `<` / `>` | Wrapper characters for masked parameters in templates |
| `SNAPSHOT` | `snapshot_interval_minutes` | `1` | Interval for periodic state snapshots |
| `SNAPSHOT` | `compress_state` | `True` | Whether to zlib-compress state before saving |
| `PROFILING` | `enabled` | `False` | Enable time-based profiling |
| `PROFILING` | `report_sec` | `30` | Interval between profiling reports |

### Persistence

Save and restore Drain state across restarts. State includes the prefix tree, all clusters, and message counts.

```go
// File-based persistence
persistence := drain3.NewFilePersistence("drain3_state.bin")
miner := drain3.NewTemplateMiner(persistence, config)

// State is automatically loaded on construction and saved on cluster changes
```

Available persistence handlers:

| Handler | Description |
|---------|-------------|
| `FilePersistence` | Save/load state to a file |
| `MemoryBufferPersistence` | In-memory storage (for testing) |
| `nil` | No persistence |

Snapshots are triggered on:
- **`cluster_created`** — A new template is discovered
- **`cluster_template_changed`** — An existing template is updated
- **`periodic`** — After the configured interval since last snapshot

Custom persistence can be implemented by satisfying the `PersistenceHandler` interface:

```go
type PersistenceHandler interface {
    SaveState(state []byte) error
    LoadState() ([]byte, error)
}
```

### Training vs. Inference Modes

```go
// Training: learns new clusters and updates existing templates
result := miner.AddLogMessage("user alice logged in")

// Inference: matches against learned clusters only, no learning
cluster := miner.Match("user bob logged in", "never")
if cluster != nil {
    fmt.Printf("Matched template #%d: %s\n", cluster.ClusterID, cluster.GetTemplate())
}
```

The `Match` function supports three `fullSearchStrategy` options:
- `"never"` — Only use the prefix tree (fastest)
- `"fallback"` — Try prefix tree first, then full scan if no match
- `"always"` — Always do a full scan of all clusters

### Parameter Extraction

Extract the variable parts from a log message, given its mined template:

```go
result := miner.AddLogMessage("user alice logged in 5 minutes ago")
template := result["template_mined"].(string) // "user <:*:> logged in <:NUM:> minutes ago"

params := miner.ExtractParameters(template, "user alice logged in 5 minutes ago", true)
for _, p := range params {
    fmt.Printf("  %s = %q\n", p.MaskName, p.Value)
}
// Output:
//   * = "alice"
//   NUM = "5"
```

The `exactMatching` parameter controls whether extraction uses the original masking regex patterns (more accurate) or a generic wildcard (faster).

### JaccardDrain Variant

An alternative engine that uses Jaccard similarity instead of token-level matching, with support for variable-length template merging:

```go
config := drain3.NewTemplateMinerConfig()
config.Engine = "JaccardDrain"
miner := drain3.NewTemplateMiner(nil, config)
```

### Memory Efficiency (LRU Eviction)

For unbounded log streams, set `max_clusters` to limit memory usage. When the limit is reached, the least recently used clusters are evicted:

```go
maxClusters := 1000
config.DrainMaxClusters = &maxClusters
```

### Profiling

Built-in time profiling for masking, Drain parsing, and state saving:

```go
config.ProfilingEnabled = true
config.ProfilingReportSec = 30  // Report every 30 seconds
miner := drain3.NewTemplateMiner(nil, config)

// After processing messages:
miner.Profiler.Report(0)  // Force immediate report
```

## Examples

### Interactive Stdin Demo

Reads log lines interactively — first in training mode, then inference mode:

```bash
go run ./examples/drain_stdin_demo/
```

```
Drain3 started with 'FILE' persistence
7 masking instructions are in use
Starting training mode. Reading from stdin ('q' to finish)
> connected to 10.0.0.1
{"change_type":"cluster_created","cluster_id":1, ...}
Parameters: [{value: "10.0.0.1", mask_name: "IP"}]
> connected to 192.168.0.1
{"change_type":"none","cluster_id":1, ...}
Parameters: [{value: "192.168.0.1", mask_name: "IP"}]
> q
Training done. Mined clusters:
ID=1     : size=2         : connected to <:IP:>
Starting inference mode...
> connected to 172.16.0.1
Matched template #1: connected to <:IP:>
Parameters: [172.16.0.1]
```

### Batch File Demo

Downloads and processes the SSH.log dataset (~600K lines), reporting throughput and clustering results:

```bash
go run ./examples/drain_bigfile_demo/
```

### Config File

An example `drain3.ini` with masking instructions for IPs, hex values, sequences, and numbers is provided in [examples/drain3.ini](examples/drain3.ini).

## API Reference

### Core Types

| Type | Description |
|------|-------------|
| `TemplateMiner` | Main entry point — wraps Drain with masking, persistence, and profiling |
| `TemplateMinerConfig` | Configuration container, loadable from INI files |
| `DrainEngine` | Interface implemented by `Drain` and `JaccardDrain` |
| `LogCluster` | A mined template with its token sequence, ID, and occurrence count |
| `LogMasker` | Applies regex-based masking instructions to log messages |
| `RegexMaskingInstruction` | A single masking rule (regex pattern → replacement name) |
| `PersistenceHandler` | Interface for state save/load |
| `ExtractedParameter` | A parameter value extracted from a log message with its mask name |

### Key Functions

```go
// Create and configure
config := drain3.NewTemplateMinerConfig()
config.LoadConfig("drain3.ini")
miner := drain3.NewTemplateMiner(persistence, config)

// Training mode
result := miner.AddLogMessage(logLine)
// result keys: "change_type", "cluster_id", "cluster_size", "template_mined", "cluster_count"

// Inference mode
cluster := miner.Match(logLine, "never")

// Parameter extraction
params := miner.ExtractParameters(template, logLine, exactMatching)
// Returns []ExtractedParameter with Value and MaskName fields

// State management
miner.SaveState("manual")
miner.LoadState()

// Inspection
clusters := miner.Drain.Clusters()
miner.Drain.PrintTree(os.Stdout, 0)
```

## Differences from Python Drain3

| Aspect | Python | Go |
|--------|--------|----|
| Regex engine | PCRE (backreferences supported) | RE2 (no backreferences, auto-converts lookbehinds) |
| State format | `jsonpickle` | `encoding/json` (not cross-compatible) |
| Persistence | File, Redis, Kafka, Memory | File, Memory |
| Dependencies | `cachetools`, `jsonpickle`, etc. | **Zero** — stdlib only |
| Configuration | Same INI format | Same INI format (custom parser for multiline JSON) |

## Testing

```bash
go test ./... -v
```

Runs 25 test functions covering all components (Drain, JaccardDrain, masking, TemplateMiner, parameter extraction).

## References

- Pinjia He, Jieming Zhu, Zibin Zheng, and Michael R. Lyu. [Drain: An Online Log Parsing Approach with Fixed Depth Tree](http://jiemingzhu.github.io/pub/pjhe_icws2017.pdf), Proceedings of the 24th International Conference on Web Services (ICWS), 2017.
- Original Python implementation: [logpai/Drain3](https://github.com/logpai/Drain3)

## License

MIT
