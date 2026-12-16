# 交付单：core 第 1 次（F1-01 项目骨架与 GitHub 自动检查）

- 日期：2026-12-16
- 分支：`dev/core`
- 开工包：`docs/开工包/F1-01-项目骨架与自动检查.md`
- 依据的文档版本：宪法 v1.1、01 v1.2、02 v1.1、03 v1.1、04 各文件 v1.2（E、J 为 v1.1）、05 v1.1、06 v1.2、software-params v1.2

## 完成了哪些需求条目

- 04-F1 第 F1-40 条：按 01 号第二节建好骨架。`go.mod` 写死 `go 1.27` 和 `toolchain go1.27.5`；目前没有任何第三方依赖，所以**不会生成 `go.sum`，也没有提交 `go.sum`**（处理方式见下面“go.sum 的处理”和“有疑问的地方”第 1 条）。
- 04-F1 第 F1-41 条：`.github/workflows/ci.yml` 落地 03 号第六节全部 9 项检查；顶层只读权限 `permissions: contents: read`；所有第三方动作固定到完整 40 位提交编号；Go、staticcheck、shellcheck 都写死版本。
- 04-F1 第 F1-42 条：依赖规则检查（`tools/depcheck`，只用标准库 `go/parser`）作为自动检查第 4 项。
- 附带：程序入口 `cmd/vps-hub` 预留 `version`、`buildTime`、`manifestVersion` 三个变量（用 `-ldflags -X` 写入），`vps-hub version` 用中文打印版本号、编译时间、Go 版本、定稿清单版本（对应宪法第 33 条、F5-25 的雏形）；其他命令打印“尚未实现”并以退出码 2 结束。**没有写任何业务功能。**

### go.sum 的处理

- 宪法第 32 条要求提交 `go.sum`。但 `go.sum` 只记录第三方依赖的指纹，本项目现在只用 Go 标准库，没有任何第三方依赖，Go 不会生成 `go.sum`，硬造一个空文件反而会被 `go mod tidy` 判为多余。
- 所以现在的做法是：**没有依赖时没有 `go.sum` 是正确状态**；自动检查第 7 项会确认 `go mod tidy` 之后既没有改动 `go.mod`，也没有新生成 `go.sum`。以后经批准加入第三方组件时，`go.sum` 会自动出现，必须一起提交，检查第 7 项会强制这一点（生成了却没提交 → 不通过）。

## 改了哪些文件

全部是新增文件，没有改动 `docs/` 下其他文件和 `.gitignore`。

**项目骨架**
- `go.mod`（新增）
- `README.md`（新增，中文）
- `cmd/vps-hub/main.go`、`cmd/vps-hub/main_test.go`（新增）
- 29 个空包，每个只有一个 `doc.go`（新增），中文写明将来负责什么（内容取自 01 号第二节和 04 号对应需求）：
  - `internal/core/` 下：`config`、`store`、`secret`、`execx`、`safefile`、`guard`、`svc`、`jobs`、`clock`、`errs`、`events`、`host`
  - `internal/manifest`、`internal/fetch`、`internal/edge`、`internal/firewall`、`internal/auth`
  - `internal/modules/` 下：`appstore`、`sites`、`nodes`、`dae`、`traffic`、`backup`、`keepalive`、`drive`、`notify`、`settings`
  - `internal/api`、`internal/cli`

**检查工具（只在 GitHub 上运行，不会装到 VPS 上）**
- `tools/covercheck/main.go`、`main_test.go`：覆盖率门槛
- `tools/elfcheck/main.go`、`main_test.go`：静态链接检查（标准库 `debug/elf`）
- `tools/depcheck/main.go`、`main_test.go`，样例 `tools/depcheck/testdata/ok/**`（11 个文件）、`tools/depcheck/testdata/bad/**`（11 个文件）
- `tools/forbidscan/main.go`、`main_test.go`，样例 `tools/forbidscan/testdata/ok/**`（6 个文件）、`tools/forbidscan/testdata/bad/**`（5 个文件）
- `tools/secretscan/main.go`、`main_test.go`，样例 `tools/secretscan/testdata/fake_samples.txt`
- `tools/webscan/main.go`、`main_test.go`

