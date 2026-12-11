/** 工具名 → 分组标题的纯前端映射。未列出的未知工具统一进「其他」组。 */
export const TRACE_TOOL_GROUP_FILE = '文件';
export const TRACE_TOOL_GROUP_COMMAND = '命令';
export const TRACE_TOOL_GROUP_MCP = 'MCP';
export const TRACE_TOOL_GROUP_TASK_MEMORY = '任务与记忆';
export const TRACE_TOOL_GROUP_OTHER = '其他';

const TOOL_GROUPS: Record<string, string> = {
  read_file: TRACE_TOOL_GROUP_FILE,
  file_edit: TRACE_TOOL_GROUP_FILE,
  search_text: TRACE_TOOL_GROUP_FILE,
  list_dir: TRACE_TOOL_GROUP_FILE,
  tree_dir: TRACE_TOOL_GROUP_FILE,
  view_image: TRACE_TOOL_GROUP_FILE,
  file_publish: TRACE_TOOL_GROUP_FILE,

  bash: TRACE_TOOL_GROUP_COMMAND,
  exec_command: TRACE_TOOL_GROUP_COMMAND,
  session_act: TRACE_TOOL_GROUP_COMMAND,
  session_observe: TRACE_TOOL_GROUP_COMMAND,
  run_code: TRACE_TOOL_GROUP_COMMAND,

  mcp_manage: TRACE_TOOL_GROUP_MCP,
  mcp_tool_search: TRACE_TOOL_GROUP_MCP,
  mcp_tool_inspect: TRACE_TOOL_GROUP_MCP,
  mcp_tool_call: TRACE_TOOL_GROUP_MCP,

  task_create: TRACE_TOOL_GROUP_TASK_MEMORY,
  task_manage: TRACE_TOOL_GROUP_TASK_MEMORY,
  workflow_template_manage: TRACE_TOOL_GROUP_TASK_MEMORY,
  recall_search: TRACE_TOOL_GROUP_TASK_MEMORY,
  recall_read: TRACE_TOOL_GROUP_TASK_MEMORY,
  recall_write: TRACE_TOOL_GROUP_TASK_MEMORY,
  recall_maintain: TRACE_TOOL_GROUP_TASK_MEMORY,
  private_note_manage: TRACE_TOOL_GROUP_TASK_MEMORY,
  agentdock_context: TRACE_TOOL_GROUP_TASK_MEMORY,
  workspace_context: TRACE_TOOL_GROUP_TASK_MEMORY,
};

export function traceToolGroupLabel(tool: string): string {
  return TOOL_GROUPS[tool] ?? TRACE_TOOL_GROUP_OTHER;
}
