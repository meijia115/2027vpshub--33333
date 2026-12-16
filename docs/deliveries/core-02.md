# 交付单：core 第 2 次（F1-02 core 基础工具上半部分）

- 日期：2026-12-16
- 分支：`dev/core`（在提交 950f865 之上开发）
- 开工包：`docs/开工包/F1-02-core基础工具（上）.md`
- 依据的文档版本：宪法 v1.1、01 v1.2、02 v1.1、03 v1.2、04 索引 v1.2、04-F1 v1.2、05 v1.1、06 v1.2
- 写代码时没有 Go 环境、没有运行 git：**没有亲自编译和运行任何测试**，结果以推送后 GitHub 自动检查为准（见下面“我预计会通过 / 我不确定”）。

## 完成了哪些需求条目

- 04-F1 第 F1-01 条：`internal/core/config` 集中定义 01 号第三节全部路径（`Paths`、`Default()`、`ForRoot(临时目录)`）、设置项键名（`settings.timezone`）及校验、默认时区、允许执行的程序登记表（`systemctl`、`journalctl`）。
- 04-F1 第 F1-11 条：`internal/core/errs` 统一错误结构（`Code`、`What`、`Fix`、`Detail`，另加 `Err`）、编号格式校验、日志文字打码、给网页的转换永不带 Detail、支持 `errors.Is` / `errors.As`、常用错误编号表 31 个（含 02 号第二节示例 4 个）。
- 04-F1 第 F1-10 条：`internal/core/clock` 存 UTC、按面板时区显示和定时（默认 Asia/Shanghai），打包 `time/tzdata`，时区无效退回北京时间并返回 `clock.invalid_timezone`，`NextDaily` 给下一次的 jobs 用。
- 04-F1 第 F1-03、F1-04 条：`internal/core/secret` master.key（32 字节、0600、只在不存在时创建、读不出或长度不对报 `secret.key_invalid` 绝不覆盖）、AES-256-GCM 加密（`v1:` 前缀）、Argon2id 密码保存与验证（19456 KiB / t=2 / p=1 / 盐 16 / 结果 32，常量时间比较，能解析旧参数）、同时最多 2 个密码计算其余排队且响应 ctx 取消、安全随机数、秘密打码登记表。
- 04-F1 第 F1-05 条：`internal/core/execx` 只接受程序名 + 参数列表、绝对路径或登记短名、默认超时 60 秒（只能缩短）、超时杀掉整个进程组、输出打码、输出各 1 MB 上限、干净的环境变量、`Runner` 接口和 `Fake` 假执行器。
- 04-F1 第 F1-06 条：`internal/core/safefile` 宪法第 15 条完整步骤、失败自动换回、换回失败返回 `safefile.rollback_failed`；另提供 `WriteAtomic`、`CreateAtomic`。
- 04-F1 第 F1-02 条：`internal/core/store` SQLite（WAL、`busy_timeout=5000`、外键、单写连接 + 只读读连接池）、按模块执行升级脚本并记录指纹、5 张公共表、普通/加密设置项读写、`Encrypt` / `Decrypt`、数据库及 -wal、-shm 文件 0600。
- 宪法测试 **T-09**：safefile 检查失败、替换失败、重载失败、重载后检查失败全部有测试，事后文件内容和权限都与改动前一致（另有备份失败、换回失败、新文件失败删掉、调用方取消后仍换回的测试）。
- 宪法测试 **T-08**（本次范围）：errs（`errs/redact_integration_test.go`、`errs_test.go`）、execx（标准输出、错误输出、错误文字）、store（数据库文件、-wal 文件、各种报错）里都看不到假秘密。

## 改了哪些文件

全部在白名单内。`tools/`、`.github/`、`cmd/`、根 `README.md`、`docs/` 其他文件、guard / svc / jobs / events / host 的 doc.go 都没有动。

**依赖清单**
- `go.mod`（修改：加入两个直接依赖、9 个间接依赖；`go 1.27`、`toolchain go1.27.5` 两行不变）
- `go.sum`（新增，22 行）

**internal/core/config**
- `doc.go`（修改：更新包说明）
- `paths.go`（新增）、`settings.go`（新增）、`programs.go`（新增）
- `config_test.go`（新增）、`README.md`（新增）

**internal/core/errs**
- `doc.go`（修改）
- `errs.go`（新增）、`codes.go`（新增）
- `errs_test.go`（新增）、`redact_integration_test.go`（新增，外部测试包，T-08）、`README.md`（新增，含中文编号表）

