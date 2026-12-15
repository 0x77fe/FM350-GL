package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Config struct {
	Auto         bool   `json:"auto"`
	USBPath      string `json:"usbPath"`
	WAN          string `json:"wan"`
	IPv6WAN      string `json:"ipv6Wan"`
	CID          int    `json:"cid"`
	APN          string `json:"apn"`
	PDP          string `json:"pdp"`
	Interval     int    `json:"interval"`
	Retry        int    `json:"retry"`
	Prefix       int    `json:"prefix"`
	Gateway      string `json:"gateway"`
	GatewayHost  int    `json:"gatewayHost"`
	DNS          string `json:"dns"`
	DefaultRoute bool   `json:"defaultRoute"`
}

var defaults = Config{WAN: "fm350wan", IPv6WAN: "fm350wan6", CID: 1, PDP: "IPV4V6",
	Interval: 15, Retry: 15, Prefix: 24, DefaultRoute: true}
var apnName = regexp.MustCompile(`(?i)^[a-z0-9](?:[a-z0-9.-]{0,98}[a-z0-9])?$`)
var usbPath = regexp.MustCompile(`^[0-9]+-[0-9]+(?:\.[0-9]+)*$`)
var interfaceName = regexp.MustCompile(`(?i)^[a-z][a-z0-9_]{0,14}$`)

// validate 检查所有传入字段，包括插入 AT 命令的 APN。
func (cfg Config) validate() error {
	for _, item := range []struct {
		field            string
		value, low, high int
	}{
		{"CID", cfg.CID, 1, 15}, {"巡检间隔", cfg.Interval, 5, 300}, {"重试间隔", cfg.Retry, 5, 300}, {"IPv4 前缀", cfg.Prefix, 1, 32},
		{"IPv4 网关主机号", cfg.GatewayHost, 0, 255},
	} {
		if item.value < item.low || item.value > item.high {
			return fmt.Errorf("%s范围为 %d–%d", item.field, item.low, item.high)
		}
	}
	if cfg.APN != "" && !apnName.MatchString(cfg.APN) {
		return errors.New("APN 格式无效")
	}
	if cfg.USBPath != "" && !usbPath.MatchString(cfg.USBPath) {
		return errors.New("USB 物理路径格式无效")
	}
	if !interfaceName.MatchString(cfg.WAN) || (cfg.IPv6WAN != "" && !interfaceName.MatchString(cfg.IPv6WAN)) || cfg.WAN == cfg.IPv6WAN {
		return errors.New("netifd 接口名无效或重复")
	}
	if cfg.PDP != "IP" && cfg.PDP != "IPV6" && cfg.PDP != "IPV4V6" {
		return errors.New("PDP 类型无效")
	}
	if cfg.Gateway != "" && !isIPv4(cfg.Gateway) {
		return errors.New("IPv4 网关无效")
	}
	for _, value := range strings.Fields(cfg.DNS) {
		if !isIPv4(value) {
			return errors.New("DNS 必须是以空格分隔的 IPv4 地址")
		}
	}
	return nil
}

type Address struct {
	Address string `json:"address"`
	Mask    int    `json:"mask"`
}

type Route struct {
	Target  string `json:"target"`
	Mask    int    `json:"mask"`
	NextHop string `json:"nexthop"`
}

type WAN struct {
	Up           bool      `json:"up"`
	Autostart    bool      `json:"autostart"`
	LinkDevice   string    `json:"device"`
	Proto        string    `json:"proto"`
	Device       string    `json:"l3_device"`
	IPv4         []Address `json:"ipv4-address"`
	IPv6         []Address `json:"ipv6-address"`
	IPv6Prefixes []Address `json:"ipv6-prefix"`
	Route        []Route   `json:"route"`
	DNS          []string  `json:"dns-server"`
}

type Traffic struct {
	RX     uint64   `json:"rx"`
	TX     uint64   `json:"tx"`
	RXRate *float64 `json:"rxRate,omitempty"`
	TXRate *float64 `json:"txRate,omitempty"`
}

