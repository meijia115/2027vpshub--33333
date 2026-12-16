# 定稿软件配置参数参考（v1.1）

- 版本：v1.2（✅ 已批准生效）
- 日期：2026-12-16
- 上位文件：[00-宪法.md](../00-宪法.md)（第三章定稿版本清单）
- 用途：供所有开发智能体在编写配置文件生成逻辑与 `testdata/` 对照测试时查阅，是本项目软件参数的唯一依据（原审查附录不收入本仓库）。

> 规则：如存档软件实测参数与本文件有差异，开发智能体不得自行猜测，须写入交付单“有疑问的地方”，由总指挥对照存档二进制与官方源码核对并更新本文件。

---

## 一、Xray（v26.11.9）

- 配置文件：`/usr/local/etc/xray/config.json`（仅 `edge` 可写）
- 检查命令：`xray run -test -c <临时文件>`
- **443 主链路两种状态统一发 PROXY protocol**：
  - **直通状态**：监听 `:443`，将流量原样转发至 `127.0.0.1:8443` 并开启 PROXY protocol（例如采用 `vless` + `fallbacks` 设 `xver: 1` 或支持 `proxyProtocol` 的 outbound），确保直通状态下 Caddy 同样拿到访客真实 IP（宪法第 24 条）。
  - **Reality 状态**：默认 `VLESS + Reality + Vision`（`flow: "xtls-rprx-vision"`），备用 `XHTTP`（仅填随机 `path`，其余保持官方默认）。
  - `realitySettings`：
    - `target`（或 `dest` 按 v26.11.9 规范）：固定为 `127.0.0.1:8443`
    - `xver`：`1`（向 Caddy 传递访客真实 IP）
    - `serverNames`：用户自己网站的域名列表（禁止填写外部网站或 CDN 域名）
    - `privateKey`：随机 X25519 私钥
    - `shortIds`：随机 16 位十六进制（不允许空值）
    - `minClientVer`、`maxTimeDiff`：**不填**，保持官方默认
    - 回落限速：**默认关闭**，禁止固定数值限速
- 客户端默认参数：指纹 `chrome`，每用户随机 `spiderX`；1GB 小机默认关闭广告屏蔽，默认开启屏蔽内网。

---

## 二、Caddy（2.11.9）

- 配置文件：`/etc/caddy/Caddyfile`（仅 `edge` 可写）
- 检查命令：`caddy validate --config <临时文件> --adapter caddyfile`
- **双回环端口架构**：
  - `:80`：仅提供 ACME HTTP-01 验证文件，其余全部 301 跳转 HTTPS；禁用 Caddy 自动申请证书（`auto_https disable_certs`）。
  - `127.0.0.1:8443`：**专供 Xray 入口**，全局 `servers` 启用 `proxy_protocol` listener wrapper（仅信任 `127.0.0.1/32`），并将真实 IP 透传给后端面板与网站。
  - `127.0.0.1:8444`：**不启用 `proxy_protocol`**，专供 Hysteria 2 伪装反向代理（`masquerade`）及面板本机健康检查使用。
- 站点安全屏蔽（所有站点统一前置）：拒绝访问 `.env`、`.git`、`.db`、`.sqlite`、`.sql`、`.bak`；用户附加配置（伪静态）排在屏蔽规则之后。
- 面板站点：迁至 443 并使用正式证书后，添加 HSTS 响应头。

---

## 三、Hysteria 2（v2.14.0）

- 配置文件：`/etc/hysteria/config.yaml`（`nodes` 模块写）
- 监听端口：`UDP 443`，配合随机范围端口跳跃（通过 `firewall` 端口登记接口登记 UDP 范围）。
- 伪装模式（默认，不开混淆）：
  - `masquerade.type: proxy`
  - `masquerade.proxy.url`: 指向本机 Caddy 的非 PROXY protocol 端口 `https://127.0.0.1:8444`（并设置 `rewriteHost: false` / 正确 `Host` 与 `insecure: true` 仅限本机回环）。
- 混淆模式（一键切换，开混淆时自动关闭伪装）：
  - `gecko` 混淆参数严格使用 `minPacketSize` / `maxPacketSize`。
- 小内存优化：1GB 内存机器自动下调 QUIC 接收窗口（保持官方要求比例）。