**internal/core/clock**
- `doc.go`（修改）
- `clock.go`（新增）
- `clock_test.go`（新增）、`README.md`（新增）

**internal/core/secret**
- `doc.go`（修改）
- `redact.go`、`key.go`、`password.go`、`random.go`（新增）
- `secret_test.go`（新增）、`README.md`（新增）

**internal/core/execx**
- `doc.go`（修改）
- `execx.go`、`limit.go`、`fake.go`（新增）
- `proc_unix.go`（新增，`//go:build linux || darwin`：进程组）、`proc_other.go`（新增，`//go:build !linux && !darwin`：只为让 Windows 开发机能编译）
- `execx_test.go`（新增）、`README.md`（新增）

**internal/core/safefile**
- `doc.go`（修改）
- `apply.go`、`write.go`（新增）
- `safefile_test.go`（新增）、`README.md`（新增）

**internal/core/store**
- `doc.go`（修改）
- `store.go`、`migrate.go`、`settings.go`（新增）
- `migrations/001_core_tables.sql`（新增，用 `embed` 打包）
- `store_test.go`（新增）、`README.md`（新增）

**交付单**
- `docs/deliveries/core-02.md`（本文件）

所有新写的文件都是 LF 换行、UTF-8、文件以换行结尾；Go 文件只用制表符缩进。写完后在本机用 Python 做了自查：没有 CRLF、没有行尾空格、没有空格缩进、括号配对、结构体字段 / 常量 / 尾注释 / 键值的对齐列一致（按字符数计算，和 gofmt 的算法一致）；用和 secretscan 相同的规则扫了整个仓库，零命中；用和 forbidscan 相同的规则扫了 7 个包，零命中。

## 第三方模块：版本、来源、选择理由

### 直接依赖

| 模块 | 版本 | 用途 | 来源 |
|---|---|---|---|
| `modernc.org/sqlite` | v1.64.0（2026-12-01 发布，内含 SQLite 3.54.1） | SQLite 驱动 | https://proxy.golang.org/modernc.org/sqlite/@v/v1.64.0.mod ；https://pkg.go.dev/modernc.org/sqlite@v1.64.0 ；源码 https://gitlab.com/cznic/sqlite （标签 v1.64.0，提交 6a88625bbbb68b6e93f486ee2a6b04e00126e683） |
| `golang.org/x/crypto` | v0.62.0（2026-12-15 发布） | 只用 `argon2`（Argon2id 密码保存） | https://proxy.golang.org/golang.org/x/crypto/@v/v0.62.0.mod （提交 e3d827ec689428c63f8691979ac3058a4b1a4cb9） |

**SQLite 驱动的选择理由（重点）**

- 候选有两个纯 Go 驱动：`modernc.org/sqlite`（把 SQLite 的 C 源码转写成 Go）和 `github.com/ncruces/go-sqlite3`（把 SQLite 编译成 WebAssembly 再用 wazero 运行）。
- 选 `modernc.org/sqlite`：
  1. **稳定正式版**：v1 系列（v1.64.0），符合宪法第 6 条“只用稳定版”；ncruces 目前最新是 v0.39.0，还没有 1.0 正式版，所以不选。
  2. **成熟**：Go 生态里使用最广的纯 Go SQLite 驱动，持续跟进 SQLite 官方版本（本版本内含 3.54.1）。
  3. **CGO_ENABLED=0 支持 linux/amd64 和 linux/arm64**：官方文档“Supported platforms”表里两种都在。
  4. **Go 版本要求**：它的 go.mod 要求 `go 1.26.0`，不高于 1.27；它依赖的 libc 也是 `go 1.26.0`，其余间接依赖都更低。
  5. **连接参数**：官方文档写明支持 `_pragma=...`（每个新连接执行）和 `_txlock=immediate`，正好满足 WAL、`busy_timeout=5000`、单写连接的要求。
- 代价：间接依赖比较多（9 个间接模块，见下表），其中 libc 必须和 sqlite 的 go.mod 里写的版本完全一致（官方文档“Fragile modernc.org/libc dependency”一节），所以 libc 固定为 v1.80.1。以后升级 sqlite 时必须同时按它的 go.mod 升级 libc。

### 间接依赖（全部来自上面两个模块的 go.mod）

