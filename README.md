<div align="center">

# ConnPulse

极简、轻量、零外部依赖的服务器全协议实时连接监控面板  
公开视图严格脱敏 IP · 管理员登录后显示完整 IP · 可拖拽 3D 细密点阵地球仪飞线 · ASCII 锦鲤池塘背景

![Go](https://img.shields.io/badge/Go-1.22+-00ADD8?style=flat-square&logo=go&logoColor=white)
![Docker](https://img.shields.io/badge/Docker-amd64%20%7C%20arm64-2496ED?style=flat-square&logo=docker&logoColor=white)
![Zero Deps](https://img.shields.io/badge/%E5%A4%96%E9%83%A8%E4%BE%9D%E8%B5%96-0-5f8a52?style=flat-square)
![Online Demo](https://img.shields.io/badge/%E5%9C%A8%E7%BA%BF%E5%AE%9E%E4%BE%8B-conn.fysfqyl.win-c8623f?style=flat-square)

<br>

<img src="docs/preview.jpg" alt="ConnPulse 实时连接监控面板预览" width="100%">

<sub>注：上方为浅色宣纸主题概念预览；当前版本已升级为 <b>可拖拽旋转 3D 细密点阵地球仪</b>（七大洲 / 南极洲 / 五大洋 + 球面光影）与原版 <code>stqfdyr/ascii-pond</code> 动态锦鲤背景。</sub>

</div>

---

## 核心特性

### 1. 全协议实时采集 & 自动过滤内网
- **Linux 双通道采集**：优先读取 `/proc/net/nf_conntrack`（覆盖 TCP / UDP / ICMP / ICMPv6 / SCTP / GRE / ESP / DCCP 等全协议），同时合并 `/proc/net/{tcp,tcp6,udp,udp6,raw,raw6,icmp,icmp6}` 兜底去重；非 Linux 平台自动降级使用 `netstat`。
- **默认仅展示公网连接**：自动过滤回环地址、`RFC1918` 私有内网以及 **`RFC6598` CGNAT（`100.64.0.0/10`）**（如云厂商常见的 `100.100.*.*` 元数据/内网流量），需要查看内网时可显式开启。

### 2. 严格后端脱敏 & 管理员双视图
- **零泄露边界**：未登录状态下，API 与 SSE 实时推送流**绝不下发原始完整 IP、本地 IP、ASN 及代理/机房标记**（公开地图坐标仅保留 `0.1°` 精度用于绘制飞线）。
- **安全鉴权**：SHA-256 常量时间密码比对、随机 `HttpOnly` Session Cookie、登录失败滑动窗口防爆破限流。登录后通过双通道 SSE 无缝切换为完整 IP 与高精度元数据视图（ASN、代理/机房/移动网络标记、精确经纬度、本地 IP）。

### 3. 高精度多源归属地引擎
- **离线优先**：内置纯 Go 零依赖 `ip2region v2 (.xdb)` 查询器（微秒级响应，无需第三方 SDK）。
- **在线异步补全**：支持 `ip-api.com` / `ipinfo.io` 异步限流查询与内存缓存，自动补全区县、ISP、ASN、经纬度及代理/机房标记，绝不阻塞实时刷新。
- **自动定位节点**：启动时可自动探测服务器公网出口所在地作为飞线终点，也支持通过环境变量手动指定。

### 4. 可拖拽 3D 细密点阵地球仪 & 球面飞线
- **细密规则纬线网点**：按 `cos(lat)` 等间距排列（`1.6°` 步长）的小方块印刷网点与柔和球面径向光影，轮廓清晰锐利。
- **完整七大洲五大洋**：包含欧、亚、非、北美、南美、大洋洲、主要岛屿，并单独使用环极坐标边界函数渲染**南极洲**（避免跨 `±180°` 破面）。
- **丝滑交互**：顺向鼠标/触控拖拽旋转（支持惯性阻尼，纬度范围 `±83°` 可俯瞰南极）、自动缓慢自转、悬停点位显示脱敏/完整 IP 与归属地。
- **一键视角切换**：支持 **「全球旋转 / 聚焦中国 / 定位节点」** 平滑转动对准正中央，默认初始视角面向东亚/中国。
- **球面大圆弧飞线**：基于 Slerp 球面插值与高度隆起绘制 3D 飞线（按 TCP / UDP / ICMP / 其他协议配色），带动态光点拖尾与终点脉冲信标。

### 5. ASCII 锦鲤池塘背景 & 纸感主题
- 直接集成 MIT 开源项目 [stqfdyr/ascii-pond](https://github.com/stqfdyr/ascii-pond) 作为网页动态背景：锦鲤随鼠标互动、**点击空白水面撒鱼食**、游至卡片下方自动避让变淡。
- 参考 [InkPond](https://inkpond.monitor-themes.pages.dev/) 暖米宣纸色（`#f5f4f1`）与暖炭墨黑（`#1a1917`）配色，支持 **浅色 / 深色 / 跟随系统** 水波式平滑切换。
- 提供协议分段胶囊（全部 / TCP / UDP / ICMP / 其他）、来源地区胶囊点击筛选，以及 `Ctrl + K` 实时搜索。

---

## 一、Docker 一键部署（推荐）

### 方式 1：一条命令启动

```bash
docker run -d --name connpulse \
  --restart unless-stopped \
  --network host \
  --cap-add NET_ADMIN \
  -e CONNPULSE_ADMIN_USER=admin \
  -e CONNPULSE_ADMIN_PASS="你的强密码" \
  -e CONNPULSE_SERVER_NAME="我的服务器" \
  ghcr.io/fysfqyl/connpulse:main
```

> 国内服务器若直连 `ghcr.io` 较慢，可使用镜像加速前缀拉取：  
> `ghcr.nju.edu.cn/fysfqyl/connpulse:main`

### 方式 2：使用 Docker Compose 部署

```bash
cp .env.example .env
# 按需编辑 .env 设置 CONNPULSE_ADMIN_PASS
docker compose up -d --build
```

访问 `http://服务器IP:8080` 即可使用。

> **提示**  
> - 无公网流量时体验界面与飞线，加上 `-e CONNPULSE_DEMO=true` 即可进入演示模式。  
> - 若日志提示无法读取 `/proc/net/nf_conntrack`，可在宿主机执行 `sudo modprobe nf_conntrack`，并将 `--cap-add NET_ADMIN` 替换为 `--privileged`（未加载时也会自动走 `/proc/net/*` 兜底采集）。

---

## 二、Nginx HTTPS 反向代理（SSE 零缓冲）

通过 HTTPS 反代对外提供服务时，建议给容器加上：

```bash
-e CONNPULSE_COOKIE_SECURE=true \
-e CONNPULSE_TRUST_PROXY=true
```

Nginx 站点参考配置（重点关闭 `proxy_buffering` 确保实时飞线零延迟）：

```nginx
server {
    listen 80;
    listen [::]:80;
    server_name conn.example.com;
    return 301 https://$host$request_uri;
}

server {
    listen 443 ssl;
    listen [::]:443 ssl;
    http2 on;
    server_name conn.example.com;

    ssl_certificate /etc/letsencrypt/live/conn.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/conn.example.com/privkey.pem;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Connection "";
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_buffering off;
        proxy_cache off;
        chunked_transfer_encoding on;
        proxy_read_timeout 3600s;
        proxy_send_timeout 3600s;
    }
}
```

> 若服务器 80 端口无法进行 Let's Encrypt HTTP-01 验证，可使用 `certbot certonly --dns-cloudflare` 通过 DNS-01 方式签发证书。

---

## 三、常用环境变量与参数

| 命令行参数 | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `-listen` | `CONNPULSE_LISTEN` | `:8080` | HTTP 监听地址 |
| `-interval` | `CONNPULSE_INTERVAL` | `1s` | 连接采样间隔（最小 `300ms`） |
| `-admin-user` | `CONNPULSE_ADMIN_USER` | `admin` | 管理员用户名 |
| `-admin-pass` | `CONNPULSE_ADMIN_PASS` | 随机生成 | 管理员密码（留空则启动时打印至日志） |
| `-mask-v4` | `CONNPULSE_MASK_V4` | `2` | IPv4 脱敏保留段数（`1~3`） |
| `-mask-v6` | `CONNPULSE_MASK_V6` | `2` | IPv6 脱敏保留组数（`1~4`） |
| `-include-private` | `CONNPULSE_INCLUDE_PRIVATE` | `false` | 是否显示内网地址（含 RFC1918 与 CGNAT `100.64.0.0/10`） |
| `-include-loopback` | `CONNPULSE_INCLUDE_LOOPBACK` | `false` | 是否显示回环地址（`127.0.0.1` / `::1`） |
| `-exclude-ports` | `CONNPULSE_EXCLUDE_PORTS` | 空 | 排除的本地端口（如 `8080,22`） |
| `-protocols` | `CONNPULSE_PROTOCOLS` | 空 | 协议白名单（如 `TCP,UDP,ICMP`） |
| `-xdb` | `CONNPULSE_XDB_PATH` | `ip2region.xdb` | `ip2region v2` 离线库路径 |
| `-geo-online` | `CONNPULSE_GEO_ONLINE` | `true` | 是否开启异步在线高精度补全 |
| `-geo-source` | `CONNPULSE_GEO_SOURCE` | `auto` | 在线源：`auto` / `ip-api` / `ipinfo` |
| `-ipinfo-token` | `CONNPULSE_IPINFO_TOKEN` | 空 | `ipinfo.io` Token（可选） |
| `-geo-qpm` | `CONNPULSE_GEO_QPM` | `40` | 在线归属地查询每分钟最大请求数 |
| `-server-name` | `CONNPULSE_SERVER_NAME` | `本机服务器` | 地球仪飞线终点节点名称 |
| `-server-lat` | `CONNPULSE_SERVER_LAT` | 自动探测 | 服务器纬度（可选手动指定） |
| `-server-lon` | `CONNPULSE_SERVER_LON` | 自动探测 | 服务器经度（可选手动指定） |
| `-cookie-secure` | `CONNPULSE_COOKIE_SECURE` | `false` | HTTPS 反代下建议设为 `true` |
| `-trust-proxy` | `CONNPULSE_TRUST_PROXY` | `false` | 反代后开启以正确识别限流 IP |
| `-demo` | `CONNPULSE_DEMO` | `false` | 演示模式 |

---

## 四、项目结构

```text
connpulse/
├── main.go                       # 程序入口、内嵌前端与优雅退出
├── internal/
│   ├── auth/auth.go              # 常量时间密码校验、Session 与防爆破限流
│   ├── collector/                # Linux (nf_conntrack + /proc/net/*) 与跨平台兜底采集
│   ├── config/config.go          # CLI 参数与环境变量配置
│   ├── geo/                      # 纯 Go ip2region.xdb 解析器与异步在线补全
│   ├── mask/mask.go              # IPv4/IPv6 掩码脱敏与特殊地址识别
│   └── server/server.go          # 双通道 SSE、严格脱敏 JSON 与路由
├── web/index.html                # 3D 细密点阵地球仪 + ascii-pond 背景单页前端
├── Dockerfile                    # 多架构静态构建镜像（含健康检查）
├── docker-compose.yml            # 一键 Compose 部署配置
└── .github/workflows/            # GitHub Actions 自动构建发布 GHCR 多架构镜像
```

## 五、手动编译

零外部依赖（仅 Go 标准库），无需 `go mod download`：

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o connpulse-linux-amd64 .
```

## 致谢

- 网页动态锦鲤池塘背景：[stqfdyr/ascii-pond](https://github.com/stqfdyr/ascii-pond)（MIT License）
- 配色与极简纸感主题灵感：[InkPond](https://inkpond.monitor-themes.pages.dev/)
- 离线 IP 归属地库：[ip2region](https://github.com/lionsoul2014/ip2region)