---

## 四、dae（v1.1.0，仅 GCP 免费机推荐）

- 配置文件：`/usr/local/etc/dae/config.dae`（`0600`），GeoIP 数据 `/usr/local/share/dae/geoip.dat`
- 环境变量：`DAE_LOCATION_ASSET=/usr/local/share/dae`
- 检查命令：`dae validate -c <临时文件>`
- 关键安全参数：
  - `allow_insecure: false`
  - **防锁死规则**：仅对 SSH、面板端口、80、443、8443、8444、Hysteria 端口的回包及 `NetworkManager`、`systemd-resolved`、`sshd`、`vps-hub` 使用 `must_direct`。**严禁将 `xray`、`hysteria` 加入 `must_direct` 的 `pname` 列表**。
  - **CDN 严格分流**：`dip(geoip:cdnip) -> remote_group`（禁止回退直连，即使远程节点全部不可用也不直连）。

---

## 五、PHP（8.3.37，纯静态单文件）

- 运行用户：`www-data`（组 `www-data`）
- 监听地址：`127.0.0.1:9000`（FastCGI）
- 网站目录权限：`/var/www/<域名>/` 统一归属 `www-data:www-data`，目录 `0755`，文件 `0644`；上传/解压及“修复权限”后自动执行 `chown -R www-data:www-data`。
- Caddy 对接：`php_fastcgi 127.0.0.1:9000`。

---

## 六、Teldrive（2.0.16，永久固定）

- 配置文件：`/etc/teldrive/config.toml`（权限 `0600`）
- 监听地址：仅 `127.0.0.1:8080`
- 关键密钥（**一旦生成永不重新生成、永不覆盖**，宪法第 18 条）：
  - `signing-key`（JWT 签名密钥）：至少 32 字符随机串
  - `data-key` / 加密密钥：Base64 编码，解码后严格 32 字节（注意核对 2.0.16 真实二进制所需的键名与整数版本号格式，避免与 2.0.17 混用）
- 安全项：引导填写允许登录的 Telegram 用户名（`allowed-users`）；留空时页面醒目警告。
- 外部 PostgreSQL 备份：配置测试连接时同步检查本机 `pg_dump` 已安装且主版本不低于目标 PG 主版本。

---

## 七、Rclone（v1.76.0 Teldrive 专用版，永久固定）

- 配置文件：`/etc/vps-hub/rclone.conf`（权限 `0600`）
- 关键配置项：`type = teldrive`、`api_host = http://127.0.0.1:8080`、`api_key = <Teldrive API Key>`
- WebDAV 服务（`rclone-webdav`）：仅监听 `127.0.0.1:18080`，自动生成独立 WebDAV 账号密码并同步写入 OpenList 挂载配置。
- 小内存优化：1GB 机器默认 `upload_concurrency = 2`。

---

## 八、OpenList（v4.2.10）、Aria2（1.37.0）、Chromium

- **OpenList**：仅监听 `127.0.0.1`（默认 5244，可改），数据目录 `/opt/vps-hub/data/openlist/`，外部访问由 `drive` 模块通过 `edge` 网站登记接口创建反向代理。
- **Aria2**：配置文件 `/etc/aria2/aria2.conf`，仅监听 `127.0.0.1:6800`，开启 RPC 密钥；首次启动前确保 `aria2.session` 文件存在；Tracker 列表每周从本仓库 `lists/aria2-trackers.txt` 更新。
- **Chromium（保活专用）**：路径 `/opt/vps-hub/apps/chromium/<版本>/`，以专用普通用户运行，强制携带 `--disable-dev-shm-usage`，并通过 systemd `MemoryMax` 限制内存上限，防止 1GB 机器 OOM。

---

## 修改记录

| 日期 | 版本 | 修改内容 | 批准 |
|---|---|---|---|
| 2026-12-16 | v1.1 | 新增定稿软件参数参考文档，补齐原 `audit/01-附录` 引用，明确 Caddy 8443/8444 双端口与 PHP-FPM 权限约定 | ✅ 我已批准（2026-12-16） |
| 2026-12-16 | v1.2 | 用途说明不再指向仓库外的 `audit/` 附录，明确本文件为唯一依据 | ✅ 我已批准（2026-12-16） |