**自动检查流程**
- `.github/workflows/ci.yml`（新增）

**交付单**
- `docs/deliveries/core-01.md`（本文件）

## 第三方动作和工具的版本、提交编号、核对来源

| 组件 | 版本 | 完整提交编号 / 指纹 | 核对来源 | 核对结果 |
|---|---|---|---|---|
| Go | go1.27.5（2026-12-08 发布，正式稳定版） | — | https://go.dev/doc/devel/release | ✅ 页面列出 go1.27.5，发布日期 2026-12-08 |
| actions/checkout | v7.0.1 | `3d3c42e5aac5ba805825da76410c181273ba90b1` | https://api.github.com/repos/actions/checkout/git/ref/tags/v7.0.1 （发布页 https://github.com/actions/checkout/releases ） | ✅ 返回的 object.type 是 `commit`，是提交编号本身，不需要再转一层 |
| actions/setup-go | v7.1.0 | `d8cbb8045d7f43706b9177cceb36c1f91a6644d5` | https://api.github.com/repos/actions/setup-go/git/ref/tags/v7.1.0 （发布页 https://github.com/actions/setup-go/releases ） | ✅ object.type 是 `commit`；另外查了这个提交里的 action.yml（https://api.github.com/repos/actions/setup-go/contents/action.yml?ref=d8cbb8045d7f43706b9177cceb36c1f91a6644d5 ），确认 `go-version`、`check-latest`、`cache` 三个参数都存在 |
| staticcheck | 模块版本 v0.8.2（= 发布版 2026.2.2） | 提交 `54455593555daf6bfcf3c480faaada7de3145357` | https://proxy.golang.org/honnef.co/go/tools/@v/v0.8.2.info | ✅ Origin.Hash 和 Ref `refs/tags/2026.2.2` 一致。“支持 Go 1.27”和“go.mod 要求 go 1.26.0”这两点用的是上一个智能体从 https://staticcheck.dev/changes/2026.2/ 核对的结论，我这次没有再打开这个页面 |
| shellcheck | v0.12.0（2026-12-03 发布，正式版，非预发布） | 压缩包 `shellcheck-v0.12.0.linux.x86_64.tar.xz` 的 SHA-256：`28827970d4166f58329182a0593f506ea54b40e34f18414ff43392baff9dc754`（大小 1446328 字节） | https://api.github.com/repos/koalaman/shellcheck/releases/tags/v0.12.0 的 assets[].digest | ✅ `prerelease: false`；指纹已写死在 ci.yml，下载后先用 `sha256sum -c` 核对再使用。提交 5e068a5 只有短编号，用的是上一个智能体的结论，我没有另外核对完整 40 位编号（工作流里用的是指纹，不依赖提交编号） |

运行环境：`runs-on: ubuntu-24.04`；全局 `GOTOOLCHAIN: local`（不允许 Go 自己下载其他版本）；setup-go 设置 `go-version: "1.27.5"`、`check-latest: false`、`cache: false`；checkout 设置 `persist-credentials: false`（不把令牌留在工作目录里）。

## 9 项检查分别怎么做