type Snapshot struct {
	Devices  []Device   `json:"devices"`
	Device   *Device    `json:"device"`
	Updated  time.Time  `json:"updated"`
	Message  string     `json:"message"`
	RetryAt  *time.Time `json:"retryAt"`
	Model    string     `json:"model"`
	Firmware string     `json:"firmware"`
	SIM      string     `json:"sim"`
	Operator string     `json:"operator"`
	Active   *bool      `json:"active"`
	PDP      *PDP       `json:"pdp"`
	WAN      WAN        `json:"wan"`
	WAN6     WAN        `json:"wan6"`
	Cells    []Cell     `json:"cells"`
	CA       string     `json:"ca"`
	Signals  []Signal   `json:"signals"`
	Traffic  *Traffic   `json:"traffic"`
}

type NetworkUpdate struct {
	Network   string              `json:"interface,omitempty"`
	Action    int                 `json:"action"`
	LinkUp    bool                `json:"link-up"`
	Interface string              `json:"ifname,omitempty"`
	Address   []map[string]string `json:"ipaddr,omitempty"`
	Routes    []map[string]string `json:"routes,omitempty"`
	DNS       []string            `json:"dns,omitempty"`
}

type Platform interface {
	Discover() ([]Device, error)
	Command(port, input string, timeout time.Duration) (AT, error)
	Status(name string) WAN
	Ready(name string, status WAN) bool
	Publish(name string, update NetworkUpdate) error
	RebuildIPv4(name, nic string, address Address, gateway string, dns []string) error
	Traffic(nic string) *Traffic
	RefreshIPv6(name string) error
}

type OpenWrt struct{}

func (OpenWrt) Discover() ([]Device, error) { return discover("/sys") }
func (OpenWrt) Command(port, input string, timeout time.Duration) (AT, error) {
	return exchangeAT(port, input, timeout)
}

// callUbus 调用 netifd，接口名和 JSON 参数独立传入。
func callUbus(name, method string, input *NetworkUpdate) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	args := []string{"call", "network.interface." + name, method}
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return nil, err
		}
		args = []string{"call", "network.interface", method, string(data)}
	}
	return exec.CommandContext(ctx, "ubus", args...).Output()
}

func (OpenWrt) Status(name string) WAN {
	var status WAN
	if name != "" {
		if data, err := callUbus(name, "status", nil); err == nil {
			_ = json.Unmarshal(data, &status)
		}
	}
	return status
}

func (OpenWrt) Ready(name string, status WAN) bool {
	return status.Proto == "fm350" && readText(filepath.Join("/var/run/fm350-gl", name)) == "ready"
}

func (OpenWrt) Publish(name string, update NetworkUpdate) error {
	update.Network = name
	// netifd 先添加新地址再移除旧地址，同网段更新需要提升次要地址。
	if update.LinkUp && len(update.Address) != 0 {
		path := filepath.Join("/proc/sys/net/ipv4/conf", update.Interface, "promote_secondaries")
		if readText(path) != "1" {
			if err := os.WriteFile(path, []byte("1\n"), 0600); err != nil {
				return fmt.Errorf("设置 %s 的 IPv4 地址提升：%w", update.Interface, err)
			}
		}
	}
	_, err := callUbus(name, "notify_proto", &update)
	if err != nil {
		return fmt.Errorf("netifd 接口 %s 更新失败：%w", name, err)
	}
	return nil
}

