// Package secret 属于地基层（core），负责秘密相关的一切（需求 F1-03、F1-04，宪法第 23 条）：
// master.key（32 字节随机，权限 0600，只在不存在时创建，读不出或长度不对绝不覆盖）、
// 字符串加密解密（AES-256-GCM，结果带 v1: 前缀）、Argon2id 密码保存与验证（同一时间最多 2 个，其余排队）、
// 安全随机数、随机标识、随机密码、随机路径段，以及秘密打码登记表（RegisterRedact / Redact）。
//
// secret 只导入 errs；errs 的打码函数由本包在 init 里登记过去，避免两个包互相导入。
package secret
