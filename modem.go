package main

import (
	"encoding/csv"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Device struct {
	ID    string `json:"id"`
	USB   string `json:"usb"`
	Speed string `json:"speed"`
	Model string `json:"model"`
	Port  string `json:"port"`
	NIC   string `json:"nic"`
}

type AT struct {
	Result string   `json:"result"`
	Lines  []string `json:"lines"`
}

type PDP struct {
	IPv4    string   `json:"ipv4"`
	IPv6    []string `json:"ipv6"`
	Prefix  int      `json:"prefix"`
	Gateway string   `json:"gateway"`
	DNS     []string `json:"dns"`
	APN     string   `json:"apn"`
}

type Cell struct {
	RAT     string `json:"rat"`
	PLMN    string `json:"plmn"`
	TAC     string `json:"tac"`
	ID      string `json:"id"`
	Station string `json:"station"`
	Channel string `json:"channel"`
	PCI     string `json:"pci"`
	Band    string `json:"band"`
}

type Signal struct {
	Name  string  `json:"name"`
	Unit  string  `json:"unit"`
	Value float64 `json:"value"`
	Level int     `json:"level"`
}

var ttyName = regexp.MustCompile(`^ttyUSB[0-9]+$`)
var atFinal = regexp.MustCompile(`^(OK|ERROR|\+CM[ES] ERROR:.*|NO CARRIER|NO ANSWER|NO DIALTONE|BUSY|CONNECT( .*)?)$`)
var activeCarrier = regexp.MustCompile(`(?i)\bSCC[0-9]*\s*:\s*2\s*,`)
var secondaryCarrier = regexp.MustCompile(`(?i)\bSCC[0-9]*\s*:`)
var primaryCarrier = regexp.MustCompile(`(?i)\bPCC\s*:`)

// readText 读取 sysfs 属性，属性在热拔除时可消失。
func readText(path string) string {
	data, _ := os.ReadFile(path)
	return strings.TrimSpace(string(data))
}

// discover 根据 USB 拓扑匹配专用 AT 口和 rndis_host 网卡。
func discover(sys string) ([]Device, error) {
	devices := []Device{}
	base := filepath.Join(sys, "bus", "usb", "devices")
	entries, err := os.ReadDir(base)
	if err != nil {
		return devices, err
	}
	for _, entry := range entries {
		path := filepath.Join(base, entry.Name())
		product := readText(filepath.Join(path, "idProduct"))
		if readText(filepath.Join(path, "idVendor")) != "0e8d" {
			continue
		}
		atInterface := map[string]string{"7126": "04", "7127": "06"}[product]
		if atInterface == "" {
			continue
		}
		parent, err := filepath.EvalSymlinks(path)
		if err != nil {
			continue
		}
		device := Device{ID: entry.Name(), USB: "0e8d:" + product,
			Speed: readText(filepath.Join(path, "speed")), Model: readText(filepath.Join(path, "product"))}
		for _, kind := range []string{"tty", "net"} {
			class := filepath.Join(sys, "class", kind)
			children, _ := os.ReadDir(class)
			for _, child := range children {
				name := child.Name()
				if kind == "tty" && !ttyName.MatchString(name) {
					continue
				}
				target, err := filepath.EvalSymlinks(filepath.Join(class, name, "device"))
				parentPrefix := parent + string(filepath.Separator)
				if err != nil || !strings.HasPrefix(target, parentPrefix) {
					continue
				}
				part, _, _ := strings.Cut(strings.TrimPrefix(target, parentPrefix), string(filepath.Separator))
				iface := filepath.Join(parent, part)
				if kind == "tty" && readText(filepath.Join(iface, "bInterfaceNumber")) == atInterface {
					device.Port = "/dev/" + name
				}
				if kind == "net" {
					driver, err := filepath.EvalSymlinks(filepath.Join(iface, "driver"))
					if err == nil && filepath.Base(driver) == "rndis_host" {
						device.NIC = name
					}
				}
			}
		}
		devices = append(devices, device)
	}
	return devices, nil
}

// exchangeAT 发送一行命令并等待独立的最终结果码。
func exchangeAT(port, input string, timeout time.Duration) (AT, error) {
	result := AT{Lines: []string{}}
	line := ""
	err := serialExchange(port, []byte(input+"\r"), timeout, func(data []byte) (bool, error) {
		for _, b := range data {
			if b != '\n' && b != '\r' {
				line += string([]byte{b})
				if len(line) > 8192 {
					return false, fmt.Errorf("AT 响应行过长")
				}
				continue
			}
			value := strings.TrimSpace(line)
			line = ""
			if atFinal.MatchString(value) {
				result.Result = value
				return true, nil
			}
			if value != "" && !strings.EqualFold(value, input) {
				result.Lines = append(result.Lines, value)
				if len(result.Lines) > 512 {
					return false, fmt.Errorf("AT 响应行数过多")
				}
			}
		}
		return false, nil
	})
	if err != nil {
		name, _, _ := strings.Cut(input, "=")
		return AT{}, fmt.Errorf("%s：%w", name, err)
	}
	return result, nil
}

// parseCSV 解析模组响应，保留空字段和带引号的运营商名称。
func parseCSV(line string) []string {
	reader := csv.NewReader(strings.NewReader(strings.TrimSpace(line)))
	reader.TrimLeadingSpace = true
	reader.LazyQuotes = true
	values, _ := reader.Read()
	for i := range values {
		values[i] = strings.TrimSpace(values[i])
	}
	return values
}

func atRows(response AT, tag string) [][]string {
	var rows [][]string
	if response.Result == "OK" {
		for _, line := range response.Lines {
			if data, ok := strings.CutPrefix(line, tag+":"); ok {
				rows = append(rows, parseCSV(data))
			}
		}
	}
	return rows
}

func firstRow(response AT, tag string) []string {
	rows := atRows(response, tag)
	if len(rows) != 0 {
		return rows[0]
	}
	return nil
}

func cidRow(response AT, tag string, cid int) []string {
	for _, row := range atRows(response, tag) {
		value, err := strconv.Atoi(field(row, 0))
		if err == nil && value == cid {
			return row
		}
	}
	return nil
}

func field(fields []string, index int) string {
	if index >= len(fields) {
		return ""
	}
	return fields[index]
}

func isIPv4(value string) bool {
	ip := net.ParseIP(value)
	return ip != nil && ip.To4() != nil && !strings.Contains(value, ":") && value != "0.0.0.0"
}

// ipv6Address 接受标准 IPv6 文本以及 3GPP 的 16 字节十进制表示。
func ipv6Address(value string) string {
	if chunks := strings.Split(value, "."); len(chunks) == 16 {
		data := make(net.IP, 16)
		for i, chunk := range chunks {
			number, err := strconv.ParseUint(chunk, 10, 8)
			if err != nil {
				return ""
			}
			data[i] = byte(number)
		}
		value = data.String()
	}
	if ip := net.ParseIP(value); ip != nil && ip.To4() == nil && !ip.IsUnspecified() && !ip.IsLoopback() {
		return ip.String()
	}
	return ""
}

// parsePDP 合并上下文地址、网关和 DNS，IPv6 网卡地址由 OpenWrt 的 RA 管理。
func parsePDP(address, dynamic, dns AT, cid, fallbackPrefix int) PDP {
	reported := cidRow(address, "+CGPADDR", cid)
	params := cidRow(dynamic, "+CGCONTRDP", cid)
	pdp := PDP{Prefix: fallbackPrefix, APN: field(params, 2), DNS: []string{}, IPv6: []string{}}
	for _, value := range reported[min(1, len(reported)):] {
		if isIPv4(value) {
			pdp.IPv4 = value
		} else if ipv6 := ipv6Address(value); ipv6 != "" {
			pdp.IPv6 = append(pdp.IPv6, ipv6)
		}
	}
	// 固件可能返回合并的地址掩码，也可能将两者分成独立字段。
	local := strings.Split(field(params, 3), ".")
	gatewayIndex := 4
	servers := cidRow(dns, "+GTDNS", cid)
	servers = servers[min(1, len(servers)):]
	var mask string
	if len(local) == 8 {
		mask = strings.Join(local[4:], ".")
		local = local[:4]
	} else if candidate := field(params, 4); strings.HasPrefix(candidate, "255.") {
		mask = candidate
		gatewayIndex = 5
	} else if field(params, 3) == "" && field(params, 4) == "" &&
		isIPv4(field(params, 5)) && len(servers) != 0 && field(params, 5) != servers[0] {
		gatewayIndex = 5
	}
	if value := strings.Join(local, "."); pdp.IPv4 == "" && isIPv4(value) {
		pdp.IPv4 = value
	}
	if ip := net.ParseIP(mask); ip != nil && ip.To4() != nil {
		if ones, bits := net.IPMask(ip.To4()).Size(); bits == 32 && ones > 0 {
			pdp.Prefix = ones
		}
	}
	if gateway := field(params, gatewayIndex); isIPv4(gateway) && gateway != pdp.IPv4 {
		pdp.Gateway = gateway
	}
	servers = append(servers, field(params, gatewayIndex+1), field(params, gatewayIndex+2))
	seen := map[string]bool{}
	for _, server := range servers {
		if isIPv4(server) && !seen[server] {
			pdp.DNS = append(pdp.DNS, server)
			seen[server] = true
		}
	}
	return pdp
}

// parseSignals 将 CESQ/CSQ 的信号编码换算为物理单位。
func parseSignals(cesq, csq AT) []Signal {
	encoded := firstRow(cesq, "+CESQ")
	result := []Signal{}
	for _, metric := range []struct {
		name, unit, code       string
		max                    int
		base, step, weak, good float64
	}{
		{"LTE RSRP", "dBm", field(encoded, 5), 97, -141, 1, -110, -95},
		{"LTE RSRQ", "dB", field(encoded, 4), 34, -20, .5, -15, -10},
		{"NR SS-RSRP", "dBm", field(encoded, 7), 127, -157, 1, -110, -95},
		{"NR SS-RSRQ", "dB", field(encoded, 6), 127, -43.5, .5, -15, -10},
		{"NR SS-SINR", "dB", field(encoded, 8), 127, -23.5, .5, 0, 13},
		{"RSSI", "dBm", field(firstRow(csq, "+CSQ"), 0), 31, -113, 2, -95, -75},
	} {
		code, err := strconv.Atoi(metric.code)
		if err != nil || code < 0 || code > metric.max {
			continue
		}
		value := metric.base + float64(code)*metric.step
		level := 3
		if value < metric.weak {
			level = 1
		} else if value < metric.good {
			level = 2
		}
		result = append(result, Signal{metric.name, metric.unit, value, level})
	}
	return result
}

// parseCells 提取服务小区。LTE eNB 按宏基站的 20 位标识显示。
func parseCells(response AT) []Cell {
	var result []Cell
	if response.Result != "OK" {
		return result
	}
	for _, line := range response.Lines {
		row := parseCSV(strings.TrimPrefix(line, "+GTCCINFO:"))
		if field(row, 0) != "1" || len(row) < 9 {
			continue
		}
		cell := Cell{RAT: row[1], PLMN: row[2] + row[3], TAC: row[4], ID: row[5], Channel: row[6], PCI: row[7], Band: row[8]}
		switch cell.RAT {
		case "2":
			cell.RAT = "WCDMA"
		case "4":
			cell.RAT = "LTE"
			id, err := strconv.ParseUint(cell.ID, 10, 28)
			if err != nil {
				id, err = strconv.ParseUint(strings.TrimPrefix(strings.ToLower(cell.ID), "0x"), 16, 28)
			}
			if err == nil {
				cell.Station = strconv.FormatUint(id>>8, 10)
			}
		case "9":
			cell.RAT = "NR"
		}
		result = append(result, cell)
	}
	return result
}

func parseCA(response AT) string {
	if response.Result == "OK" {
		data := strings.Join(response.Lines, "\n")
		switch {
		case activeCarrier.MatchString(data):
			return "有活动辅载波"
		case secondaryCarrier.MatchString(data):
			return "辅载波已配置"
		case primaryCarrier.MatchString(data):
			return "仅主载波"
		}
	}
	return "未知"
}
