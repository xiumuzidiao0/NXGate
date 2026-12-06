package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"aimili-vpngate-go/pkg/config"
	"aimili-vpngate-go/pkg/nodes"
)

const (
	minMirrorNodeCount = 10
	maxMirrorBytes     = 10 * 1024 * 1024 // 10 MB guard (official feed is ~1-2 MB)
)

type MirrorMeta struct {
	SchemaVersion int    `json:"schema_version"`
	Source        string `json:"source"`
	GeneratedAt   int64  `json:"generated_at"`
	GeneratedISO  string `json:"generated_at_iso"`
	RowCount      int    `json:"row_count"`
	ByteCount     int    `json:"byte_count"`
	SHA256        string `json:"sha256"`
}

func main() {
	cfg := config.LoadConfig()
	fetcher := nodes.NewFetcher(cfg.ApiURL, "", nil)

	fmt.Println("[Mirror] 正在从 VPNGate 官方上游抓取最新节点数据...")
	const maxAttempts = 3
	var (
		result *nodes.FetchResult
		err    error
	)
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		result, err = fetcher.FetchOfficialNodes(ctx)
		cancel()
		if err == nil {
			break
		}
		if attempt < maxAttempts {
			backoff := time.Duration(attempt*3) * time.Second
			fmt.Printf("[Mirror] 第 %d/%d 次抓取失败: %v，%s 后重试...\n", attempt, maxAttempts, err, backoff)
			time.Sleep(backoff)
		}
	}
	if err != nil {
		fmt.Printf("[Mirror] 抓取失败: %v\n", err)
		os.Exit(1)
	}

	if len(result.Data) > maxMirrorBytes {
		fmt.Printf("[Mirror] 数据体积异常 (%d 字节 > 上限 %d 字节)，已中止写入防止污染镜像分支\n", len(result.Data), maxMirrorBytes)
		os.Exit(1)
	}

	parsed, err := nodes.ParseVPNGateCSV(result.Data, 0)
	if err != nil {
		fmt.Printf("[Mirror] 数据校验失败: %v\n", err)
		os.Exit(1)
	}
	if len(parsed) < minMirrorNodeCount {
		fmt.Printf("[Mirror] 有效节点数过少 (%d < 下限 %d)，已中止写入以保留现有镜像\n", len(parsed), minMirrorNodeCount)
		os.Exit(1)
	}

	// #nosec G301 -- mirror files are public data intended for HTTP distribution.
	_ = os.MkdirAll("mirror", 0755)
	// #nosec G306 -- mirror files are public data intended for HTTP distribution.
	if err := os.WriteFile("mirror/vpngate.csv", result.Data, 0644); err != nil {
		fmt.Printf("[Mirror] 写入 mirror/vpngate.csv 失败: %v\n", err)
		os.Exit(1)
	}

	// Write compressed mirror file (vpngate.csv.gz) for high-speed transfer
	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	_, _ = gw.Write(result.Data)
	_ = gw.Close()
	// #nosec G306 -- mirror files are public data intended for HTTP distribution.
	_ = os.WriteFile("mirror/vpngate.csv.gz", gzBuf.Bytes(), 0644)

	sum := sha256.Sum256(result.Data)
	now := time.Now()
	meta := MirrorMeta{
		SchemaVersion: 1,
		Source:        result.Source,
		GeneratedAt:   now.Unix(),
		GeneratedISO:  now.UTC().Format(time.RFC3339),
		RowCount:      len(parsed),
		ByteCount:     len(result.Data),
		SHA256:        hex.EncodeToString(sum[:]),
	}

	metaBytes, _ := json.MarshalIndent(meta, "", "  ")
	// #nosec G306 -- mirror files are public data intended for HTTP distribution.
	_ = os.WriteFile("mirror/vpngate.meta.json", append(metaBytes, '\n'), 0644)

	fmt.Printf("[Mirror] 成功生成镜像！共 %d 个有效节点，文件大小: %d 字节，哈希: %s\n", len(parsed), len(result.Data), meta.SHA256[:12])
}