| 模块 | 版本 | 谁需要它 | .mod 来源 |
|---|---|---|---|
| `modernc.org/libc` | v1.80.1 | sqlite | https://proxy.golang.org/modernc.org/libc/@v/v1.80.1.mod |
| `modernc.org/mathutil` | v1.7.1 | sqlite、libc | https://proxy.golang.org/modernc.org/mathutil/@v/v1.7.1.mod |
| `modernc.org/memory` | v1.12.1 | libc | https://proxy.golang.org/modernc.org/memory/@v/v1.12.1.mod |
| `golang.org/x/sys` | v0.51.0 | x/crypto（要求 v0.51.0）、sqlite（要求 v0.49.0），取较高的 | https://proxy.golang.org/golang.org/x/sys/@v/v0.51.0.mod |
| `github.com/dustin/go-humanize` | v1.1.0 | libc | https://proxy.golang.org/github.com/dustin/go-humanize/@v/v1.1.0.mod |
| `github.com/google/uuid` | v1.6.0 | libc | https://proxy.golang.org/github.com/google/uuid/@v/v1.6.0.mod |
| `github.com/mattn/go-isatty` | v0.0.24 | libc（非 Linux 平台的文件） | https://proxy.golang.org/github.com/mattn/go-isatty/@v/v0.0.24.mod |
| `github.com/ncruces/go-strftime` | v1.1.0 | libc（非 Linux 平台的文件） | https://proxy.golang.org/github.com/ncruces/go-strftime/@v/v1.1.0.mod |
| `github.com/remyoudompheng/bigfft` | v0.0.0-20230129092748-24d4a6f8daec | mathutil | https://proxy.golang.org/github.com/remyoudompheng/bigfft/@v/v0.0.0-20230129092748-24d4a6f8daec.mod |

各模块 go.mod 里的 `go` 版本：sqlite 1.26.0、libc 1.26.0、x/crypto 1.26.0、x/sys 1.26.0、strftime 1.24、memory 1.23.0、mathutil 1.21、humanize 1.21、isatty 1.20、bigfft 1.12、uuid 没写——全部不高于 1.27。

### go.sum 指纹来源

22 行全部原样抄自官方校验库 `https://sum.golang.org/lookup/<模块>@<版本>` 的返回值（每个模块两行：代码指纹 `h1:` 和 go.mod 指纹 `/go.mod h1:`），没有自己计算或编写。抄完后用脚本把 go.sum 每一行和保存下来的官方返回逐字比对过，22 行全部一致，并且已按 Go 的顺序排好。

| 模块 | 查询地址 |
|---|---|
| github.com/dustin/go-humanize v1.1.0 | https://sum.golang.org/lookup/github.com/dustin/go-humanize@v1.1.0 |
| github.com/google/uuid v1.6.0 | https://sum.golang.org/lookup/github.com/google/uuid@v1.6.0 |
| github.com/mattn/go-isatty v0.0.24 | https://sum.golang.org/lookup/github.com/mattn/go-isatty@v0.0.24 |
| github.com/ncruces/go-strftime v1.1.0 | https://sum.golang.org/lookup/github.com/ncruces/go-strftime@v1.1.0 |
| github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec | https://sum.golang.org/lookup/github.com/remyoudompheng/bigfft@v0.0.0-20230129092748-24d4a6f8daec |
| golang.org/x/crypto v0.62.0 | https://sum.golang.org/lookup/golang.org/x/crypto@v0.62.0 |
| golang.org/x/sys v0.51.0 | https://sum.golang.org/lookup/golang.org/x/sys@v0.51.0 |
| modernc.org/libc v1.80.1 | https://sum.golang.org/lookup/modernc.org/libc@v1.80.1 |
| modernc.org/mathutil v1.7.1 | https://sum.golang.org/lookup/modernc.org/mathutil@v1.7.1 |
| modernc.org/memory v1.12.1 | https://sum.golang.org/lookup/modernc.org/memory@v1.12.1 |
| modernc.org/sqlite v1.64.0 | https://sum.golang.org/lookup/modernc.org/sqlite@v1.64.0 |

go.mod 和 go.sum 的写法依据 Go 1.17 以后的“模块图裁剪”规则：go.mod 里列出所有提供了被用到的包的模块（直接用到的普通 require，其余 `// indirect`）；go.sum 只需要这些模块的代码指纹和 go.mod 指纹。x/crypto 的 go.mod 里还提到 x/net、x/term，sqlite 和 libc 的 go.mod 里还提到 pprof、fileutil、cc、ccgo 等，它们只在那些模块自己的测试或代码生成器里用到，本项目用不到它们的包，按规则不进 go.mod，也不需要 go.sum 指纹。**这一点是按规则推出来的，没有用 `go mod tidy` 实际验证**，见下面“我不确定”。

