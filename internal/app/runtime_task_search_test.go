package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func createTaskForSearch(t *testing.T, rt *Runtime, title, goal, project string) string {
	t.Helper()
	result, err := rt.Call(context.Background(), "task_manage", map[string]any{
		"action":                "create",
		"title":                 title,
		"goal":                  goal,
		"project":               project,
		"completion_conditions": []any{"searchable"},
	})
	if err != nil {
		t.Fatalf("create task %q: %v", title, err)
	}
	taskID, _ := result["task_id"].(string)
	if taskID == "" {
		t.Fatalf("create task %q returned no task_id: %#v", title, result)
	}
	return taskID
}

func listTaskIDs(t *testing.T, rt *Runtime, args map[string]any) ([]string, int) {
	t.Helper()
	request := map[string]any{"action": "list"}
	for key, value := range args {
		request[key] = value
	}
	result, err := rt.Call(context.Background(), "task_manage", request)
	if err != nil {
		t.Fatalf("list tasks %#v: %v", args, err)
	}
	raw, _ := result["tasks"].([]map[string]any)
	ids := make([]string, 0, len(raw))
	for _, item := range raw {
		if id, ok := item["id"].(string); ok {
			ids = append(ids, id)
		}
	}
	matched, _ := result["matched_count"].(int)
	return ids, matched
}

// task_manage list 的 query / path 过滤：关键词走标题等项目文本，路径走 project。
func TestTaskManageListSearchFiltersTasks(t *testing.T) {
	rt := newTaskIDTestRuntime(t, false)
	pathTask := createTaskForSearch(t, rt, "修复柜机联动失败", "多商品与 C 端联动", "/Users/dengwenyu/Dev/Code/company/bw-platform")
	shortTask := createTaskForSearch(t, rt, "DynTS 页面意图契约化", "重构页面意图描述", "bw-platform")
	otherTask := createTaskForSearch(t, rt, "PSM i18n 完善", "插件标题惰性求值", "pi-session-manager")

	ids, matched := listTaskIDs(t, rt, map[string]any{"query": "联动"})
	if len(ids) != 1 || ids[0] != pathTask || matched != 1 {
		t.Fatalf("query=联动 ids=%v matched=%d, want only %s", ids, matched, pathTask)
	}

	ids, matched = listTaskIDs(t, rt, map[string]any{"path": "/Users/dengwenyu/Dev/Code/company/bw-platform/src/OrderMapper.java"})
	if matched != 2 {
		t.Fatalf("path search matched=%d ids=%v, want 2", matched, ids)
	}
	found := map[string]bool{}
	for _, id := range ids {
		found[id] = true
	}
	if !found[pathTask] || !found[shortTask] || found[otherTask] {
		t.Fatalf("path search ids=%v, want %s and %s", ids, pathTask, shortTask)
	}

	ids, matched = listTaskIDs(t, rt, map[string]any{"query": "契约", "path": "bw-platform"})
	if len(ids) != 1 || ids[0] != shortTask || matched != 1 {
		t.Fatalf("intersected filter ids=%v matched=%d, want only %s", ids, matched, shortTask)
	}

	if ids, _ := listTaskIDs(t, rt, map[string]any{"path": "/tmp/nowhere"}); len(ids) != 0 {
		t.Fatalf("unrelated path should match nothing, got %v", ids)
	}
}

// 按文件路径反查任务：file_edit 改动过的文件会进路径索引，project 只有短名也能命中。
func TestTaskSearchFindsTaskByEditedFilePath(t *testing.T) {
	rt := newTaskIDTestRuntime(t, false)
	taskID := createTaskForSearch(t, rt, "改订单映射", "补上柜门字段", "bw-platform")

	if _, err := rt.Call(context.Background(), "file_edit", map[string]any{
		"action":  "add",
		"path":    "OrderCommerceItemMapper.xml",
		"content": "<mapper/>",
		"task_id": taskID,
	}); err != nil {
		t.Fatalf("file_edit: %v", err)
	}

	absolute := filepath.Join(rt.cfg.AgentDockDefaultDir, "OrderCommerceItemMapper.xml")
	ids, matched := listTaskIDs(t, rt, map[string]any{"path": absolute})
	if matched != 1 || len(ids) != 1 || ids[0] != taskID {
		t.Fatalf("path=%s ids=%v matched=%d, want only %s", absolute, ids, matched, taskID)
	}

}

// query / path 只属于 list：其它动作带上它们要报错，而不是静默忽略。
func TestTaskManageQueryOnlyAllowedForList(t *testing.T) {
	rt := newTaskIDTestRuntime(t, false)
	taskID := createTaskForSearch(t, rt, "只读动作", "验证参数校验", "agentdock")

	_, err := rt.Call(context.Background(), "task_manage", map[string]any{
		"action": "get", "task_id": taskID, "query": "任意",
	})
	if code := toolErrorCode(err); code != "INVALID_ARGUMENT" {
		t.Fatalf("query on get error code = %q, want INVALID_ARGUMENT (err=%v)", code, err)
	}

	_, err = rt.Call(context.Background(), "task_manage", map[string]any{
		"action": "list", "query": strings.Repeat("x", 257),
	})
	if code := toolErrorCode(err); code != "INVALID_ARGUMENT" {
		t.Fatalf("oversized query error code = %q, want INVALID_ARGUMENT (err=%v)", code, err)
	}
}
