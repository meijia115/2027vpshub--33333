# VPS Hub

VPS Hub 是一个装在**新开的 VPS** 上的中文管理面板：一个单独的程序文件（Go 语言编写），数据存在本机 SQLite 数据库里，网页界面打包在程序里面，不依赖 Docker，不依赖外部数据库。支持 Debian 12 及以上、Ubuntu 24 及以上，amd64 和 arm64 两种 CPU。

所有规则都写在 `docs/` 里，开发前请先读 `docs/00-宪法.md`。

## 当前进度

第一段“打地基”进行中（F1 已完成 14 / 27 条，进度见 `docs/进度表.md`）：

- **core-01**：项目骨架、`tools/` 下 6 个检查工具、GitHub 9 项自动检查。
- **core-02**：`internal/core/` 下 7 个基础包：`config`（路径和设置项名）、`errs`（中文统一错误）、`clock`（时区）、`secret`（master.key、加密、密码、打码）、`execx`（执行系统命令）、`safefile`（安全改配置文件）、`store`（SQLite 数据库）。
- **core-03**：`host`（主机信息、SSH 端口、公网 IP）、`svc`（系统服务管理）、`events`（进度推送、审计日志、事件钩子）。
- 下一步：core-04 做 `jobs`（后台和定时任务）、`guard`（危险改动自动恢复）；之后做定稿清单和下载器。

程序还没有业务功能，只能运行 `vps-hub version` 查看版本号、编译时间、Go 版本和定稿清单版本；其他命令都会提示“尚未实现”。有代码的包各自带一份中文 `README.md`，还没开工的包只有一个 `doc.go`，写明它将来负责什么。

## 目录

| 目录 | 内容 |
|---|---|
| `cmd/vps-hub/` | 程序入口（`vps` 是它的短名） |
| `internal/core/*` | 地基层：配置、数据库、加密、执行命令、安全改配置、危险改动保护、服务、定时任务、时区、中文错误、事件、主机信息 |
| `internal/manifest`、`fetch`、`edge`、`firewall`、`auth` | 公共设施层：定稿清单、下载、443 主链路、防火墙、登录与安全 |
| `internal/modules/*` | 业务层：软件商店、网站与证书、节点、dae、流量熔断、备份、网站保活、网盘、通知、系统设置 |
| `internal/api`、`internal/cli` | 门面层：网页接口、命令行 |
| `tools/` | GitHub 自动检查用的小工具（只在 GitHub 上运行，不会装到 VPS 上） |
| `.github/workflows/ci.yml` | GitHub 自动检查 |
| `docs/` | 文档（宪法、架构、接口约定、规范、需求、验收、协作规则、交付单） |

调用方向只能向下：`cmd → api、cli → modules/* → edge、firewall、fetch、auth → manifest → core/*`，业务模块之间不能互相调用（`docs/01-架构与目录.md` 第五节）。

## GitHub 自动检查（每次推送、每次拉取请求都会运行）

| # | 检查 | 用到的工具 |
|---|---|---|
| 1 | 代码格式、静态检查 | `gofmt`、`go vet`、`staticcheck v0.8.2` |
| 2 | 全部测试（含数据竞争检测）和覆盖率门槛：地基层 80%、业务层 60%，还没有代码的包暂时跳过 | `go test -race`、`tools/covercheck` |
| 3 | amd64、arm64 两个版本都能编译，并且都是静态链接；同一份代码编译两次结果一致 | `go build`、`tools/elfcheck` |
| 4 | 依赖规则 | `tools/depcheck` |
| 5 | 禁用写法：整句交给 shell 执行、`execx` 以外用 `os/exec`、直接写配置文件、`fetch` 以外用默认 HTTP 客户端 | `tools/forbidscan` |
| 6 | 秘密扫描（测试用的假秘密一律以 `FAKE_SECRET_` 开头） | `tools/secretscan` |
| 7 | 依赖清单：`go mod verify`，`go mod tidy` 不改动文件 | `go mod` |
| 8 | 安装脚本检查（`deploy/` 下还没有脚本时跳过） | `shellcheck v0.12.0`（下载后核对 SHA-256） |
| 9 | 网页不能引用外部网站资源（`web/` 还不存在时跳过） | `tools/webscan` |

Go 版本固定为 **go1.27.5**（`go.mod` 里的 `toolchain` 行）。目前用到两个经批准的第三方组件：`modernc.org/sqlite v1.64.0`（纯 Go SQLite，配套 `modernc.org/libc v1.80.1`，不能单独升级 libc）和 `golang.org/x/crypto v0.62.0`（只用于 Argon2id 密码保存）；`go.sum` 已提交，以后新增组件必须先经批准，并和 `go.sum` 一起提交。

## 编译方法（参考）

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false \
  -ldflags "-X main.version=版本号 -X main.buildTime=编译时间 -X main.manifestVersion=清单版本" \
  -o vps-hub ./cmd/vps-hub
```

把 `GOARCH=amd64` 换成 `GOARCH=arm64` 就是 ARM 版本。