| # | 检查 | 做法 |
|---|---|---|
| 1 | 格式与静态检查 | `gofmt -l .` 必须无输出；`go vet ./...`；`go install honnef.co/go/tools/cmd/staticcheck@v0.8.2` 后运行 `staticcheck ./...` |
| 2 | 测试与覆盖率 | `go test -race -covermode=atomic -coverprofile=coverage.out ./...`；`tools/covercheck` 读取覆盖率文件：地基层（`internal/core/*`、`manifest`、`fetch`、`edge`、`firewall`、`auth`）80%，业务层（`internal/modules/*`）60%。只有 `doc.go`、没有可执行语句的包打印“［跳过］”说明；这种包在覆盖率文件里可能完全不出现，所以工具会自己解析 `internal/` 源码，**有代码却没出现在覆盖率文件里的包判为不通过**。`cmd`、`api`、`cli`、`tools` 只显示覆盖率，不判定 |
| 3 | 双架构编译 | `CGO_ENABLED=0 GOOS=linux GOARCH=amd64/arm64 go build -trimpath -buildvcs=false -ldflags "-X main.version=… -X main.buildTime=…"`；`tools/elfcheck` 确认两个程序都没有 PT_INTERP、没有 DT_NEEDED；试运行 amd64 版的 `version`，确认版本号写进去了；再用全新的编译缓存编译一次 amd64，逐字节比较，确认可复现（宪法第 32 条）。版本号用 `dev-提交编号前 12 位`，编译时间用提交时间（UTC），所以同一提交编译多少次都一样 |
| 4 | 依赖规则 | `tools/depcheck`：按 `cmd → api、cli → modules/* → edge、firewall、fetch、auth → manifest → core/*` 只能向下（可以跨层向下）；业务模块之间互不导入；core 内部子包之间暂时允许；公共设施层之间、api 和 cli 之间暂按禁止；不在目录树里的目录或项目包也算不通过。检查范围是 `internal/` 和 `cmd/` 下所有 `.go` 文件（含测试文件） |
| 5 | 禁用写法 | `tools/forbidscan`（`go/ast`，注释不会误报）：shell 程序名后面跟 `-c`/`-lc` 之类参数（函数参数或列表里），或同一个字符串里写了“shell 名 + -c”；`internal/core/execx` 以外导入 `os/exec`；允许名单（只有 `internal/core/safefile`）以外调用 `os.WriteFile`、`ioutil.WriteFile`；`internal/fetch` 以外使用 `http.Get`、`http.Head`、`http.Post`、`http.PostForm`、`http.DefaultClient`。能识别导入别名。豁免：`_test.go` 不查 shell 字符串、写文件、http（仍禁止导入 `os/exec`）；`tools/` 允许写文件；`testdata/` 整个跳过 |
| 6 | 秘密扫描 | `tools/secretscan`：扫描仓库里全部文本文件（跳过 `.git`、二进制文件、5MB 以上文件）。规则：私钥文件开头；GitHub、AWS、Slack、Google、Telegram、Stripe 常见令牌格式；名字带 password、secret、token、api_key 等的变量或字段被赋值为引号括起来的 8 位以上字符串。值以 `FAKE_SECRET_` 开头时放行，带 `FAKE_SECRET_` 的行里的令牌、私钥开头也放行；路径、模板、格式串、设置项键名、全是同一个字符的占位符不算。**只报告文件和行号，不打印疑似秘密本身**。工具和测试自己的样例都用拼接构造，不会扫到自己 |
| 7 | 依赖清单 | `go mod verify`；`go mod tidy` 后 `git diff --exit-code -- go.mod`；并确认没有新生成 `go.sum`（有 `go.sum` 时要求已提交且没有变化） |
| 8 | 安装脚本 | 下载 shellcheck v0.12.0 → 核对 SHA-256 → 检查 `deploy/*.sh`；目前没有脚本，打印“deploy/ 下还没有安装脚本（*.sh），本项检查跳过。” |
| 9 | 网页外部资源 | `tools/webscan`：`web/` 下 html、htm、css、js、mjs 文件里，引号、括号、等号后面紧跟 `http://`、`https://`、`//` 的地址都算外部引用（只放行 `http://www.w3.org/` 开头的 SVG 命名空间）；`web/` 还不存在或里面没有网页文件时跳过并打印说明 |

所有 Bash 步骤开头都是 `set -euo pipefail`；每一项的任务名和步骤名都是中文；失败时用 `::error::` 输出中文说明，扫描工具会写明“哪个文件第几行、什么问题、该怎么改”。