## 各包对外函数清单

**config**
- `Paths`：全部路径的结构体（01 号第三节逐项）。
- `Default()`：真实机器上的路径。
- `ForRoot(root)`：同样结构、全部放在 root 下的路径（测试用）。
- `(Paths).AppDir(软件名, 版本号)`：软件某版本的程序目录，名字不安全时报 `config.invalid_path`。
- `(Paths).CertDir(域名)`：证书目录。
- `(Paths).SiteDir(域名)`：网站目录。
- `DefaultTimezone`：`Asia/Shanghai`。
- `SettingTimezone`：`settings.timezone`。
- `ValidateSettingKey(键名)`：校验“模块名.设置名”。
- `Programs()`：允许执行的程序登记表副本。
- `ProgramPath(短名)`：查短名对应的绝对路径。
- `ProgramNames()`：已登记的短名列表。

**errs**
- `Error`：统一错误结构（Code、What、Fix、Detail、Err）。
- `New(编号, 出了什么事, 你该怎么做)`：生成统一错误，说明为空时用编号表默认说明。
- `Wrap(底层错误, 编号, 出了什么事, 你该怎么做)`：包装底层错误。
- `(*Error).WithDetail(细节)`：返回带技术细节的副本。
- `(*Error).WithErr(底层错误)`：返回包装了底层错误的副本。
- `(*Error).Error()`：给日志看的文字（已打码）。
- `(*Error).Unwrap()`、`(*Error).Is(目标)`：支持 errors.Is / errors.As，按编号判断。
- `Public`、`ToPublic(错误)`：给网页用的错误，永不带 Detail。
- `CodeOf(错误)`：取编号。
- `Is(错误, 编号)`：判断错误链里有没有这个编号。
- `ValidCode(编号)`：校验编号格式。
- `Entry`、`Lookup(编号)`、`Codes()`：查编号表。
- `SetRedactor(函数)`：登记打码函数（secret 包调用）。
- 31 个编号常量（`CoreInvalidArgument` 等，完整中文表见 `internal/core/errs/README.md`）。

**clock**
- `Now()`：当前 UTC 时间。
- `ZoneFunc`：取面板时区的函数类型。
- `New(取时区函数)`：创建时钟。
- `(*Clock).WithNow(函数)`：固定“现在”的副本（测试用）。
- `(*Clock).Now()`：当前 UTC 时间。
- `(*Clock).Location()`：面板时区，无效时退回默认并报错。
- `(*Clock).Format(时间)`：按面板时区显示。
- `(*Clock).NextDaily(之后, 时, 分)`：按面板时区算下一个每天定时时刻（UTC）。
- `LoadLocation(名称)`：取时区，无效时退回默认并报错。
- `FormatUTC(时间)`、`ParseUTC(文字)`：数据库用的 RFC 3339 UTC 文字。
- `DisplayLayout`：显示格式。

**secret**
- `LoadOrCreate(路径, 创建函数)`：读取或首次生成 master.key，坏了绝不覆盖。
- `CreateFunc`：只在不存在时创建文件的函数类型。
- `NewKey(32 字节)`：生成加密钥匙。
- `Key`、`(*Key).Encrypt(明文)`、`(*Key).Decrypt(密文)`：加密解密。
- `KeySize`、`KeyPerm`：32、0600。
- `HashPassword(ctx, 密码)`：Argon2id 保存密码。
- `VerifyPassword(ctx, 保存的字符串, 密码)`：验证密码。
- `ArgonMemory`、`ArgonTime`、`ArgonThreads`、`ArgonSaltLen`、`ArgonKeyLen`：参数。
- `MaxConcurrentHash`：同时最多 2 个。
- `RandomBytes(n)`、`RandomHex(n)`：安全随机字节和十六进制。
- `RandomID()`：32 位随机十六进制标识。
- `RandomPassword(长度)`：随机密码（默认 16 位，无 0/O/1/l/I）。
- `RandomPathSegment()`：16 位随机路径段。
- `DefaultPasswordLength`：16。
- `RegisterRedact(值)`：登记秘密（少于 6 个字符不登记）。
- `Redact(文字)`：把已登记的秘密换成 `******`。
- `Mask`、`MinRedactLen`：`******`、6。

