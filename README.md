# FM350-GL 管理

面向 OpenWrt 上的 Fibocom FM350-GL USB RNDIS 模组。LuCI 原生页面通过 rpcd 和 ubus 调用 Go 服务。Go 进程发现模组、串行收发 AT、管理 PDP 和定期巡检，OpenWrt netifd 管理网卡、地址、路由和 DNS。

## 管理页面

| 页面 | 功能 |
| --- | --- |
| 状态总览 | 型号、固件、SIM、USB 路径及速率、AT 端口、RNDIS 网卡、运营商、服务小区、LTE 宏站 eNB ID、载波聚合、信号强度、PDP 与网卡地址、流量速率及累计字节 |
| AT 命令 | 发送单行命令、查看完整文本响应和结果码、选用常用查询命令 |
| 拨号管理 | 保存 APN、CID、PDP 类型、接口名、IPv4 前缀、网关、DNS 和默认路由选项，开启自动拨号或手动拨号和断开 |
| 日志 | 查看最近 300 条服务事件，按信息或警告筛选，每 5 秒刷新。记录模组在线状态、拨号重试、IP 和路由更新及手动操作结果 |

LTE 宏站 eNB ID 以 ECI 的高 20 位显示。NR 显示模组报告的 NCI、TAC、PCI、频段和频点。信号表格以中文显示指标名称，读数单位为 dBm 或 dB。读数单元格以灰色为底，用红、黄、绿表示信号弱、中、强，条带长度按各指标的显示范围计算。流量计数取自 RNDIS 网卡。

## 工作流程图

### 服务启动与保存拨号配置

```mermaid
flowchart TD
    Start["OpenWrt 启动"] --> Service["procd 启动 fm350-gl"]
    Service --> Load["读取 UCI 拨号参数"]
    Load --> Configured{"已有拨号配置？"}
    Configured -->|有| Setup["生成或更新 FM350 和 DHCPv6 接口、WAN 防火墙绑定"]
    Configured -->|无| Wait["等待配置，采集模组状态"]

    LuCI["LuCI 保存拨号配置"] --> RPC["rpcd 通过本地套接字调用服务"]
    RPC --> Validate["校验 APN、CID、PDP 类型和接口参数"]
    Validate -->|通过| Setup
    Validate -->|失败| Error["向 LuCI 返回错误"]
    Setup --> Apply{"网络配置应用成功？"}
    Apply -->|否，LuCI 保存| Error
    Apply -->|否，服务启动| Log["记录告警并进入巡检"]
    Apply -->|是，LuCI 保存| Commit["保存到 /etc/config/fm350_gl，触发巡检"]
    Apply -->|是，服务启动| Watch["进入巡检"]
    Commit --> Watch
    Log --> Watch
    Wait --> Watch
```

### 拨号、地址下发与恢复

```mermaid
flowchart TD
    Tick["到达巡检间隔或收到操作请求"] --> Find["发现 USB 模组、AT 端口和 RNDIS 网口"]
    Find --> Found{"找到可用 AT 端口？"}
    Found -->|否| Missing["等待模组，释放已发布的 FM350 接口地址"]
    Found -->|是| Inspect["检查 SIM、netifd 接口和 PDP 状态"]
    Inspect --> Allowed{"具备拨号条件且启用自动拨号或已请求立即拨号？"}
    Allowed -->|是| Dial["按需设置 APN、PDP 类型和 CID，激活或恢复 PDP"]
    Dial --> Outcome{"拨号操作成功？"}
    Outcome -->|否| Backoff["记录错误并延长重试间隔"]
    Outcome -->|是| Read["读取活动 PDP 的地址和 DNS"]
    Allowed -->|否| Read

    Read --> Address{"PDP 已激活且取得地址？"}
    Address -->|否| Retry["等待下一轮；活动 PDP 连续三轮无地址时触发恢复"]
    Address -->|是| Ready{"FM350 接口已就绪？"}
    Ready -->|否| Report["更新 LuCI 状态与日志"]
    Ready -->|是| Publish["通过 ubus 通知 netifd，按需更新网口 IPv4、路由和 DNS"]
    Publish --> IPv6{"启用了 IPv6，且地址、前缀或默认路由需要刷新？"}
    IPv6 -->|是| Renew["在限频条件下重启 DHCPv6 客户端，重新获取前缀"]
    IPv6 -->|否| Report
    Renew --> Report
    Missing --> Report
    Retry --> Report
    Backoff --> Report
    Report --> Tick
```

## 构建与安装

### OpenWrt 软件包