## 测试

- 新增测试 37 个：`cmd/vps-hub` 2 个、`tools/covercheck` 7 个、`tools/elfcheck` 6 个、`tools/depcheck` 6 个、`tools/forbidscan` 7 个、`tools/secretscan` 5 个、`tools/webscan` 4 个。每个对外功能都有“正常情况”和“出错情况”。
- 测试不联网、不执行系统命令、不需要 root，只用临时目录和假数据。`elfcheck` 的测试在内存里自己构造最小 ELF 文件（静态、带 PT_INTERP、带 DT_NEEDED 三种），不依赖外部程序。
- **我没有 Go 环境，没能亲自运行任何测试**，测试结果要等推送到 GitHub 后由自动检查给出。覆盖率：`internal/` 下的包目前都没有可执行语句，全部是“跳过”；`cmd` 和 `tools` 的覆盖率只显示不判定，预计都在 80% 以上（`main()` 函数本身不在测试范围内）。
- 我在本机用 Python 模拟检查过：所有文件都是 LF 换行、没有行尾空格、Go 文件只用制表符缩进、import 都已排序；用和 secretscan 一样的规则扫了整个仓库（包括 `docs/`），没有命中；`tools/` 和 `cmd/` 的非测试代码里没有“shell 名 + -c”的字符串。

### 没能亲自运行的部分：我预计会通过 / 我不确定

| 项目 | 判断 | 说明 |
|---|---|---|
| 全部代码能编译、`go vet` 通过 | 我预计会通过 | 逐个核对过导入是否都用到、变量是否都用到、格式串和参数是否对应 |
| `gofmt -l .` 无输出（含 testdata 里的 .go 文件） | 我预计会通过，但有小风险 | 手写时按 gofmt 规则处理了制表符缩进、import 排序、运算符空格（例如多参数调用里写 `a+b`、单独语句里写 `a + b`）、结构体字段对齐；文档注释里没有用列表和缩进。没有真的跑过 gofmt，如果第 1 项因为格式不通过，按它列出的文件运行一次 `gofmt -w` 即可，不影响逻辑 |
| `staticcheck ./...` 通过 | 我预计会通过 | 避开了常见报错写法（错误文字结尾标点、未使用的函数、可简化的布尔返回等）；staticcheck 2026.2.2 对 Go 1.27 的支持用的是上一个智能体的核对结论 |
| 第 2 项测试全部通过 | 我预计会通过 | 最不确定的是下一行 |
| `tools/elfcheck` 用手工构造 ELF 的 3 个测试 | 我不确定 | 构造方法按 `debug/elf` 的读取规则写的（文件头、程序头、`.dynstr`/`.dynamic`/`.shstrtab` 三个段），但没有实际跑过。如果这几个测试失败，说明构造的文件格式有细节不对，不影响第 3 项对真实程序的检查 |
| 第 2 项覆盖率步骤 | 我预计会通过 | 只有 doc.go 的包无论是否出现在覆盖率文件里都会被判为“跳过” |
| 第 3 项双架构编译和静态链接 | 我预计会通过 | `CGO_ENABLED=0` 的 Go 程序没有 PT_INTERP 和 DT_NEEDED |
| 第 3 项“编译两次结果一致” | 我预计会通过 | `-trimpath -buildvcs=false`、版本号和编译时间都来自提交本身；换了一个全新的编译缓存重新编译 |
| 第 4、5、6、9 项在本仓库上运行 | 我预计会通过 | 第 9 项会打印“web/ 目录还不存在…跳过” |
| 第 7 项 `go mod tidy` 不改 `go.mod` | 我预计会通过，有小风险 | 我认为 Go 1.27 的 tidy 不会改写 `go 1.27` 和 `toolchain go1.27.5` 这两行，但没有亲自验证 |
| 第 8 项 shellcheck 下载与指纹核对 | 我预计会通过，有小风险 | 指纹已核对；解压用 `--strip-components=1`，假设压缩包里只有一层 `shellcheck-v0.12.0/` 目录（历来如此，这次没有亲自打开压缩包确认） |

