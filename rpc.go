package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"
)

const socketPath = "/var/run/fm350-gl/rpc.sock"

// runRPC 将 rpcd 已授权的请求转交给同一 Go 守护进程。
func runRPC(args []string) error {
	if len(args) == 1 && args[0] == "list" {
		_, err := fmt.Println(`{"status":{},"config":{},"logs":{},"set_config":{"config":""},"at":{"input":""},"connect":{},"disconnect":{}}`)
		return err
	}
	if len(args) != 2 || args[0] != "call" {
		return fmt.Errorf("rpcd 参数无效")
	}

	method, path := http.MethodPost, "/api/"+args[1]
	input := []byte("{}")
	switch args[1] {
	case "status", "config", "logs":
		method = http.MethodGet
	case "set_config", "at":
		data, err := io.ReadAll(io.LimitReader(os.Stdin, 8193))
		if err != nil || len(data) > 8192 {
			return rpcError("请求无效或过大")
		}
		if args[1] == "at" {
			input = data
		} else {
			var request struct {
				Config string `json:"config"`
			}
			if err := json.Unmarshal(data, &request); err != nil {
				return rpcError("配置格式无效")
			}
			input, path = []byte(request.Config), "/api/config"
		}
	case "connect", "disconnect":
	default:
		return rpcError("操作不存在")
	}
	client := &http.Client{Timeout: 22 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socketPath)
		},
	}}
	request, err := http.NewRequest(method, "http://localhost"+path, bytes.NewReader(input))
	if err != nil {
		return rpcError(err.Error())
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return rpcError("FM350-GL 服务不可用或操作超时")
	}
	defer response.Body.Close()
	_, err = io.Copy(os.Stdout, response.Body)
	return err
}

func rpcError(message string) error {
	return json.NewEncoder(os.Stdout).Encode(map[string]string{"error": message})
}