**execx**
- `Run(ctx, 程序名, 参数...)`：用默认设置执行命令。
- `Runner`：执行命令的接口。
- `Options`：超时、额外环境变量、工作目录、输出上限、短名登记表。
- `New(设置)`、`(*Executor).Run(...)`：按设置执行。
- `Result`：标准输出、错误输出、退出码、是否截断。
- `Fake`：假执行器；`Set`、`SetFunc`、`Run`、`Calls`、`Reset`。
- `Call`、`HandlerFunc`：调用记录、处理函数类型。
- `DefaultTimeout`、`DefaultMaxOutput`：60 秒、1 MB。

**safefile**
- `Spec`：路径、内容、权限、检查命令、要重载的服务、重载后检查。
- `Reloader`：重载服务的接口（下一次由 svc 实现）。
- `Applier`、`New(执行器, 重载器)`：改配置文件的执行者。
- `(*Applier).Apply(ctx, Spec)`：按宪法第 15 条改配置文件，失败自动换回。
- `WriteAtomic(路径, 内容, 权限)`：临时文件 + Sync + 改名。
- `CreateAtomic(路径, 内容, 权限)`：只在不存在时创建，绝不覆盖。
- `FilePlaceholder`、`BackupSuffix`、`DefaultPerm`：`{file}`、`.vpshub.bak`、0644。

**store**
- `Open(ctx, config.Paths)`：打开面板数据库（含 master.key、5 张公共表）。
- `OpenWithKey(ctx, 数据库路径, 钥匙)`：用已有钥匙打开指定数据库。
- `(*DB).Close()`、`(*DB).Path()`：关闭、路径。
- `(*DB).Exec(...)`：写操作。
- `(*DB).Query(...)`、`(*DB).QueryRow(...)`：读操作。
- `(*DB).Tx(ctx, 函数)`：写事务。
- `(*DB).Migrate(ctx, 模块名, 脚本)`：执行模块升级脚本。
- `(*DB).GetSetting`、`SetSetting`、`DeleteSetting`：普通设置项。
- `(*DB).SetSecretSetting`、`GetSecretSetting`、`HasSecretSetting`：加密设置项。
- `(*DB).Encrypt`、`(*DB).Decrypt`：加密字段读写。
- `(*DB).TimezoneSource()`：给 clock 用的取时区函数。
- `FilePerm`、`BusyTimeoutMillis`：0600、5000。

## 测试

- 新增测试函数 113 个：config 8、errs 13、clock 10、secret 22、execx 19（其中 1 个是“扮演子进程”的辅助函数）、safefile 23、store 18。每个对外函数都有正常情况和出错情况。
- 测试不联网、不需要 root、不执行任何真实系统程序（execx 用“测试程序调用自己”，其他包用 `execx.Fake`）、不碰系统目录（全部用 `t.TempDir()` 和 `config.ForRoot`）；store 的测试用临时目录里的真 SQLite 文件。
- 假秘密一律以 `FAKE_SECRET_` 开头。
- Windows 上会跳过 Unix 文件权限的断言和软链接测试（建不了软链接时跳过）。

### 没能亲自运行的部分：我预计会通过 / 我不确定

