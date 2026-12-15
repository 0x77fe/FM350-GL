package main

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

type fakeModem struct {
	device    Device
	active    bool
	failDial  bool
	ip        string
	commands  []string
	status    WAN
	updates   []NetworkUpdate
	refreshed []string
	rebuilt   []Address
}

func (f *fakeModem) Discover() ([]Device, error) {
	if f.device.ID == "" {
		return []Device{}, nil
	}
	return []Device{f.device}, nil
}
func (f *fakeModem) Status(name string) WAN {
	if name == defaults.WAN {
		return f.status
	}
	return WAN{}
}
func (f *fakeModem) Ready(name string, state WAN) bool { return state.Proto == "fm350" }
func (f *fakeModem) Traffic(string) *Traffic           { return &Traffic{RX: 100, TX: 50} }
func (f *fakeModem) RefreshIPv6(name string) error {
	f.refreshed = append(f.refreshed, name)
	return nil
}

// RebuildIPv4 模拟 netifd 应用静态地址。
func (f *fakeModem) RebuildIPv4(_, _ string, address Address, _ string, _ []string) error {
	f.rebuilt = append(f.rebuilt, address)
	f.status.IPv4 = []Address{address}
	return nil
}

// TestIPv6PrefixRecovery 验证健康前缀、缺失前缀、恢复间隔和手动关闭。
func TestIPv6PrefixRecovery(t *testing.T) {
	modem := &fakeModem{}
	manager := newManager(modem, defaults)
	now := time.Now()
	status := WAN{Up: true, Autostart: true, Proto: "dhcpv6", Device: "eth2",
		IPv6: []Address{{"2001:db8::1", 64}}, IPv6Prefixes: []Address{{"2001:db8::", 64}},
		Route: []Route{{Target: "::", NextHop: "fe80::1"}}}
	for _, step := range []struct {
		offset    time.Duration
		prefixes  []Address
		autostart bool
		want      int
	}{
		{0, status.IPv6Prefixes, true, 0},
		{5 * time.Second, nil, true, 1},
		{10 * time.Second, nil, true, 1},
		{65 * time.Second, nil, false, 1},
		{70 * time.Second, status.IPv6Prefixes, true, 1},
	} {
		status.IPv6Prefixes, status.Autostart = step.prefixes, step.autostart
		if err := manager.checkIPv6("eth2", "", status, now.Add(step.offset)); err != nil {
			t.Fatal(err)
		}
		if len(modem.refreshed) != step.want {
			t.Fatalf("%s：刷新记录 %v，预期 %d 次", step.offset, modem.refreshed, step.want)
		}
	}
}
func (f *fakeModem) Publish(_ string, update NetworkUpdate) error {
	f.updates = append(f.updates, update)
	f.status.Up = update.LinkUp
	f.status.Device = update.Interface
	f.status.IPv4 = nil
	for _, addr := range update.Address {
		mask, _ := strconv.Atoi(addr["mask"])
		f.status.IPv4 = append(f.status.IPv4, Address{addr["ipaddr"], mask})
	}
	return nil
}
func (f *fakeModem) Command(_, input string, _ time.Duration) (AT, error) {
	f.commands = append(f.commands, input)
	switch input {
	case "AT+CPIN?":
		return AT{"OK", []string{"+CPIN: READY"}}, nil
	case "AT+CGACT?":
		state := "0"
		if f.active {
			state = "1"
		}
		return AT{"OK", []string{"+CGACT: 1," + state}}, nil
	case "AT+CGDCONT?":
		return AT{"OK", []string{"+CGDCONT: 1,\"IPV4V6\",\"cmnet\""}}, nil
	case "AT+CGACT=1,1":
		if f.failDial {
			return AT{}, errors.New("拨号失败")
		}
		f.active = true
	case "AT+CGPADDR=1":
		return AT{"OK", []string{"+CGPADDR: 1," + f.ip}}, nil
	case "AT+CGCONTRDP=1":
		if f.ip != "" {
			return AT{"OK", []string{"+CGCONTRDP: 1,5,cmnet," + f.ip + ".255.255.255.0,10.8.0.1,1.1.1.1"}}, nil
		}
	}
	return AT{Result: "OK"}, nil
}

