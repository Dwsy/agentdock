# 任务交底归档

交给编码代理的原始任务交底（handoff brief），按任务留档。这些文档记录的是**任务下达时的原貌**：当时的判断、取舍预演和操作建议。任务落地后不再回改，实际结论以对应的 issue 或设计文档为准。

| 交底 | 目标 | 落地情况 |
|---|---|---|
| [remote-access-login-task.md](remote-access-login-task.md) | 为 dashboard 做正规远程访问登录，替代 SSH 隧道 | 已实现，见 [issue](../issues/跨平台UI/20261120-Web%20控制台远程访问登录：口令换会话 Cookie，替代 SSH 隧道.md) 与 [设计说明](../dashboard-remote-access-login.md) |
| [upstream-merge-69cc02f.md](upstream-merge-69cc02f.md) | 把上游 `#256`/`#257`/Linux pair restart 合入本地 | 已合入，`69cc02f` 在历史中，go-sdk 已升到 `v1.8.1-0.20261113120057-0fa5e8407aa3` |
| [task-id-shortening.md](task-id-shortening.md) | 把任务 ID 从 `tsk_` + 16 位 hex 改成短序号 | 已实现（36 进制 `0-9a-z`，偏离交底 62 进制原因见 [issue](../issues/跨平台UI/20261211-任务ID短序号化.md)），见 [issue](../issues/跨平台UI/20261211-任务ID短序号化.md) |

## 为什么留在仓库里

交底里带着当时无法从代码反推的信息：为什么跳过某些上游提交、哪些文件预演过冲突、验证用什么 `TMPDIR`。这些问题复现时，看交底比重新推一遍快。

按交底原文保留，不要在归档件上继续编辑；需要更新结论时改 issue 或设计文档。