## GitHub 验证步骤

1. 按下面“建议的提交拆分”提交，然后一次性推送：`git push origin dev/core`。
2. 打开仓库的 **Actions** 页面，最上面会出现一条名为 **“自动检查”** 的运行记录，标题是最后一次提交的说明。点进去，左侧应看到 **9 个任务**：
   - `1 格式与静态检查（gofmt、go vet、staticcheck）` → 绿色 ✅。点开“确认 Go 版本是 go1.27.5”会看到“Go 版本正确。”；“深度静态检查”最后一行是“staticcheck 检查通过。”
   - `2 测试与覆盖率（地基层 80%、业务层 60%）` → 绿色 ✅。“检查覆盖率门槛”里，`internal/` 下 29 个包都显示“［跳过］…目前只有说明文件（doc.go）…”，`cmd/vps-hub` 和 `tools/*` 显示“［不设门槛］…覆盖率 xx%”，最后一行是“覆盖率检查通过。”
   - `3 双架构编译（amd64、arm64）与静态链接检查` → 绿色 ✅。能看到两个程序的 SHA-256 指纹、“…是静态链接程序…检查通过。”两行、amd64 程序打印的中文版本信息，以及“两次编译的程序完全一致（可复现）。”
   - `4 依赖规则（下层不调上层、业务模块互不调用）` → 绿色 ✅，“依赖规则检查通过…”
   - `5 禁用写法扫描（…）` → 绿色 ✅，“禁用写法扫描通过…”
   - `6 秘密扫描（密码、密钥、令牌、私钥）` → 绿色 ✅，“秘密扫描通过…”
   - `7 依赖清单（go mod verify、go mod tidy 不改动文件）` → 绿色 ✅，会看到“目前没有任何第三方依赖，go mod tidy 没有生成 go.sum，这是正确的…”
   - `8 安装脚本检查（shellcheck v0.12.0）` → 绿色 ✅，先看到指纹核对 `OK` 和 shellcheck 版本号，然后是“deploy/ 下还没有安装脚本（*.sh），本项检查跳过。”
   - `9 网页外部资源检查` → 绿色 ✅，“web/ 目录还不存在（网页界面还没开始写），本项检查跳过。”
3. 9 个都是绿色就是第一关通过。哪一个变红，点开它，看带红色 “Error” 标记的中文说明，把那一段复制给总指挥即可。

## 故意违规的自测方法

建议在一个临时分支上做，测完把分支删掉，`dev/core` 保持干净：

```bash
git checkout dev/core
git checkout -b dev/core-selftest
# ……按下面任选一项修改……
git commit -am "[core] 临时：故意违规自测（测完删除）"
git push origin dev/core-selftest
# 到 Actions 页面看对应的检查是否变红，看完后：
git checkout dev/core
git push origin --delete dev/core-selftest
git branch -D dev/core-selftest
```

一次只试一项，结果最清楚：