func TestWatchPublishesOnlyChangesAndRedials(t *testing.T) {
	cfg := defaults
	cfg.Auto = true
	f := &fakeModem{device: Device{ID: "3-1", Port: "/dev/ttyUSB3", NIC: "eth2"},
		ip: "10.8.0.4", status: WAN{Proto: "fm350"}}
	m := newManager(f, cfg)
	m.inspect()
	m.inspect()
	if !f.active || len(f.updates) != 1 || f.updates[0].Routes[1]["netmask"] != "0" || f.updates[0].Routes[1]["gateway"] != "10.8.0.1" {
		t.Fatalf("首次拨号或重复刷新异常：%+v", f.updates)
	}
	f.ip = "10.8.0.5"
	m.inspect()
	if len(f.updates) != 2 || f.updates[1].Address[0]["ipaddr"] != f.ip {
		t.Fatalf("地址变化未刷新：%+v", f.updates)
	}
	f.active = false
	m.inspect()
	if len(f.updates) != 4 || f.updates[2].LinkUp || !f.updates[3].LinkUp {
		t.Fatalf("掉拨号恢复异常：%+v", f.updates)
	}
	f.device = Device{}
	m.inspect()
	if len(f.updates) != 5 || f.updates[4].LinkUp {
		t.Fatalf("拔除后仍保留网络配置：%+v", f.updates)
	}
}

func TestWatchBackoffAndObservation(t *testing.T) {
	cfg := defaults
	f := &fakeModem{device: Device{ID: "3-1", Port: "/dev/ttyUSB3", NIC: "eth2"},
		status: WAN{Proto: "static"}, failDial: true}
	m := newManager(f, cfg)
	m.inspect()
	if slices.Contains(f.commands, "AT+CGACT=1,1") || len(f.updates) != 0 {
		t.Fatal("监测模式改动了拨号或网络")
	}
	m.config.Auto = true
	f.status.Proto = "fm350"
	f.commands = nil
	first := m.inspect()
	m.inspect()
	if first.RetryAt == nil || strings.Count(strings.Join(f.commands, "\n"), "AT+CGACT=1,1") != 1 {
		t.Fatalf("重试退避异常：%+v", f.commands)
	}
}

// TestStaticWAN 验证静态接口的自动拨号及 IPv6 前缀恢复。
func TestStaticWAN(t *testing.T) {
	cfg := defaults
	cfg.Auto = true
	modem := &fakeModem{
		device: Device{ID: "3-1", Port: "/dev/ttyUSB3", NIC: "eth2"},
		ip:     "10.8.0.4",
		status: WAN{Proto: "static", Up: true, Autostart: true, Device: "eth2", IPv4: []Address{{"10.8.0.4", 24}}},
	}
	manager := newManager(modem, cfg)
	state := manager.inspect()
	if !modem.active || state.Message != "巡检完成" || len(modem.updates) != 0 {
		t.Fatalf("静态接口拨号或网络参数异常：%s，%+v", state.Message, modem.updates)
	}
	manager.ipv6CheckAfter = time.Time{}
	status6 := WAN{Proto: "dhcpv6", Autostart: true, LinkDevice: "eth2"}
	if err := manager.publishAddress("eth2", PDP{IPv4: modem.ip, Prefix: 24}, modem.status, status6); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(modem.refreshed, []string{cfg.IPv6WAN}) || len(modem.updates) != 0 {
		t.Fatalf("静态接口的 IPv6 恢复异常：%v，%v", modem.refreshed, modem.updates)
	}
	modem.ip = "10.8.0.67"
	manager.inspect()
	manager.inspect()
	if !slices.Equal(modem.rebuilt, []Address{{"10.8.0.67", 24}}) || len(modem.updates) != 0 {
		t.Fatalf("静态地址重建次数或地址异常：%v，%v", modem.rebuilt, modem.updates)
	}
}

