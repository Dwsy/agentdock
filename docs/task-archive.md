# 任务归档
归档是独立的 `archived` 状态，不是完成评审。归档后原步骤、摘要、阻塞、评审和完成时间不变，详情另记归档说明、归档时间和归档前状态。恢复会回到原状态；已归档任务不能推进步骤或新增子任务。

`task_manage` 调用示例：

- `{"action":"archive","task_id":"tsk_1","summary":"项目归档位置、实测结果和仍待验证的事项"}`
- `{"action":"list","status":"archived"}`
- `{"action":"restore_archive","task_id":"tsk_1"}`

Runtime 任务动作接口也接受 `archive`（需 `summary`）及 `restore_archive`。Web 仪表盘将已归档单独计数和分列，在任务详情展示归档说明。归档不计算为已完成或待处理，不改变父子关系。
