package mcp

const (
	taskInstructions        = "多步骤工作没有现成任务时用 `task_create`，已有任务就用 `task_manage` 继续。仅当一块工作需要独立跟踪、验收或交接时，用 `parent_id` 建子任务；普通步骤留在原任务。子任务的执行与进度使用返回的子任务 `task_id`，父任务只记录整体进度。"
	intentInstructions      = "填写 `intent` 时只写简短目的，例如「验证分页」，不要复述命令、路径或步骤。"
	baseServerInstructions  = "操作具体项目、切换工作区或工作区规则可能变化时，可直接调用 `workspace_context` 获取工作区上下文，无需先调用 `agentdock_context` 或创建任务。仅在需要发现设备能力、Skill 或动态 MCP 时，再按工具契约调用 `agentdock_context`。" + taskInstructions + "根据用户需求选择合适的能力检查、操作和验证设备状态。" + intentInstructions
	nexusServerInstructions = "操作具体项目、切换工作区或工作区规则可能变化时，可直接调用节点范围的 `workspace_context`，无需先调用 `agentdock_context` 或创建任务。仅在需要发现设备能力、Skill 或动态 MCP 时，再按工具契约调用 `agentdock_context`。需要查找或读取长期记忆时使用 `recall_*`；需要查找或使用 Workflow 模板时使用 `workflow_template_manage`；" + taskInstructions + "根据用户需求选择合适的能力检查、操作和验证设备状态。" + intentInstructions
)

func serverInstructions(nexusEnabled bool) string {
	if nexusEnabled {
		return nexusServerInstructions
	}
	return baseServerInstructions
}
