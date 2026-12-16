# secret：master.key、加密、密码、随机数、秘密打码

## 做什么

需求 F1-03、F1-04，宪法第 23 条。

- **master.key**：32 字节随机，权限 0600，路径来自 `config.Paths.MasterKey`。`LoadOrCreate` 在文件存在时读取并检查长度正好 32 字节；**读不出来或长度不对就报 `secret.key_invalid`，绝不重新生成或覆盖**（覆盖等于所有已加密数据作废）。文件不存在时才生成，用 `safefile.CreateAtomic`"只在不存在时创建"，两个进程同时启动也不会各生成一份：后到的一方改用先到的一方创建的文件。
- **字符串加密**：AES-256-GCM（标准库），每次随机 nonce，结果是 `v1:` + base64（不带填充），以后换算法时按前缀区分。解密失败返回 `secret.decrypt_failed`，错误里不带密文和明文。
- **密码保存**：Argon2id（`golang.org/x/crypto/argon2`），内存 19456 KiB、迭代 2、并行 1、盐 16 字节、结果 32 字节，保存成 `$argon2id$v=19$m=19456,t=2,p=1$<盐>$<结果>`；验证用常量时间比较；能解析旧参数的字符串（以后调参数时旧密码仍能验证）。为防小机器被撑爆，解析时内存参数最多 64 MB、迭代最多 10、并行最多 4。
- **同时最多 2 个**：密码保存和验证共用"同时最多 2 个"的限制，其余排队；排队时 `ctx` 被取消返回 `core.canceled`。
- **随机数**：只用 `crypto/rand`。随机标识 32 位十六进制；随机密码默认 16 位，去掉容易看错的 0、O、1、l、I；随机路径段 16 位十六进制。
- **秘密打码登记表**：`RegisterRedact(值)` 登记，`Redact(文字)` 把已登记的值换成 `******`。errs 的输出、execx 的命令输出都经过它。

### 打码登记规则

- **少于 6 个字符的值不登记**，否则像 `admin`、`1234` 这样的普通文字会在所有日志里被打码。
- 加密的明文、解密出的明文、生成的随机密码会**自动登记**。
- 一个秘密包含另一个秘密时，先整段替换长的，不留半截。
- **登记过的秘密永远打码，登记表不设上限、从不丢掉旧的**（丢掉一条就等于那个秘密以后不再打码，违反宪法第 23 条）。登记表已经去重：同一个值登记多少次都只占一条，条数只等于不同秘密的个数（面板密码、令牌、加密过的明文等），不会无限增长。
- 密码保存和验证占用的计算座位用 `defer` 让出：即使计算中途出意外（panic），座位也一定会让出来，不会越用越少。

## 对外提供

| 名称 | 说明 |
|---|---|
| `KeySize`、`KeyPerm` | master.key 的长度（32）和权限（0600） |
| `Key` | 加密钥匙，不提供取出原始字节的方法 |
| `CreateFunc` | "只在不存在时创建文件"的函数类型（由 `safefile.CreateAtomic` 实现，由调用方传入） |
| `LoadOrCreate(路径, 创建函数)` | 读取或首次生成 master.key |
| `NewKey(32 字节)` | 用原始密钥生成钥匙 |
| `(*Key).Encrypt(明文)` / `(*Key).Decrypt(密文)` | 加密 / 解密 |
| `HashPassword(ctx, 密码)` | 保存密码 |
| `VerifyPassword(ctx, 保存的字符串, 密码)` | 验证密码 |
| `ArgonMemory`、`ArgonTime`、`ArgonThreads`、`ArgonSaltLen`、`ArgonKeyLen`、`MaxConcurrentHash` | Argon2id 参数和并发上限 |
| `RandomBytes(n)`、`RandomHex(n)`、`RandomID()`、`RandomPassword(长度)`、`RandomPathSegment()` | 安全随机数 |
| `DefaultPasswordLength` | 随机密码默认长度 16 |
| `RegisterRedact(值)`、`Redact(文字)`、`Mask`、`MinRedactLen` | 秘密打码 |

## 依赖

`core/errs`；第三方 `golang.org/x/crypto`（只用 argon2）。

secret 不直接导入 safefile：safefile 经过 execx 已经间接导入了 secret，直接导入会形成循环，所以 master.key 的创建函数由调用方（`store.Open`）传入。

## 设置项

无。
