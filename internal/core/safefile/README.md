# safefile：安全地改配置文件

## 做什么

需求 F1-06，宪法第 15 条。改任何配置文件都必须用 `Applier.Apply`，步骤固定为：

1. 写到**同目录**的临时文件（`.<文件名>.vpshub-tmp-随机`），设好权限并刷到硬盘；
2. 用检查命令检查临时文件（参数里的 `{file}` 换成临时文件的绝对路径），命令报错或退出码不是 0 都算没通过；
3. 旧文件另存一份：同目录 `<文件名>.vpshub.bak`，只保留最近一份；
4. 改名替换；
5. 重载服务（通过 `Reloader` 接口，下一次由 core/svc 实现）；
6. 重载后检查（`Spec.Verify`）；
7. 不正常就换回旧文件（内容和权限都和改动前一致）并再重载一次；原来没有这个文件的，失败时删掉新文件并再重载一次。

- 检查失败、替换失败：原文件完全没动，返回 `safefile.check_failed` / `safefile.write_failed`。
- 重载失败、重载后检查失败：已自动换回，返回 `safefile.reload_failed` / `safefile.verify_failed`。
- 换回也失败：返回 `safefile.rollback_failed`，错误链里同时带着两次失败的原因，提醒需要手动处理（备份文件仍在）。
- 换回时不跟随调用方的取消（最多 60 秒），保证一定尝试换回。
- 配置文件路径必须是干净的绝对路径；是软链接或目录时拒绝。同一个文件同一时间只有一次修改在进行。

另外提供两个写文件的小工具（自动检查只允许 safefile 直接写文件）：

- `WriteAtomic(路径, 内容, 权限)`：临时文件 + Sync + 改名，给非配置文件用。
- `CreateAtomic(路径, 内容, 权限)`：只在文件不存在时创建（先写临时文件，再用硬链接放到目标位置），已存在时返回包装了 `fs.ErrExist` 的错误、绝不覆盖；文件系统不支持硬链接时改用 O_EXCL 创建。master.key 和数据库空文件用它创建。

## 对外提供

| 名称 | 说明 |
|---|---|
| `Spec` | 路径、内容、权限、检查命令、要重载的服务、重载后检查 |
| `Reloader` | 重载服务的接口 |
| `Applier`、`New(执行器, 重载器)` | 按固定步骤改配置文件 |
| `(*Applier).Apply(ctx, Spec)` | 改配置文件 |
| `WriteAtomic`、`CreateAtomic` | 原子写入、只在不存在时创建 |
| `FilePlaceholder` | 检查命令里代表临时文件的占位符 `{file}` |
| `BackupSuffix` | 备份后缀 `.vpshub.bak` |
| `DefaultPerm` | 默认权限 0644 |

## 依赖

`core/errs`、`core/execx`（Runner 接口）。

## 设置项

无。