// RebuildIPv4 保存静态接口的 IPv4 参数，并让 netifd 重新应用接口配置。
func (OpenWrt) RebuildIPv4(name, nic string, address Address, gateway string, dns []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	run := func(command string, args ...string) (string, error) {
		out, err := exec.CommandContext(ctx, command, args...).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}

	// 等待 LuCI 中尚未应用的编辑，避免一并提交或加载其他网络改动。
	changes, err := run("uci", "changes", "network")
	if err != nil {
		return fmt.Errorf("检查待生效的网络配置：%w", err)
	}
	if changes != "" {
		return errors.New("等待 LuCI 应用或撤销待生效的网络配置")
	}
	stage, err := os.MkdirTemp("/tmp", "fm350-uci-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	uci := func(args ...string) (string, error) {
		return run("uci", append([]string{"-t", stage, "-q"}, args...)...)
	}

	section := "network." + name
	proto, protoErr := uci("get", section+".proto")
	device, deviceErr := uci("get", section+".device")
	if protoErr != nil || deviceErr != nil || proto != "static" || device != nic {
		return fmt.Errorf("静态接口 %s 未绑定到 %s", name, nic)
	}
	if _, err := uci("set", fmt.Sprintf("%s.ipaddr=%s/%d", section, address.Address, address.Mask)); err != nil {
		return fmt.Errorf("配置 IPv4 地址：%w", err)
	}
	if _, err := uci("get", section+".netmask"); err == nil {
		if _, err := uci("delete", section+".netmask"); err != nil {
			return fmt.Errorf("清理独立 IPv4 掩码：%w", err)
		}
	}
	if gateway != "" {
		if _, err := uci("set", section+".gateway="+gateway); err != nil {
			return fmt.Errorf("配置 IPv4 网关：%w", err)
		}
	}
	if len(dns) > 0 {
		if _, err := uci("get", section+".dns"); err == nil {
			if _, err := uci("delete", section+".dns"); err != nil {
				return fmt.Errorf("配置 IPv4 DNS：%w", err)
			}
		}
		for _, server := range dns {
			if _, err := uci("add_list", section+".dns="+server); err != nil {
				return fmt.Errorf("配置 IPv4 DNS：%w", err)
			}
		}
	}

	changes, err = run("uci", "changes", "network")
	if err != nil {
		return fmt.Errorf("检查待生效的网络配置：%w", err)
	}
	if changes != "" {
		return errors.New("等待 LuCI 应用或撤销待生效的网络配置")
	}
	if _, err := uci("commit", "network"); err != nil {
		return fmt.Errorf("保存静态 IPv4 配置：%w", err)
	}
	if output, err := run("ubus", "call", "network", "reload"); err != nil {
		return fmt.Errorf("重新加载静态 IPv4 配置：%w %s", err, output)
	}
	return nil
}

// RefreshIPv6 重新启动指定的 DHCPv6/RA 客户端，使其主动请求路由通告。
func (OpenWrt) RefreshIPv6(name string) error {
	if _, err := callUbus(name, "down", nil); err != nil {
		return err
	}
	_, err := callUbus(name, "up", nil)
	return err
}

func (OpenWrt) Traffic(nic string) *Traffic {
	dir := filepath.Join("/sys/class/net", nic, "statistics")
	rx, rxErr := strconv.ParseUint(readText(filepath.Join(dir, "rx_bytes")), 10, 64)
	tx, txErr := strconv.ParseUint(readText(filepath.Join(dir, "tx_bytes")), 10, 64)
	if rxErr != nil || txErr != nil {
		return nil
	}
	return &Traffic{RX: rx, TX: tx}
}

type Manager struct {
	journal  Journal
	platform Platform
	// io 串行化 AT、配置及路由操作。状态读取使用独立的锁。
	io             sync.Mutex
	view           sync.RWMutex
	config         Config
	snapshot       Snapshot
	identity       Device
	lastTraffic    *Traffic
	lastTrafficAt  time.Time
	retryAt        time.Time
	failures       int
	noAddress      int
	wantDial       bool
	published      string
	lastIPv6       string
	ipv6CheckAfter time.Time
	wake           chan struct{}
}

func newManager(platform Platform, config Config) *Manager {
	return &Manager{platform: platform, config: config, wake: make(chan struct{}, 1),
		snapshot: Snapshot{Devices: []Device{}, Updated: time.Now(), Message: "等待巡检"}}
}

// watch 在每轮巡检完成后等待配置的间隔或面板触发。
func (m *Manager) watch() {
	for {
		m.io.Lock()
		interval := time.Duration(m.config.Interval) * time.Second
		status := m.inspect()
		status.Updated = time.Now()
		m.logChanges(m.snapshot, status)
		m.view.Lock()
		m.snapshot = status
		m.view.Unlock()
		m.io.Unlock()
		timer := time.NewTimer(interval)
		select {
		case <-timer.C:
		case <-m.wake:
			timer.Stop()
		}
	}
}

func (m *Manager) refresh() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func selectDevice(devices []Device, selected string) *Device {
	if selected == "" && len(devices) == 1 {
		return &devices[0]
	}
	for i := range devices {
		if devices[i].ID == selected {
			return &devices[i]
		}
	}
	return nil
}

// canDial 校验自动管理接口或绑定到所选 RNDIS 网口的静态接口。
func (m *Manager) canDial(nic string, status WAN) bool {
	return nic != "" && (m.platform.Ready(m.config.WAN, status) ||
		(status.Proto == "static" && status.Autostart && (status.Device == nic || status.LinkDevice == nic)))
}