func TestATResponses(t *testing.T) {
	pdp := parsePDP(
		AT{"OK", []string{"+CGPADDR: 1,\"10.9.8.7\",\"32.1.13.184.0.0.0.0.0.0.0.0.0.0.0.1\""}},
		AT{"OK", []string{"+CGCONTRDP: 1,5,cmnet,,,10.9.8.1,8.8.8.8"}},
		AT{"OK", []string{"+GTDNS: 1,8.8.8.8,1.1.1.1"}}, 1, 24)
	if pdp.IPv4 != "10.9.8.7" || pdp.Gateway != "10.9.8.1" || !slices.Equal(pdp.IPv6, []string{"2001:db8::1"}) || len(pdp.DNS) != 2 {
		t.Fatalf("动态网络参数解析异常：%+v", pdp)
	}
	metrics := parseSignals(AT{"OK", []string{"+CESQ: 99,99,255,255,23,44,255,255,255"}}, AT{})
	if len(metrics) != 2 || metrics[0].Value != -97 || metrics[0].Level != 2 {
		t.Fatalf("信号解析异常：%+v", metrics)
	}
	if got := parseCA(AT{"OK", []string{"+GTCAINFO: LTE PCC: 103,12,200,SCC1:2,0,101"}}); got != "有活动辅载波" {
		t.Fatal(got)
	}
	cells := parseCells(AT{"OK", []string{"+GTCCINFO:", "1,4,460,00,19,25601,1450,22,103", "2,4,460,00,19,15,1450,22,103"}})
	if len(cells) != 1 || cells[0].Station != "100" || cells[0].PLMN != "46000" {
		t.Fatalf("服务小区解析异常：%+v", cells)
	}
}

func TestCarrierWithBlankGateway(t *testing.T) {
	pdp := parsePDP(AT{"OK", []string{`+CGPADDR: 3,"10.18.163.61","0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.1"`}},
		AT{"OK", []string{`+CGCONTRDP: 3,,"ctiot","","","202.101.224.68","202.101.226.68"`}},
		AT{"OK", []string{`+GTDNS: 3,"202.101.224.68","202.101.226.68"`}}, 3, 24)
	if pdp.Gateway != "" || len(pdp.IPv6) != 0 || len(pdp.DNS) != 2 {
		t.Fatalf("网关、IPv6 或 DNS 解析异常：%+v", pdp)
	}
	cfg := defaults
	cfg.GatewayHost = 1
	f := &fakeModem{}
	m := newManager(f, cfg)
	for _, ip := range []string{"10.18.163.61", "10.18.164.61"} {
		pdp.IPv4 = ip
		if err := m.publishAddress("eth2", pdp, WAN{}, WAN{}); err != nil {
			t.Fatal(err)
		}
	}
	if f.updates[0].Routes[1]["gateway"] != "10.18.163.1" || f.updates[1].Routes[1]["gateway"] != "10.18.164.1" {
		t.Fatalf("回退网关未随子网更新：%+v", f.updates)
	}
}

// TestIPv6DefaultRoute 验证同一前缀下默认路由丢失、限频和恢复。
func TestIPv6DefaultRoute(t *testing.T) {
	modem := &fakeModem{}
	manager := newManager(modem, defaults)
	now := time.Now()
	status := WAN{Up: true, Autostart: true, Proto: "dhcpv6", Device: "eth2",
		IPv6: []Address{{"2001:db8::1", 64}}, IPv6Prefixes: []Address{{"2001:db8::", 64}}}
	for _, step := range []struct {
		seconds int
		routes  []Route
		want    int
	}{
		{-5, []Route{{Target: "::", NextHop: "fe80::2"}}, 0},
		{0, nil, 1},
		{59, nil, 1},
		{60, []Route{{Target: "::", Mask: 64}}, 2},
		{120, []Route{{Target: "::", NextHop: "fe80::2"}}, 2},
	} {
		status.Route = step.routes
		if err := manager.checkIPv6("eth2", "2001:db8::/64", status, now.Add(time.Duration(step.seconds)*time.Second)); err != nil {
			t.Fatal(err)
		}
		if len(modem.refreshed) != step.want {
			t.Fatalf("%d 秒时刷新次数 %d，预期 %d", step.seconds, len(modem.refreshed), step.want)
		}
	}
}
