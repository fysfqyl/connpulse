<div align="center">

# ConnPulse

极简、轻量、零外部依赖的服务器全协议实时连接监控面板  
公开视图自动脱敏 IP · 管理员登录后显示完整 IP · 3D 点阵地球仪实时飞线 · ASCII 锦鲤池塘背景

![Go](https://img.shields.io/badge/Go-1.22+-00ADD8?style=flat-square&logo=go&logoColor=white)
![Docker](https://img.shields.io/badge/Docker-amd64%20%7C%20arm64-2496ED?style=flat-square&logo=docker&logoColor=white)
![Zero Deps](https://img.shields.io/badge/%E5%A4%96%E9%83%A8%E4%BE%9D%E8%B5%96-0-5f8a52?style=flat-square)

<br>

<img src="docs/preview.jpg" alt="ConnPulse 实时连接监控面板预览" width="100%">

<sub>注：上方为浅色宣纸主题概念预览（支持浅色 / 深色 / 跟随系统切换；最新页面已升级为可拖拽旋转 3D 点阵地球仪 + <code>ascii-pond</code> 动态背景）</sub>

</div>

---

## 核心特性

- **全协议采集**：Linux 下优先读取 `/proc/net/nf_conntrack`（覆盖 TCP / UDP / ICMP / ICMPv6 / SCTP / GRE / ESP / DCCP 等全部协议），同时合并 `/proc/net/{tcp,tcp6,udp,udp6,raw,raw6,icmp,icmp6}` 兜底去重；非 Linux 平台自动降级使用 `netstat`。
- **严格后端脱敏**：未登录时，API 与 SSE 实时推送流**绝不下发原始完整 IP、本地 IP、ASN 及网络标记**（公开地图坐标四舍五入至 `0.1°` 仅用于绘制飞线）；管理员登录后无缝切换至完整 IP 与高精度详情视图。
- **高精度归属地引擎**：
  - 内置纯 Go 零依赖 `ip2region v2 (.xdb)` 离线查询器（微秒级，镜像构建时默认自动内置）。
  - 可选异步在线高精度补全（`ip-api.com` / `ipinfo.io`），自动获取区县、ISP、ASN、经纬度、是否代理/机房/移动网络，并带内存缓存与速率限制。
- **可旋转 3D 点阵地球仪 + 球面大圆弧飞线**：支持鼠标拖拽旋转与惯性、自动慢转、一键「全球旋转 / 聚焦中国 / 定位节点」，实时从用户归属地跨球面飞向服务器所在地。
- **ASCII 锦鲤池塘动态背景**：直接集成开源项目 [stqfdyr/ascii-pond](https://github.com/stqfdyr/ascii-pond)（MIT），锦鲤会随鼠标互动、点击空白水面撒鱼食、自动避让卡片，并与浅色/深色主题平滑联动。
- **实时筛选与检索**：支持协议分段胶囊（全部 / TCP / UDP / ICMP / 其他）、来源地区胶囊点击筛选，以及 `Ctrl + K` 实时搜索。

---

## 一、Docker 一键部署（推荐）

### 方式 1：一条命令直接启动

```bash
docker run -d --name connpulse \
  --restart unless-stopped \
  --network host \
  --cap-add NET_ADMIN \
  -e CONNPULSE_ADMIN_USER=admin \
  -e CONNPULSE_ADMIN_PASS="你的强密码" \
  -e CONNPULSE_SERVER_NAME="我的服务器" \
  ghcr.io/fysfqyl/connpulse:latest
```

### 方式 2：使用 Docker Compose 部署

```bash
cp .env.example .env
# 按需编辑 .env 设置 CONNPULSE_ADMIN_PASS
docker compose up -d --build
```

访问 `http://服务器IP:8080` 即可看到实时连接面板。

> **提示**  
> - 仅体验界面和飞线效果时，加上 `-e CONNPULSE_DEMO=true`（无需公网流量）。  
> - 如果在部分 Linux 发行版上容器日志提示无法读取 `/proc/net/nf_conntrack`，请将 `--cap-add NET_ADMIN` 替换为 `--privileged`，并在宿主机执行 `sudo modprobe nf_conntrack`。

---

## 二、常用环境变量

| 命令行参数 | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `-listen` | `CONNPULSE_LISTEN` | `:8080` | 监听地址 |
| `-interval` | `CONNPULSE_INTERVAL` | `1s` | 连接采样间隔 |
| `-admin-user` | `CONNPULSE_ADMIN_USER` | `admin` | 管理员用户名 |
| `-admin-pass` | `CONNPULSE_ADMIN_PASS` | 随机生成 | 管理员密码 |
| `-mask-v4` | `CONNPULSE_MASK_V4` | `2` | IPv4 脱敏保留段数（1~3） |
| `-mask-v6` | `CONNPULSE_MASK_V6` | `2` | IPv6 脱敏保留组数（1~4） |
| `-include-private` | `CONNPULSE_INCLUDE_PRIVATE` | `true` | 是否显示内网地址 |
| `-include-loopback` | `CONNPULSE_INCLUDE_LOOPBACK` | `false` | 是否显示回环地址 |
| `-exclude-ports` | `CONNPULSE_EXCLUDE_PORTS` | 空 | 排除的本地端口（如 `8080,22`） |
| `-protocols` | `CONNPULSE_PROTOCOLS` | 空 | 协议白名单（如 `TCP,UDP,ICMP`） |
| `-xdb` | `CONNPULSE_XDB_PATH` | `ip2region.xdb` | 离线库路径 |
| `-geo-online` | `CONNPULSE_GEO_ONLINE` | `true` | 是否开启异步在线高精度补全 |
| `-geo-source` | `CONNPULSE_GEO_SOURCE` | `auto` | `auto` / `ip-api` / `ipinfo` |
| `-ipinfo-token` | `CONNPULSE_IPINFO_TOKEN` | 空 | ipinfo.io Token（可选） |
| `-server-name` | `CONNPULSE_SERVER_NAME` | `本机服务器` | 地图飞线终点节点名称 |
| `-server-lat` | `CONNPULSE_SERVER_LAT` | 自动探测 | 服务器纬度（可选手动指定） |
| `-server-lon` | `CONNPULSE_SERVER_LON` | 自动探测 | 服务器经度（可选手动指定） |
| `-cookie-secure` | `CONNPULSE_COOKIE_SECURE` | `false` | HTTPS 反代下建议设为 `true` |
| `-trust-proxy` | `CONNPULSE_TRUST_PROXY` | `false` | 反代后开启以正确识别限流 IP |
| `-demo` | `CONNPULSE_DEMO` | `false` | 演示模式 |

---

## 三、手动编译（可选）

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o connpulse-linux-amd64 .
```

## 致谢

- 网页动态锦鲤池塘背景：[stqfdyr/ascii-pond](https://github.com/stqfdyr/ascii-pond)（MIT License）
- 配色与极简纸感主题灵感来源：[InkPond](https://inkpond.monitor-themes.pages.dev/)
- 离线 IP 归属地库：[ip2region](https://github.com/lionsoul2014/ip2region)