// inspect 巡检 USB 和 PDP，执行恢复，采集页面所需的无线与流量信息。
func (m *Manager) inspect() Snapshot {
	cfg := m.config
	devices, err := m.platform.Discover()
	state := Snapshot{Devices: devices, WAN: m.platform.Status(cfg.WAN), WAN6: m.platform.Status(cfg.IPv6WAN)}
	if err != nil {
		state.Message = "读取 USB 设备：" + err.Error()
		return state
	}
	state.Device = selectDevice(devices, cfg.USBPath)
	ready := m.platform.Ready(cfg.WAN, state.WAN)
	if state.Device == nil || state.Device.Port == "" {
		if ready && state.WAN.Up {
			if err := m.withdraw(); err != nil {
				state.Message = err.Error()
				return state
			}
		}
		m.identity = Device{}
		m.published = ""
		state.Message = "等待 FM350-GL AT 端口"
		if len(devices) > 1 && cfg.USBPath == "" {
			state.Message = "发现多台模组，请选择 USB 物理路径"
		}
		return state
	}
	device := *state.Device
	canDial := m.canDial(device.NIC, state.WAN)
	if device != m.identity {
		m.identity = device
		m.retryAt, m.failures, m.noAddress = time.Time{}, 0, 0
		m.published, m.lastIPv6, m.lastTraffic = "", "", nil
		m.ipv6CheckAfter = time.Now().Add(30 * time.Second)
	}
	query := func(input string) AT {
		answer, err := m.platform.Command(device.Port, input, 4*time.Second)
		if err != nil && state.Message == "" {
			state.Message = err.Error()
		}
		return answer
	}

	sim := query("AT+CPIN?")
	state.SIM = field(firstRow(sim, "+CPIN"), 0)
	if state.SIM == "" {
		state.SIM = sim.Result
	}
	contexts := query("AT+CGACT?")
	if contexts.Result == "OK" {
		active := field(cidRow(contexts, "+CGACT", cfg.CID), 1) == "1"
		state.Active = &active
		if ready && !active && state.WAN.Up {
			if err := m.withdraw(); err != nil {
				state.Message = err.Error()
			} else {
				state.WAN = m.platform.Status(cfg.WAN)
			}
		}
		if canDial && state.SIM == "READY" && (cfg.Auto || m.wantDial) && !time.Now().Before(m.retryAt) {
			err := m.ensureDial(device.Port, active, m.noAddress >= 3)
			if err != nil {
				m.failures++
				delay := min(300, cfg.Retry<<min(m.failures-1, 6))
				m.retryAt = time.Now().Add(time.Duration(delay) * time.Second)
				state.Message = err.Error() + "，等待重试"
			} else {
				m.retryAt, m.failures = time.Time{}, 0
			}
			contexts = query("AT+CGACT?")
			state.Active = nil
			if contexts.Result == "OK" {
				active = field(cidRow(contexts, "+CGACT", cfg.CID), 1) == "1"
				state.Active = &active
			}
		}
	}
	if state.Active != nil && *state.Active {
		cid := strconv.Itoa(cfg.CID)
		pdp := parsePDP(query("AT+CGPADDR="+cid), query("AT+CGCONTRDP="+cid), query("AT+GTDNS="+cid), cfg.CID, cfg.Prefix)
		state.PDP = &pdp
		if pdp.IPv4 == "" && len(pdp.IPv6) == 0 {
			m.noAddress++
			if ready && state.WAN.Up && m.noAddress >= 3 {
				if err := m.withdraw(); err != nil {
					state.Message = err.Error()
				}
			}
		} else {
			m.noAddress = 0
			if canDial {
				if err := m.publishAddress(device.NIC, pdp, state.WAN, state.WAN6); err != nil {
					state.Message = err.Error()
				} else {
					m.wantDial = false
				}
			}
		}
	} else if state.Active != nil && ready && state.WAN.Up {
		if err := m.withdraw(); err != nil {
			state.Message = err.Error()
		}
	}
	if !m.retryAt.IsZero() {
		retryAt := m.retryAt
		state.RetryAt = &retryAt
	}

	state.WAN = m.platform.Status(cfg.WAN)
	state.WAN6 = m.platform.Status(cfg.IPv6WAN)
	if device.NIC != "" {
		state.Traffic = m.traffic(device.NIC)
	}
	state.Model = strings.Join(query("AT+CGMM").Lines, " ")
	state.Firmware = strings.Join(query("AT+CGMR").Lines, " ")
	state.Operator = field(firstRow(query("AT+COPS?"), "+COPS"), 2)
	state.Cells = parseCells(query("AT+GTCCINFO?"))
	state.CA = parseCA(query("AT+GTCAINFO?"))
	state.Signals = parseSignals(query("AT+CESQ"), query("AT+CSQ"))
	if state.Message == "" {
		state.Message = "巡检完成"
		if !canDial {
			state.Message = "监测模式，等待 netifd 启用 FM350 接口"
		}
	}
	return state
}