| 想测的检查 | 改哪个文件、改哪里 | 应该看到 |
|---|---|---|
| 第 5 项 禁用写法 | `internal/modules/sites/doc.go`：在最后一行 `package sites` 后面加一个空行，再加一行 `var _ = []string{"sh", "-c", "ls"}`（新加的这行是第 6 行） | 第 5 项变红：“发现禁用写法：internal/modules/sites/doc.go 第 6 行把 shell 程序和 -c 参数一起传了进去……” |
| 第 4 项 依赖规则 | `internal/core/config/doc.go`：在 `package config` 后面加一个空行，再加一行 `import _ "github.com/meijia115/2027vpshub/internal/manifest"`（第 6 行） | 第 4 项变红：“依赖规则不通过：internal/core/config/doc.go 第 6 行导入了 internal/manifest —— 下层不能调用上层……” |
| 第 6 项 秘密扫描 | `README.md`：在文件最后加一行，内容是英文单词 password，接着一个空格、一个等号、一个空格，再接用英文双引号括起来的 Abcd1234efgh（这份交付单里故意不把这一行原样写出来，否则交付单自己就会被秘密扫描拦下） | 第 6 项变红：“发现疑似秘密：README.md 第 N 行（给 password 赋了像秘密的字符串）”，日志里不会出现 Abcd1234efgh 本身 |
| 第 2 项 覆盖率 | `internal/core/clock/doc.go`：在 `package clock` 后面加一个空行，再加一行 `func Now() int { return 1 }` | 第 2 项变红：“［不通过］internal/core/clock：……”（有了代码却没有测试） |
| 第 1 项 格式 | `cmd/vps-hub/main.go`：把 `func main() {` 下面那一行开头的制表符换成 4 个空格 | 第 1 项在“检查代码格式（gofmt）”变红，并列出 `cmd/vps-hub/main.go` |
| 第 9 项 网页 | 新建 `web/index.html`，内容一行：`<script src="https://example.com/a.js"></script>` | 第 9 项变红：“发现外部资源引用：web/index.html 第 1 行引用了 https://example.com/a.js……” |
| 第 8 项 安装脚本 | 新建 `deploy/selftest.sh`，内容一行：`echo $1`（故意不写开头的 `#!/bin/bash`） | 第 8 项变红，shellcheck 列出 SC2148 等问题 |
| 第 7 项 依赖清单 | `go.mod`：在最后加一行 `require golang.org/x/text v0.3.0` | 第 7 项变红（`go mod verify` 或 `go mod tidy` 一步报出依赖清单不一致） |

测完删掉临时分支就行（上面的命令），不用手动改回文件。如果是直接在 `dev/core` 上试的：用 `git revert HEAD` 撤销那次提交，新建的 `web/`、`deploy/` 文件用 `git rm` 删除后再提交。

## 建议的提交拆分

在仓库根目录 `C:\Users\Administrator\Desktop\vpshub`，切到 `dev/core` 分支后按顺序执行（每次提交只做一件事）：

| # | 命令 | 提交说明 |
|---|---|---|
| 1 | `git add go.mod` | `[core] 新建 go.mod，固定 Go 1.27.5` |
| 2 | `git add cmd/` | `[core] 新建程序入口和 version 命令` |
| 3 | `git add internal/` | `[core] 按 01 号目录建好 internal 空包` |
| 4 | `git add tools/covercheck/ tools/elfcheck/` | `[core] 新增覆盖率门槛和静态链接检查工具` |
| 5 | `git add tools/depcheck/` | `[core] 新增依赖规则检查工具` |
| 6 | `git add tools/forbidscan/` | `[core] 新增禁用写法扫描工具` |
| 7 | `git add tools/secretscan/` | `[core] 新增秘密扫描工具` |
| 8 | `git add tools/webscan/` | `[core] 新增网页外部资源检查工具` |
| 9 | `git add .github/workflows/ci.yml` | `[core] 新增 GitHub 自动检查流程` |
| 10 | `git add README.md` | `[core] 新增中文 README` |
| 11 | `git add docs/deliveries/core-01.md` | `[core] 交付单 core-01` |

每一步的写法：`git add <路径>`，然后 `git commit -m "<提交说明>"`。全部提交完再执行一次 `git push origin dev/core`。一次性推送时 Actions 只会对最后一次提交运行一遍检查，这是正常的。

## 没做完 / 有疑问的地方