| 项目 | 判断 | 说明 |
|---|---|---|
| 全部代码能编译、`go vet` 通过 | 我预计会通过 | 逐个核对过导入是否都用到、变量是否都用到、格式串和参数是否对应、接口是否实现（测试里有编译期断言 `var _ Runner = ...`） |
| `gofmt -l .` 无输出 | 我预计会通过，有小风险 | 手工按 gofmt 规则处理了：制表符缩进、import 分组内排序、结构体字段 / 常量 / 键值 / 尾注释对齐（中文字符按 1 个字符计）、二元运算符空格（单参数调用和赋值里 `a + b`，多参数调用和下标里 `a+b`）。如果第 1 项因为格式变红，按它列出的文件运行一次 `gofmt -w` 即可，不影响逻辑 |
| `staticcheck` v0.8.2 通过 | 我预计会通过 | 错误文字没有大写开头和结尾标点；没有未使用的函数；忽略的错误都写了中文注释 |
| 第 2 项全部测试通过 | 我预计会通过，个别不确定 | 最不确定的是下面几行 |
| store：一次 Exec 执行整个升级脚本里的多条语句 | 我不确定（把握较大） | 依据是 modernc.org/sqlite 的 Exec 会逐条准备并执行语句（一直如此）；如果它只执行第一条，store 的大部分测试会失败，修改方法是把脚本按分号拆开逐条执行 |
| store：`-race` 下 modernc 的运行时间 | 我预计会通过 | 转写的 C 代码在数据竞争检测下比平时慢很多，store 测试预计几十秒，在 20 分钟时限内 |
| store：-wal、-shm 文件权限 0600 | 我预计会通过 | SQLite 创建 -wal、-shm 时沿用数据库文件的权限，数据库文件是先用 0600 创建的；打开后还会再 chmod 一次 |
| execx：“测试程序调用自己”在 `-race`、`-coverprofile` 下 | 我预计会通过 | 这是 Go 标准库自己也在用的写法；子进程不带覆盖率参数，不会写覆盖率文件 |
| execx：超时 300 毫秒后整个进程组被杀、Run 很快返回 | 我预计会通过 | 用了 `Setpgid` + `cmd.Cancel` 杀进程组，另设 `WaitDelay` 3 秒兜底 |
| secret：同时最多 2 个的测试 | 我预计会通过 | 用假的计算函数记录同时在算的峰值，8 个并发请求，峰值应为 2 |
| 第 3 项双架构编译和可复现 | 我预计会通过 | 两个依赖都是纯 Go，`CGO_ENABLED=0` 可以编译；cmd 目前没有导入这些包，程序本身不变 |
| 第 4、5、6、9 项 | 我预计会通过 | 本机按相同规则模拟扫描过，零命中；core 内部导入方向为 config、errs → clock → secret → execx → safefile → store，没有循环 |
| **第 7 项 go.sum / go.mod 和 tidy 一致** | **我不确定** | 指纹全部来自官方校验库，不会错；不确定的是“需要哪些行”：一是 isatty、strftime 只在 libc 的非 Linux 文件里用到，我按 tidy 会考虑所有平台的规则把它们列为间接依赖；二是 go.sum 只放了 go.mod 里列出的模块，没有放 x/net、x/term、pprof 等“只在依赖的依赖里出现”的模块的 go.mod 指纹。如果这一项变红，CI 会打印 `go mod tidy` 改了哪些行，照着改一轮即可（开工包已说明这是预期之内） |
| 第 8 项 | 我预计会通过 | 没有动 deploy/，仍然跳过 |

## GitHub 验证步骤

1. 按下面“建议的提交拆分”提交，然后一次性推送：`git push origin dev/core`。
2. 打开仓库的 **Actions** 页面，点最上面那条名为 **“自动检查”** 的运行记录，左侧应看到 9 个任务：
   - `1 格式与静态检查（gofmt、go vet、staticcheck）` → 绿色 ✅，最后一行“staticcheck 检查通过。”
   - `2 测试与覆盖率（地基层 80%、业务层 60%）` → 绿色 ✅。“检查覆盖率门槛”里这 7 个包显示“［达标］”，预计覆盖率：
     | 包 | 预计覆盖率 |
     |---|---|
     | internal/core/config | 约 95% |
     | internal/core/errs | 约 95% |
     | internal/core/clock | 约 95% |
     | internal/core/secret | 约 90% |
     | internal/core/execx | 约 88% |
     | internal/core/safefile | 约 85% |
     | internal/core/store | 约 82% |
     其余 guard、svc、jobs、events、host 和 internal/ 下其他包仍显示“［跳过］”；最后一行“覆盖率检查通过。”
   - `3 双架构编译（amd64、arm64）与静态链接检查` → 绿色 ✅，和上次一样能看到两个指纹、静态链接检查通过、两次编译一致。
   - `4 依赖规则` → 绿色 ✅。
   - `5 禁用写法扫描` → 绿色 ✅。
   - `6 秘密扫描` → 绿色 ✅。
   - `7 依赖清单（go mod verify、go mod tidy 不改动文件）` → 预计绿色 ✅，会看到“go.sum 已提交，并且和 go.mod 一致。”；**这一项有可能变红**（原因见上表），变红时把它打印的 diff 复制给总指挥。
   - `8 安装脚本检查` → 绿色 ✅（仍然跳过）。
   - `9 网页外部资源检查` → 绿色 ✅（仍然跳过）。
3. 哪一项变红，点开它，把带红色 Error 标记的中文说明和上面几十行输出复制给总指挥。

## 故意违规的自测方法