// ensureDial 配置指定 CID，按需激活或重建 PDP。
func (m *Manager) ensureDial(port string, active, recoverAddress bool) error {
	cfg := m.config
	definitions, err := m.platform.Command(port, "AT+CGDCONT?", 4*time.Second)
	if err != nil {
		return err
	}
	if definitions.Result != "OK" {
		return fmt.Errorf("读取 PDP 配置：%s", definitions.Result)
	}
	definition := cidRow(definitions, "+CGDCONT", cfg.CID)
	mismatch := field(definition, 1) != cfg.PDP || (cfg.APN != "" && !strings.EqualFold(cfg.APN, field(definition, 2)))
	if active && !mismatch && !recoverAddress {
		return nil
	}
	cid := strconv.Itoa(cfg.CID)
	apn := cfg.APN
	if apn == "" {
		apn = field(definition, 2)
	}
	if apn != "" && !apnName.MatchString(apn) {
		return errors.New("模组 APN 格式无效，请填写运营商 APN")
	}
	if active {
		if err := m.requireOK(port, "AT+CGACT=0,"+cid, 30*time.Second); err != nil {
			return err
		}
	}
	if mismatch {
		if err := m.requireOK(port, fmt.Sprintf("AT+CGDCONT=%s,%q,%q", cid, cfg.PDP, apn), 5*time.Second); err != nil {
			return err
		}
	}
	m.noAddress = 0
	m.journal.add("info", "尝试激活 PDP，CID "+cid)
	return m.requireOK(port, "AT+CGACT=1,"+cid, 60*time.Second)
}

func (m *Manager) requireOK(port, input string, timeout time.Duration) error {
	response, err := m.platform.Command(port, input, timeout)
	if err != nil {
		return err
	}
	if response.Result != "OK" {
		name, _, _ := strings.Cut(input, "=")
		return fmt.Errorf("%s：%s", name, response.Result)
	}
	return nil
}

// publishAddress 更新网卡 IP、路由和 DNS，保留 netifd 的防火墙与接口生命周期。
func (m *Manager) publishAddress(nic string, pdp PDP, status, status6 WAN) error {
	cfg := m.config
	update := NetworkUpdate{LinkUp: true, Interface: nic, DNS: pdp.DNS}
	gateway := pdp.Gateway
	if cfg.Gateway != "" {
		gateway = cfg.Gateway
	}
	if gateway == "" && cfg.GatewayHost > 0 && pdp.IPv4 != "" {
		ip := net.ParseIP(pdp.IPv4).To4()
		mask := uint32(0xffffffff) << (32 - pdp.Prefix)
		host := uint32(cfg.GatewayHost)
		if host < ^mask {
			candidate := binary.BigEndian.Uint32(ip)&mask | host
			if candidate != binary.BigEndian.Uint32(ip) {
				binary.BigEndian.PutUint32(ip, candidate)
				gateway = ip.String()
			}
		}
	}
	if cfg.DNS != "" {
		update.DNS = strings.Fields(cfg.DNS)
	}
	ipv6 := strings.Join(pdp.IPv6, ",")
	if status.Proto == "static" {
		address := Address{pdp.IPv4, pdp.Prefix}
		if status.Up && pdp.IPv4 != "" && !slices.Contains(status.IPv4, address) {
			if err := m.platform.RebuildIPv4(cfg.WAN, nic, address, gateway, update.DNS); err != nil {
				return fmt.Errorf("静态 IPv4 重建失败：%w", err)
			}
			m.journal.add("info", fmt.Sprintf("已重建静态 IPv4：%s/%d", address.Address, address.Mask))
			return nil
		}
		return m.checkIPv6(nic, ipv6, status6, time.Now())
	}
	if pdp.IPv4 != "" {
		update.Address = []map[string]string{{"ipaddr": pdp.IPv4, "mask": strconv.Itoa(pdp.Prefix)}}
		if cfg.DefaultRoute {
			route := map[string]string{"target": "0.0.0.0", "netmask": "0"}
			if gateway != "" {
				update.Routes = append(update.Routes, map[string]string{"target": gateway, "netmask": "32"})
				route["gateway"] = gateway
			}
			update.Routes = append(update.Routes, route)
		}
	}
	data, err := json.Marshal(update)
	if err != nil {
		return err
	}
	signature := cfg.WAN + string(data)
	installed := pdp.IPv4 == "" || slices.Contains(status.IPv4, Address{pdp.IPv4, pdp.Prefix})
	if !status.Up || !installed || status.Device != nic || m.published != signature {
		if err := m.platform.Publish(cfg.WAN, update); err != nil {
			return err
		}
		m.journal.add("info", "已刷新网卡地址和路由："+nic)
	}
	m.published = signature
	return m.checkIPv6(nic, ipv6, status6, time.Now())
}

