package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type API struct {
	manager      *Manager
	saveConfig   func(Config) error
	applyNetwork func(Config) error
}

// main 启动本地管理接口和后台巡检。
func main() {
	rpc := flag.Bool("rpc", false, "处理 rpcd 请求")
	importConfig := flag.String("import-config", "", "导入拨号配置到 UCI")
	usbOnly := flag.Bool("discover", false, "仅列出 USB 模组及接口")
	flag.Parse()
	if *rpc {
		if err := runRPC(flag.Args()); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *usbOnly {
		devices, err := discover("/sys")
		if err != nil {
			log.Fatal(err)
		}
		if err := json.NewEncoder(os.Stdout).Encode(devices); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *importConfig != "" {
		cfg := defaults
		data, err := os.ReadFile(*importConfig)
		if err != nil {
			log.Fatal(err)
		}
		if err := json.Unmarshal(data, &cfg); err != nil {
			log.Fatal(err)
		}
		if err := cfg.validate(); err != nil {
			log.Fatal(err)
		}
		if err := saveUCIConfig(cfg); err != nil {
			log.Fatal(err)
		}
		return
	}
	cfg, configured, err := loadUCIConfig()
	if err != nil {
		log.Fatal(err)
	}
	manager := newManager(OpenWrt{}, cfg)
	handler := &API{manager: manager, saveConfig: saveUCIConfig, applyNetwork: configureNetwork}
	if err := os.MkdirAll(filepath.Dir(socketPath), 0700); err != nil {
		log.Fatal(err)
	}
	if peer, err := net.DialTimeout("unix", socketPath, time.Second); err == nil {
		peer.Close()
		log.Fatal("FM350-GL 服务已运行")
	}
	if err := os.Remove(socketPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Fatal(err)
	}
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		log.Fatal(err)
	}
	if configured {
		if err := configureNetwork(cfg); err != nil {
			manager.journal.add("warn", err.Error())
		}
	}
	go manager.watch()
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		IdleTimeout: 45 * time.Second, MaxHeaderBytes: 8192}
	manager.journal.add("info", "FM350-GL 服务已启动")
	log.Fatal(server.Serve(listener))
}

// ServeHTTP 处理由 rpcd 经私有 Unix 套接字转发的 JSON 请求。
func (api *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	m := api.manager
	if r.Method == http.MethodGet {
		switch r.URL.Path {
		case "/api/status":
			m.view.RLock()
			status := m.snapshot
			m.view.RUnlock()
			if status.Devices == nil {
				status.Devices = []Device{}
			}
			writeJSON(w, http.StatusOK, status)
		case "/api/config":
			m.view.RLock()
			config := m.config
			m.view.RUnlock()
			writeJSON(w, http.StatusOK, config)
		case "/api/logs":
			writeJSON(w, http.StatusOK, map[string][]Event{"events": m.journal.recent()})
		default:
			http.NotFound(w, r)
		}
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "请求来源无效"})
		return
	}
	if r.Header.Get("Content-Type") != "application/json" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求必须使用 JSON"})
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil || !json.Valid(body) || !strings.HasPrefix(strings.TrimSpace(string(body)), "{") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON 请求格式无效或过大"})
		return
	}
	// 串口和值守共享同一把锁。运行中的操作结束后接受下一条请求。
	if !m.io.TryLock() {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "正在巡检或执行另一项操作，请重试"})
		return
	}
	defer m.io.Unlock()
	result, err := api.action(r.URL.Path, body)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// action 保存拨号参数，或向当前选中的模组提交一项操作。
func (api *API) action(path string, body []byte) (any, error) {
	m := api.manager
	cfg := m.config
	ok := map[string]bool{"ok": true}
	if path == "/api/config" {
		if err := json.Unmarshal(body, &cfg); err != nil {
			return nil, fmt.Errorf("配置格式无效：%w", err)
		}
		if err := cfg.validate(); err != nil {
			return nil, err
		}
		if err := api.applyNetwork(cfg); err != nil {
			return nil, err
		}
		if err := api.saveConfig(cfg); err != nil {
			_ = api.applyNetwork(m.config)
			m.refresh()
			return nil, err
		}
		m.view.Lock()
		m.config = cfg
		m.view.Unlock()
		m.published, m.wantDial, m.failures, m.noAddress, m.retryAt = "", false, 0, 0, time.Time{}
		m.journal.add("info", fmt.Sprintf("拨号配置已保存，自动拨号=%t", cfg.Auto))
		m.refresh()
		return ok, nil
	}

	devices, err := m.platform.Discover()
	if err != nil {
		return nil, err
	}
	device := selectDevice(devices, cfg.USBPath)
	if device == nil || device.Port == "" {
		return nil, errors.New("FM350-GL AT 端口不可用")
	}
	if path == "/api/at" {
		var request struct {
			Input string `json:"input"`
		}
		if err := json.Unmarshal(body, &request); err != nil {
			return nil, err
		}
		input := strings.TrimSpace(request.Input)
		if len(input) < 2 || len(input) > 256 || !strings.EqualFold(input[:2], "AT") ||
			strings.IndexFunc(input, func(c rune) bool { return c < ' ' || c > '~' }) >= 0 {
			return nil, errors.New("请输入一行 AT 命令")
		}
		m.refresh()
		reply, err := m.platform.Command(device.Port, input, 12*time.Second)
		if err != nil {
			m.journal.add("warn", "手动 AT 请求失败")
		} else {
			m.journal.add("info", "手动 AT 请求已完成")
		}
		return reply, err
	}
	if path != "/api/connect" && path != "/api/disconnect" {
		return nil, errors.New("操作不存在")
	}
	if path == "/api/connect" {
		if err := api.applyNetwork(cfg); err != nil {
			return nil, err
		}
		m.wantDial, m.retryAt, m.failures = true, time.Time{}, 0
		m.journal.add("info", "收到手动拨号请求")
		m.refresh()
		return ok, nil
	}
	cfg.Auto = false
	if err := api.saveConfig(cfg); err != nil {
		return nil, err
	}
	m.view.Lock()
	m.config = cfg
	m.view.Unlock()
	m.wantDial, m.retryAt, m.failures = false, time.Time{}, 0
	m.refresh()
	m.journal.add("info", "收到手动断开请求，自动拨号已关闭")
	if err := m.requireOK(device.Port, "AT+CGACT=0,"+strconv.Itoa(cfg.CID), 12*time.Second); err != nil {
		m.journal.add("warn", "手动断开失败："+err.Error())
		return nil, err
	}
	if m.platform.Status(cfg.WAN).Proto != "fm350" {
		return ok, nil
	}
	return ok, m.withdraw()
}