在临时分支上做，测完删掉（命令同 core-01：`git checkout -b dev/core-selftest` → 修改 → `git commit -am "[core] 临时：故意违规自测（测完删除）"` → `git push origin dev/core-selftest` → 看 Actions → `git checkout dev/core` → `git push origin --delete dev/core-selftest` → `git branch -D dev/core-selftest`）。一次只试一项：

| 想测的检查 | 改哪个文件、改哪里 | 应该看到 |
|---|---|---|
| 第 2 项（T-09 换回旧文件） | `internal/core/safefile/apply.go` 的 `rollback` 函数里，把 `rbErr = WriteAtomic(spec.Path, old, oldPerm)` 改成 `rbErr = nil` | 第 2 项变红：`TestApplyReloadFailedRollsBack`、`TestApplyVerifyFailedRollsBack` 等失败，提示“内容应为 "old"，实际 "new"” |
| 第 2 项（master.key 绝不覆盖） | `internal/core/secret/key.go` 的 `keyFromFile` 里，把 `if len(raw) != KeySize {` 改成 `if false {` | 第 2 项变红：`TestLoadOrCreateNeverOverwritesBadKey` 失败 |
| 第 2 项（覆盖率） | `internal/core/clock/clock.go` 末尾加一个没有测试的函数，例如十几行各种分支的函数 | 第 2 项在“检查覆盖率门槛”变红：“［不通过］internal/core/clock：覆盖率 xx%，低于地基层门槛 80%” |
| 第 5 项（os/exec） | `internal/core/store/store.go` 的 import 里加一行 `_ "os/exec"` | 第 5 项变红：“直接导入了 os/exec……” |
| 第 5 项（直接写文件） | `internal/core/store/store.go` 的 `fixPermissions` 开头加一行 `_ = os.WriteFile(db.path+".x", nil, 0o600)` | 第 5 项变红：“直接调用了 WriteFile 写文件……” |
| 第 4 项（依赖方向） | `internal/core/errs/errs.go` 的 import 里加一行 `_ "github.com/meijia115/2027vpshub/internal/manifest"` | 第 4 项变红：“下层不能调用上层……” |
| 第 7 项（依赖清单） | 删掉 `go.sum` 里 `modernc.org/sqlite v1.64.0 h1:` 开头的那一行 | 第 7 项变红（`go mod verify` 或 tidy 后 go.sum 有变化）；第 1、2、3 项也会因为缺指纹而报 “missing go.sum entry” |
| 第 1 项（格式） | `internal/core/config/programs.go` 里 `"systemctl":  "/usr/bin/systemctl",` 中间的两个空格改成一个 | 第 1 项在“检查代码格式（gofmt）”变红并列出这个文件 |

## 建议的提交拆分

在仓库根目录 `C:\Users\Administrator\Desktop\vpshub`、`dev/core` 分支上按顺序执行（每步 `git add <路径>` 后 `git commit -m "<说明>"`），全部提交完再 `git push origin dev/core`。一次性推送时 Actions 只检查最后一次提交；中间某一次提交单独看可能编译不了（例如依赖清单先进来时代码还没用到它），这是正常的。

| # | 命令 | 提交说明 |
|---|---|---|
| 1 | `git add go.mod go.sum` | `[core] 加入 SQLite 驱动和 x/crypto 依赖清单` |
| 2 | `git add internal/core/errs/` | `[core] 新增统一错误与错误编号表` |
| 3 | `git add internal/core/config/` | `[core] 新增路径、设置项键名和程序登记表` |
| 4 | `git add internal/core/clock/` | `[core] 新增时区与时间工具` |
| 5 | `git add internal/core/secret/` | `[core] 新增 master.key、加密、密码保存和秘密打码` |
| 6 | `git add internal/core/execx/` | `[core] 新增系统命令执行与假执行器` |
| 7 | `git add internal/core/safefile/` | `[core] 新增配置文件安全替换与自动换回` |
| 8 | `git add internal/core/store/` | `[core] 新增 SQLite 数据库、升级脚本和设置项` |
| 9 | `git add docs/deliveries/core-02.md` | `[core] 交付单 core-02` |

提交前可以先 `git status` 看一眼：除了上面这些路径，不应该有其他文件被改动（Windows 上已有文件如果只是显示换行符变化，不要提交它们）。

## 没做完 / 有疑问的地方