// checkIPv6 检查可用前缀和默认路由，等待接口建立并限制异常恢复频率。
func (m *Manager) checkIPv6(nic, ipv6 string, status WAN, now time.Time) error {
	cfg := m.config
	if cfg.PDP == "IP" || cfg.IPv6WAN == "" || status.Proto != "dhcpv6" || !status.Autostart ||
		(status.Device != nic && status.LinkDevice != nic) || now.Before(m.ipv6CheckAfter) {
		return nil
	}

	hasGlobal := func(addresses []Address) bool {
		return slices.ContainsFunc(addresses, func(entry Address) bool {
			ip, err := netip.ParseAddr(entry.Address)
			return err == nil && ip.Is6() && !ip.Is4In6() && ip.IsGlobalUnicast() && !ip.IsPrivate()
		})
	}
	hasDefault := slices.ContainsFunc(status.Route, func(route Route) bool {
		return route.Target == "::" && route.Mask == 0
	})
	changed := ipv6 != "" && m.lastIPv6 != "" && m.lastIPv6 != ipv6
	if status.Up && hasGlobal(status.IPv6) && hasGlobal(status.IPv6Prefixes) && hasDefault && !changed {
		if ipv6 != "" {
			m.lastIPv6 = ipv6
		}
		return nil
	}

	m.ipv6CheckAfter = now.Add(time.Minute)
	if err := m.platform.RefreshIPv6(cfg.IPv6WAN); err != nil {
		return fmt.Errorf("IPv6 前缀刷新失败：%w", err)
	}
	m.lastIPv6 = ipv6
	if status.Up && !hasDefault {
		m.journal.add("info", "缺少 IPv6 默认路由，已请求路由通告："+cfg.IPv6WAN)
	} else {
		m.journal.add("info", "已请求重新获取 IPv6 前缀："+cfg.IPv6WAN)
	}
	return nil
}

func (m *Manager) withdraw() error {
	if err := m.platform.Publish(m.config.WAN, NetworkUpdate{}); err != nil {
		return err
	}
	m.published, m.lastIPv6 = "", ""
	m.ipv6CheckAfter = time.Now().Add(30 * time.Second)
	m.journal.add("info", "已释放接口地址和路由："+m.config.WAN)
	return nil
}

// traffic 使用同一网卡的连续快照计算速率，允许计数器复位。
func (m *Manager) traffic(nic string) *Traffic {
	current := m.platform.Traffic(nic)
	if current == nil {
		return nil
	}
	now := time.Now()
	if last := m.lastTraffic; last != nil && current.RX >= last.RX && current.TX >= last.TX {
		seconds := now.Sub(m.lastTrafficAt).Seconds()
		if seconds > 0 {
			rx, tx := float64(current.RX-last.RX)/seconds, float64(current.TX-last.TX)/seconds
			current.RXRate, current.TXRate = &rx, &tx
		}
	}
	m.lastTraffic, m.lastTrafficAt = current, now
	return current
}