1. **go.sum 与宪法第 32 条**：没有第三方依赖时 Go 不会生成 `go.sum`，所以这次没有提交它（处理方式见上文）。请总指挥确认这样理解宪法第 32 条和 F1-40 是否可以。
2. **公共设施层之间能不能互相导入（重要）**：01 号第五节把 edge、firewall、fetch、auth 画在同一层，没写它们之间能否互相调用，所以 depcheck 暂按禁止。但 01 号第四节写着“edge 登记 80/443”到防火墙的端口登记，auth 要调用 `Notifier`。如果 edge 要直接导入 firewall，第 4 项就会不通过。需要总指挥决定：允许同层互相导入（但要避免循环）、规定方向（例如 edge 可以用 firewall），还是要求一律通过 `cmd` 启动时注入接口。改起来只需调整 `tools/depcheck/main.go` 的 `checkImport`。
3. **api 和 cli 之间能不能互相导入**：文档没写，暂按禁止。
4. **cmd 直接导入业务模块**：02 号第五节说业务模块“由程序入口统一注册”，所以我按“可以跨层向下”允许 cmd 直接导入 `modules/*`（以及任何下层）。如果本意是 cmd 只能导入 api、cli，请告知。
5. **六个登记接口和 `Notifier` 的公共类型放在哪个包**：02 号没写，这会影响依赖规则（例如是否放在 core），留到地基第 2 步前确认。
6. **api、cli、cmd 的覆盖率门槛**：03 号只规定了地基层和业务层。目前这三个目录（以及 tools）只显示覆盖率、不判定。是否给门面层也定门槛？
7. **每个模块目录的 README.md**：03 号第八节要求每个模块目录放中文 README.md，但本次开工包要求每个包只放一个 doc.go，所以这次没有加，模块说明暂时写在 doc.go 里。
8. **直接写文件的允许名单只有 `internal/core/safefile`**：以后 `secret` 生成 master.key、`backup` 写大文件等，是否都要经过 safefile？如果要放宽，需要改名单。另外，扫描器目前只查 `os.WriteFile` / `ioutil.WriteFile`，不查 `os.Create`、`os.OpenFile`（这两个也常用于正常的流式写入，一律禁止会误报），这是有意留下的空隙。
9. **禁用写法扫描的局限**：基于代码里写死的字符串识别，用变量拼出来的 shell 名、点导入（`import . "net/http"`）、通过其他包间接执行命令都识别不了，靠总指挥审查补充。我把开工包里的“`http.Get` 下载软件”理解为“`fetch` 以外禁止使用没有超时的默认 HTTP 客户端（`http.Get`、`Head`、`Post`、`PostForm`、`DefaultClient`）”。
10. **秘密扫描的局限**：只识别引号括起来的值，`.env` 里那种 `PASSWORD=xxx` 不带引号的写法认不出来（为了避免把 Go 代码里的 `token = f(x)` 误报）；带 `FAKE_SECRET_` 的一整行会放行令牌和私钥开头的规则。
11. **网页检查比较严格**：`<a href="https://…">` 这种指向外部网站的普通链接也会被判为不通过（开工包写的是“不得出现 `http://`、`https://`、`//` 开头的外部资源引用”）。以后如果需要放外部帮助链接，需要另定放行规则。
12. **shellcheck 是从官方 GitHub 发布页下载的**：宪法第 9 条“只从自己的仓库安装”管的是装到 VPS 上的 13 样软件，我理解不包括 GitHub 自动检查用的工具，所以这里用官方发布页加写死指纹的方式。staticcheck 通过 Go 官方模块代理安装，由 Go 自带的校验和数据库核对。请确认这样可以。
13. **自动检查里的版本号**：现在写入的是 `dev-提交编号前 12 位`，`manifestVersion` 保持默认“未打包”。正式发布版本号的规则归 J（发布流程）负责。
14. **验收 T-14（没有自动升级、检查官方更新的代码）**：05 号把它划给 J 的自动检查，这次没有做。
15. **两次推送都会跑检查**：同一仓库里开拉取请求时，“推送”和“拉取请求”两个触发条件会让同一份代码跑两遍检查，结果相同，只是多占一点时间。这符合开工包“推送到任意分支 + 拉取请求”的要求，没有去掉。
