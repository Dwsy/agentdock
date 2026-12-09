package taskstate

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPathIndexRecordsAndMatches(t *testing.T) {
	indexPath := filepath.Join(t.TempDir(), "state", "task-paths.jsonl")
	index, err := OpenPathIndex(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	index.Record("tsk_a", []string{"/Users/x/Dev/Repo/src/OrderMapper.java", "/Users/x/Dev/Repo/README.md"})
	index.Record("tsk_b", []string{"/Users/x/Dev/Repo/src/Other.java"})
	index.Record("tsk_a", []string{"/Users/x/Dev/Repo/src/OrderMapper.java"}) // 重复关联
	index.Record("", []string{"/ignored"})
	index.Record("tsk_c", nil)

	tasks, err := index.TasksForPath("/Users/x/Dev/Repo/src")
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 2 {
		t.Fatalf("directory lookup = %#v, want tsk_a and tsk_b", tasks)
	}
	for _, want := range []string{"tsk_a", "tsk_b"} {
		if _, ok := tasks[want]; !ok {
			t.Fatalf("directory lookup missing %s: %#v", want, tasks)
		}
	}

	tasks, err = index.TasksForPath("OrderMapper.java")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := tasks["tsk_a"]; !ok || len(tasks) != 1 {
		t.Fatalf("file lookup = %#v, want only tsk_a", tasks)
	}

	// 路径归一化：反斜杠、大小写、尾斜杠都要能命中。
	tasks, err = index.TasksForPath(`/users/x/dev/repo/src/`)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 2 {
		t.Fatalf("normalized lookup = %#v, want tsk_a and tsk_b", tasks)
	}

	if tasks, err = index.TasksForPath("/nowhere"); err != nil || len(tasks) != 0 {
		t.Fatalf("unrelated lookup = %#v err=%v, want empty", tasks, err)
	}

	// 重复关联在进程内只写一行：tsk_a 两条路径 + tsk_b 一条 = 3 行。
	data, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Count(strings.TrimSpace(string(data)), "\n") + 1
	if lines != 3 {
		t.Fatalf("index lines = %d, want 3 (duplicates must be dropped):\n%s", lines, data)
	}
}

func TestPathIndexLoadsExistingFile(t *testing.T) {
	indexPath := filepath.Join(t.TempDir(), "task-paths.jsonl")
	index, err := OpenPathIndex(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	index.Record("tsk_a", []string{"/Users/x/Dev/Repo/src/A.java"})

	// 新实例从磁盘重新加载：进程重启后索引仍然可用。
	reopened, err := OpenPathIndex(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := reopened.TasksForPath("/Users/x/Dev/Repo")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := tasks["tsk_a"]; !ok {
		t.Fatalf("reloaded index = %#v, want tsk_a", tasks)
	}
}

func TestPathIndexIgnoresBrokenLines(t *testing.T) {
	indexPath := filepath.Join(t.TempDir(), "task-paths.jsonl")
	if err := os.WriteFile(indexPath, []byte("{not json}\n{\"task_id\":\"tsk_a\",\"path\":\"/x/y.go\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	index, err := OpenPathIndex(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := index.TasksForPath("/x/y.go")
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 {
		t.Fatalf("lookup = %#v, want tsk_a despite the broken line", tasks)
	}
}

func filteredTaskIDs(tasks []Task) []string {
	ids := make([]string, 0, len(tasks))
	for _, task := range tasks {
		ids = append(ids, task.ID)
	}
	return ids
}

// 列表过滤：路径搜索同时命中 project 与索引里的文件路径。
func TestListFilteredUsesPathIndex(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	index, err := OpenPathIndex(filepath.Join(t.TempDir(), "task-paths.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	store.SetPathIndex(index)

	// project 是短名，单看 project 无法从绝对文件路径反查到它。
	task, err := store.CreateWithContext("修复订单映射", "订单查询缺列", "bw-platform", "", []string{"done"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.CreateWithContext("无关任务", "另一件事", "another", "", []string{"done"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	index.Record(task.ID, []string{"/Users/x/Dev/bw-platform/src/OrderCommerceItemMapper.xml"})

	tasks, matched, err := store.ListFilteredContext(context.Background(), ListFilter{Path: "/Users/x/Dev/bw-platform/src/OrderCommerceItemMapper.xml"})
	if err != nil {
		t.Fatal(err)
	}
	if matched != 1 || len(tasks) != 1 || tasks[0].ID != task.ID {
		t.Fatalf("indexed path lookup = %#v matched=%d, want only %s", filteredTaskIDs(tasks), matched, task.ID)
	}

	// 宽搜索同样覆盖索引。
	tasks, _, err = store.ListFilteredContext(context.Background(), ListFilter{Any: "OrderCommerceItemMapper"})
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 || tasks[0].ID != task.ID {
		t.Fatalf("broad search = %#v, want only %s", filteredTaskIDs(tasks), task.ID)
	}
	if other.ID == task.ID {
		t.Fatal("sanity check failed")
	}
}