| 固件 | 主包 | 离线包 |
| --- | --- | --- |
| OpenWrt 25.12.6 x86/64 | `luci-app-fm350-gl-1.0.0-r2.apk` | `fm350-gl-openwrt-25.12.6-x86_64-apk.zip` |
| OpenWrt 24.10.5 x86/64 | `luci-app-fm350-gl_1.0.0-r2_x86_64.ipk` | `fm350-gl-openwrt-24.10.5-x86_64-ipk.zip` |

主包包含 Go 服务、procd 启动脚本、netifd 协议、rpcd 入口和 ACL、LuCI 菜单及页面。离线包额外包含该固件版本的 OpenWrt 官方 USB 串口和 RNDIS 驱动依赖。驱动要求内核 ABI 与包的依赖声明一致。

解压与固件匹配的离线包，将其中的安装文件放到路由器的同一个目录，再在该目录执行对应命令：

```sh
# OpenWrt 25.12.6
apk add --allow-untrusted ./*.apk

# OpenWrt 24.10.5
opkg install ./*.ipk
```

软件包安装后由 procd 启动 `fm350-gl` 服务。打开 LuCI「服务 → FM350-GL → 拨号管理」，填写并保存参数即可生成网络配置。首次加载 netifd 协议时，网络服务会短暂重启。

构建软件包时，将本项目的 `package/Makefile` 放入匹配的 OpenWrt SDK 的 `package/luci-app-fm350-gl/`，将 `*.go`、`go.mod`、`luci/` 和 `openwrt/` 放入其 `src/`，再从 SDK 根目录运行 `make package/luci-app-fm350-gl/compile CONFIG_PACKAGE_luci-app-fm350-gl=m`。

## 接入 OpenWrt 网络

拨号参数保存在 UCI 的 `/etc/config/fm350_gl`。保存后，程序按填写的名称创建 Fibocom FM350-GL 和 DHCPv6 接口，将其加入 WAN 防火墙区域。netifd 根据 PDP 结果在 RNDIS 网口配置 IPv4 地址、路由和 DNS。DHCPv6 接口使用 `extendprefix=1`，将上游 /64 前缀延伸到 LAN。IPv4 单栈拨号只创建 IPv4 接口。

启用自动拨号后，procd 启动服务时会应用 UCI 配置并恢复拨号。可用 `/etc/init.d/fm350-gl status` 查询服务，用 `logread -e fm350-gl` 查看日志。

| 常用参数 | 默认值及含义 |
| --- | --- |
| CID | `1`，用于 AT 上下文读写和激活 |
| APN | 留空沿用模组定义。手工配置时填运营商提供的 APN，例如 `cmnet`、`3gnet` 或 `ctnet` |
| PDP 类型 | `IPV4V6` 双栈，可选择 `IP` 或 `IPV6` |
| 巡检间隔 | `15` 秒，从上轮结束计时 |
| 重试间隔 | 从 `15` 秒起逐步加倍，最多 `300` 秒 |
| IPv4 前缀 | 优先使用模组返回的掩码，回退为 `/24` |
| IPv4 网关 / DNS | 优先读取 PDP 动态参数，可根据运营商连接配置覆盖。模组省略网关时，可配置回退网关主机号并按当前子网计算 |
| IPv4 默认路由 | 启用。存在网关时安装经网关的默认路由，缺省网关时安装设备路由 |

值守根据 `CGACT` 和 PDP 地址判断是否掉线。启用自动拨号时，PDP 未激活会触发重拨，连续三轮发现活动 PDP 无地址会触发恢复。查询暂时失败时保留已应用的网络参数。PDP 参数变化由 netifd 更新网卡和路由。巡检检查 DHCPv6 接口的公网地址、前缀和默认路由。缺失时或模组报告的 IPv6 地址变化时，重新启动对应 DHCPv6/RA 客户端以请求前缀，刷新间隔至少 60 秒。手动断开会关闭自动拨号。

## LuCI RPC 权限

rpcd 对象为 `fm350-gl.rpc`，权限组为 `luci-app-fm350-gl`。查看状态、配置和日志使用读权限，修改配置、发送 AT 命令和拨号操作使用写权限。Go 服务通过仅本机 root 可访问的 Unix 套接字连接 rpcd。串口繁忙时，LuCI 会显示重试提示。

AT 指令定义参考 [Fibocom FM350 AT Commands User Manual V2.10](https://www.minipc.de/support_db/support_files/Fibocom_FM350_AT%20Commands%20User%20Manual_V2.10.pdf)，USB 端口绑定参考 [Linux option 驱动设备描述](https://lists.openwall.net/linux-kernel/2024/06/26/1020)。
