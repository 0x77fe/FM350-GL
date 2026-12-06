package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const uciConfig = "fm350_gl"
const networkSetup = "/usr/libexec/fm350-gl-network"

// configOptions 将拨号选项映射到 OpenWrt UCI 字段。
func configOptions(cfg *Config) []struct {
	key   string
	field any
} {
	return []struct {
		key   string
		field any
	}{
		{"auto", &cfg.Auto}, {"usb_path", &cfg.USBPath}, {"wan", &cfg.WAN}, {"wan6", &cfg.IPv6WAN},
		{"cid", &cfg.CID}, {"apn", &cfg.APN}, {"pdp", &cfg.PDP}, {"interval", &cfg.Interval},
		{"retry", &cfg.Retry}, {"prefix", &cfg.Prefix}, {"gateway", &cfg.Gateway},
		{"gateway_host", &cfg.GatewayHost}, {"dns", &cfg.DNS}, {"default_route", &cfg.DefaultRoute},
	}
}

// loadUCIConfig 读取拨号配置，缺省字段采用程序默认值。
func loadUCIConfig() (Config, bool, error) {
	cfg := defaults
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := os.Stat("/etc/config/" + uciConfig); err != nil {
		if os.IsNotExist(err) {
			return cfg, false, nil
		}
		return cfg, false, err
	}
	output, err := exec.CommandContext(ctx, "uci", "-q", "show", uciConfig).Output()
	if err != nil {
		return cfg, false, fmt.Errorf("读取 UCI 拨号配置：%w", err)
	}

	const section = uciConfig + ".modem"
	values := make(map[string]string)
	configured := false
	for _, line := range strings.Split(string(output), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		if key == section {
			configured = value == "modem"
		}
		if option, ok := strings.CutPrefix(key, section+"."); ok {
			values[option] = strings.Trim(value, "'")
		}
	}
	for _, item := range configOptions(&cfg) {
		value, ok := values[item.key]
		if !ok {
			continue
		}
		switch field := item.field.(type) {
		case *string:
			*field = value
		case *int:
			*field, err = strconv.Atoi(value)
		case *bool:
			*field, err = strconv.ParseBool(value)
		}
		if err != nil {
			return cfg, false, fmt.Errorf("拨号选项 %s：%w", item.key, err)
		}
	}
	return cfg, configured, cfg.validate()
}

// saveUCIConfig 保存独立的拨号配置，无需向网络配置写入凭证。
func saveUCIConfig(cfg Config) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	stage, err := os.MkdirTemp("/tmp", "fm350-uci-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	const section = uciConfig + ".modem"
	cfg.DNS = strings.Join(strings.Fields(cfg.DNS), " ")
	var commands strings.Builder
	fmt.Fprintf(&commands, "set %s=modem\n", section)
	for _, item := range configOptions(&cfg) {
		var value string
		switch field := item.field.(type) {
		case *string:
			value = *field
		case *int:
			value = strconv.Itoa(*field)
		case *bool:
			value = "0"
			if *field {
				value = "1"
			}
		}
		fmt.Fprintf(&commands, "set %s.%s='%s'\n", section, item.key, value)
	}
	fmt.Fprintf(&commands, "commit %s\n", uciConfig)
	cmd := exec.CommandContext(ctx, "uci", "-t", stage, "batch")
	cmd.Stdin = strings.NewReader(commands.String())
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("保存 UCI 拨号配置：%w %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

// configureNetwork 生成拨号接口和防火墙绑定，由 netifd 接管链路。
func configureNetwork(cfg Config) error {
	ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
	defer cancel()
	lan6 := cfg.IPv6WAN
	if cfg.PDP == "IP" {
		lan6 = ""
	}
	if output, err := exec.CommandContext(ctx, networkSetup, cfg.WAN, lan6, cfg.IPv6WAN).CombinedOutput(); err != nil {
		return fmt.Errorf("配置 OpenWrt 网络：%w %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}
