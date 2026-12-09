package taskstate

import (
	"context"
	"testing"
)

func TestMatchTaskProjectPath(t *testing.T) {
	cases := []struct {
		name    string
		project string
		path    string
		want    bool
	}{
		{name: "exact path", project: "/users/x/dev/bw-platform", path: "/users/x/dev/bw-platform", want: true},
		{name: "project is ancestor of file", project: "/users/x/dev/bw-platform", path: "/users/x/dev/bw-platform/src/a.go", want: true},
		{name: "ancestor must end on segment boundary", project: "/a/bw", path: "/a/bw-platform/src", want: false},
		{name: "path segment filters project path", project: "/users/x/dev/bw-platform", path: "bw-platform", want: true},
		{name: "short project matches full file path", project: "bw-platform", path: "/users/x/dev/bw-platform/src/a.go", want: true},
		{name: "short project does not match other name", project: "bw-platform", path: "/x/other-platform/a.go", want: false},
		{name: "empty project never matches", project: "", path: "/users/x/dev/bw-platform", want: false},
		{name: "empty path never matches", project: "bw-platform", path: "", want: false},
		{name: "windows separators normalize", project: `C:\Dev\BW-Platform`, path: "c:/dev/bw-platform/src/a.go", want: true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := matchTaskProjectPath(test.project, normalizeProjectPath(test.path)); got != test.want {
				t.Fatalf("matchTaskProjectPath(%q, %q) = %v, want %v", test.project, test.path, got, test.want)
			}
		})
	}
}

func TestNormalizeProjectPath(t *testing.T) {
	cases := map[string]string{
		"  /Users/X/Dev/  ": "/users/x/dev",
		`C:\Dev\Repo\\Sub\`: "c:/dev/repo/sub",
		"":                  "",
		"/":                 "/",
		"bw-platform":       "bw-platform",
	}
	for input, want := range cases {
		if got := normalizeProjectPath(input); got != want {
			t.Fatalf("normalizeProjectPath(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestListFilteredMatchesQueryAndPath(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	create := func(title, goal, project string) Task {
		t.Helper()
		task, err := store.CreateWithContext(title, goal, project, "", []string{"done"}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return task
	}
	pathTask := create("修复柜机联动失败", "多商品与 C 端联动", "/Users/dengwenyu/Dev/Code/company/bw-platform")
	shortTask := create("DynTS 页面意图契约化", "重构页面意图描述", "bw-platform")
	otherTask := create("PSM i18n 完善", "插件标题惰性求值", "pi-session-manager")
	emptyTask := create("未分类任务", "没有项目字段", "")

	ids := func(tasks []Task) map[string]bool {
		out := make(map[string]bool, len(tasks))
		for _, task := range tasks {
			out[task.ID] = true
		}
		return out
	}

	cases := []struct {
		name   string
		filter ListFilter
		want   []string
		absent []string
	}{
		{
			name:   "query on title",
			filter: ListFilter{Query: "联动"},
			want:   []string{pathTask.ID},
		},
		{
			name:   "query is case-insensitive on project",
			filter: ListFilter{Query: "BW-PLATFORM"},
			want:   []string{pathTask.ID, shortTask.ID},
			absent: []string{otherTask.ID, emptyTask.ID},
		},
		{
			name:   "path matches project root",
			filter: ListFilter{Path: "/Users/dengwenyu/Dev/Code/company/bw-platform"},
			want:   []string{pathTask.ID},
		},
		{
			name:   "file path finds owning project and short-name project",
			filter: ListFilter{Path: "/Users/dengwenyu/Dev/Code/company/bw-platform/src/OrderMapper.java"},
			want:   []string{pathTask.ID, shortTask.ID},
			absent: []string{otherTask.ID, emptyTask.ID},
		},
		{
			name:   "short name filters project paths",
			filter: ListFilter{Path: "bw-platform"},
			want:   []string{pathTask.ID, shortTask.ID},
			absent: []string{otherTask.ID},
		},
		{
			name:   "query and path intersect",
			filter: ListFilter{Query: "契约", Path: "bw-platform"},
			want:   []string{shortTask.ID},
			absent: []string{pathTask.ID},
		},
		{
			name:   "unrelated path matches nothing",
			filter: ListFilter{Path: "/tmp/elsewhere"},
			absent: []string{pathTask.ID, shortTask.ID, otherTask.ID, emptyTask.ID},
		},
		{
			name:   "status filter still applies",
			filter: ListFilter{Status: StatusActive, Query: "bw-platform"},
			want:   []string{pathTask.ID, shortTask.ID},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			tasks, matched, err := store.ListFilteredContext(context.Background(), test.filter)
			if err != nil {
				t.Fatal(err)
			}
			got := ids(tasks)
			for _, id := range test.want {
				if !got[id] {
					t.Fatalf("missing task %s in %#v", id, tasks)
				}
			}
			for _, id := range test.absent {
				if got[id] {
					t.Fatalf("unexpected task %s in %#v", id, tasks)
				}
			}
			if matched != len(tasks) {
				t.Fatalf("matched = %d, want %d", matched, len(tasks))
			}
		})
	}

	// limit 只管展示条数，matched 仍报限量前的命中总数。
	tasks, matched, err := store.ListFilteredContext(context.Background(), ListFilter{Path: "bw-platform", Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 || matched != 2 {
		t.Fatalf("limit=1 tasks=%d matched=%d, want 1 and 2", len(tasks), matched)
	}
}