1. **errs 和 secret 互相需要（已按方向解决，请确认）**：开工包要求 errs 的 Detail 用 `secret.Redact` 打码，同时 secret 要导入 errs。errs 直接导入 secret 会形成循环。做法：errs 提供 `SetRedactor`，secret 在自己的 `init` 里把 `Redact` 登记给 errs。导入方向仍是 secret → errs；只要程序里用到了 secret（登记秘密必然用到），errs 的输出就一定会打码。
2. **secret 不能直接调用 safefile（已用“传函数”解决，请确认）**：开工包要求 secret 写 master.key 时用 safefile 的原子写入，但 safefile 导入 execx、execx 导入 secret，secret 再导入 safefile 就形成循环。做法：`secret.LoadOrCreate(路径, 创建函数)` 的创建函数由调用方传入，`store.Open` 传的是 `safefile.CreateAtomic`。
3. **新增了 `safefile.CreateAtomic`**：开工包只点名了 `WriteAtomic`，但 `WriteAtomic` 是“改名替换”，目标已存在时会覆盖，做不到“只在不存在时创建”。所以另加了 `CreateAtomic`（临时文件 + 硬链接，目标已存在时一定失败），master.key 和数据库空文件都用它创建。forbidscan 的写文件名单没有改。
4. **execx 超时只能缩短**：按开工包“默认 60 秒，可由调用方缩短”实现，超过 60 秒的设置一律按 60 秒。以后安装软件、申请证书等可能超过 60 秒的命令需要另定规则（例如单独的长超时选项），请总指挥决定。
5. **execx 退出码不是 0 一律算错误**：返回 `execx.failed`，同时 Result 里带着退出码和输出。有些程序用非 0 退出码表示正常状态（例如查询服务是否运行），调用方需要自己判断编号和退出码；下一次写 svc 时要注意。
6. **01 号第三节没写具体名字的路径没有定义**：“面板证书”“备份临时文件”只说在 `/etc/vps-hub/` 里，没写子路径；05 号 V-12 提到的安装日志 `/var/log/vps-hub-install.log` 不在 01 号第三节里。这几项暂不放进 `config.Paths`，等文档补上再加。
7. **core_audit、core_tasks、core_guard 的字段是我按 02 号用途设计的**：状态值用英文（tasks：pending/running/succeeded/failed/interrupted；guard：pending/confirmed/reverted/failed），guard 用部分唯一索引保证同类型只有一个未确认改动。下一次写 events、jobs、guard 时如需改动，只能新增 002 脚本，不能改 001。
8. **秘密打码的取舍**：加密 / 解密过的明文、生成的随机密码会自动登记打码；登记表最多 4096 条，满了丢最早的；命令输出在 1 MB 处截断时，如果某个秘密恰好跨过截断点，截断后的残余半截不会被打码（极少见）。
9. **升级脚本指纹和换行符**：指纹按脚本文件的字节计算。如果有人在 Windows 上用自动转 CRLF 的方式取出代码再编译，同一个脚本的指纹会和 Linux 上编译的不同，用同一个数据库时会报“脚本被改过”。正式程序只在 GitHub（Linux）上编译，不受影响；建议总指挥考虑加一个 `.gitattributes`（`*.sql text eol=lf`），它不在本次白名单里，所以没有加，作为修改申请提出。
10. **x/crypto 选的是 v0.62.0**：它是 2026-12-15 发布的最新正式版。宪法强调“不追新”，但也要求安全；如果总指挥希望用发布更久的版本，可以换成上一版，需要同时重新核对它要求的 x/sys 版本和指纹。
11. **modernc.org/libc 必须和 sqlite 配套**：以后升级 sqlite 时，libc 必须换成新 sqlite 的 go.mod 里写的版本，不能单独升级。
12. **`Applier.Apply` 的形状**：02 号第七节写的是 `Apply(ctx, Spec{...})`，我做成了 `Applier` 上的方法（执行器和重载器在创建 Applier 时传入，测试才能换成假的）；`Spec` 的字段按 02 号原样保留（重载后检查是一个函数 `Verify`）。
13. **store 的 Tx 里不能再调用 db.Exec**：写连接池只有 1 个连接，在 Tx 的函数里再调用 `db.Exec` / `db.Tx` 会一直等下去。已写进 README 和注释；读操作（Query）不受影响。
14. **forbidscan 的局限（沿用 core-01 第 8 条）**：它只拦 `os.WriteFile`，不拦 `os.OpenFile`、`os.Link`。本次只有 safefile 用了这两个；store 和 secret 的非测试代码里没有直接写文件。
15. **T-08 只做了 errs、execx、store 三处**：events（审计、进度推送）、api、notify 等以后各自补。
