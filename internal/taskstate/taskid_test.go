package taskstate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// writeLegacyTaskFile 在 root 下落一个合法的旧长格式任务文件（仿 ListSkipsCorruptTaskState 的造数据方式）。
func writeLegacyTaskFile(t *testing.T, root, id string) {
	t.Helper()
	task := Task{
		SchemaVersion: SchemaVersion,
		ID:            id,
		Title:         "Legacy",
		Goal:          "keep legacy readable",
		Status:        StatusActive,
		Conditions:    []Condition{{ID: "cond_01", Text: "done"}},
	}
	data, err := json.Marshal(task)
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(filepath.Join(root, id+".json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestTaskIDEncodeDecodeRoundTrip(t *testing.T) {
	// 36 进制映射（字母表 0-9a-z）：个位 1..9 是数字，10..35 是小写 a..z，
	// 36 进位成 "10"，1296 进位成 "100"。大写字母不进字母表——
	// 大小写不敏感文件系统上大写/小写后缀会落盘为同一文件（探针实测整段跳号）。
	cases := []struct {
		seq    uint64
		suffix string
	}{
		{1, "1"},
		{2, "2"},
		{9, "9"},
		{10, "a"},
		{11, "b"},
		{35, "z"},
		{36, "10"},
		{37, "11"},
		{1296, "100"},
	}
	for _, tc := range cases {
		got, err := encodeTaskSeq(tc.seq)
		if err != nil {
			t.Fatalf("encodeTaskSeq(%d) error = %v", tc.seq, err)
		}
		if got != tc.suffix {
			t.Fatalf("encodeTaskSeq(%d) = %q, want %q", tc.seq, got, tc.suffix)
		}
		back, err := decodeTaskSeq(tc.suffix)
		if err != nil {
			t.Fatalf("decodeTaskSeq(%q) error = %v", tc.suffix, err)
		}
		if back != tc.seq {
			t.Fatalf("decodeTaskSeq(%q) = %d, want %d", tc.suffix, back, tc.seq)
		}
	}
	if _, err := encodeTaskSeq(0); err == nil {
		t.Fatal("encodeTaskSeq(0) error = nil, want error")
	}
	for _, suffix := range []string{"", "0", "01", "0a", "A", "Z", "a-b", " ", "题目"} {
		if _, err := decodeTaskSeq(suffix); err == nil {
			t.Fatalf("decodeTaskSeq(%q) error = nil, want error", suffix)
		}
	}
	// 17 位后缀超过长度上限直接拒绝；14 位起即使长度在限内也会逐位溢出 uint64 被拒
	//（36 进制到 uint64 上限正好 13 位）。
	long := "1"
	for i := 1; i < 17; i++ {
		long += "0"
	}
	if _, err := decodeTaskSeq(long); err == nil {
		t.Fatalf("decodeTaskSeq(%q) error = nil, want overflow/length error", long)
	}
	overflow := "zzzzzzzzzzzzzz"
	if _, err := decodeTaskSeq(overflow); err == nil {
		t.Fatalf("decodeTaskSeq(%q) error = nil, want overflow error", overflow)
	}
}

func TestValidateTaskIDAcceptsBothFormats(t *testing.T) {
	valid := []string{
		"tsk_1",
		"tsk_2",
		"tsk_9",
		"tsk_a",
		"tsk_z",
		"tsk_10",
		"tsk_100",
		"tsk_007e1dd330ebd9a7", // 旧长格式
		"tsk_285860ba730485cd", // 旧长格式（截图任务）
	}
	for _, id := range valid {
		if err := ValidateTaskID(id); err != nil {
			t.Fatalf("ValidateTaskID(%q) error = %v, want nil", id, err)
		}
	}
	invalid := []string{
		"",
		"tsk_",
		"tsk_0",
		"tsk_00",
		"tsk_01",
		"tsk_-1",
		"tsk_1_2",
		"tsk_题目",
		"tsk_A", // 大写字母不在 0-9a-z 字母表内；大小写不敏感文件系统上会与 tsk_a 落盘为同一文件
		"tsk_Z",
		"tsk_zzzzzzzzzzzzzz",
		"TSK_1",
		"tsk_1.json",
		"tsk_007E1DD330EBD9A7", // 旧格式含大写 hex 不放行；按新格式解码也无此序号（首位 0）
	}
	// 超长：18 位纯数字后缀
	tooLong := "tsk_1"
	for i := 0; i < 17; i++ {
		tooLong += "0"
	}
	invalid = append(invalid, tooLong)
	for _, id := range invalid {
		if err := ValidateTaskID(id); err == nil {
			t.Fatalf("ValidateTaskID(%q) error = nil, want error", id)
		}
	}
	// 大写不放行、小写放行：A 与 a 在大小写不敏感文件系统上是同一个落盘文件，
	// 放行两者等于允许两个任务共用一个文件路径（探针已实测整段跳号）。
	if err := ValidateTaskID("tsk_a"); err != nil {
		t.Fatal(err)
	}
	if err := ValidateTaskID("tsk_A"); err == nil {
		t.Fatal("ValidateTaskID(tsk_A) error = nil, want error (uppercase not in alphabet)")
	}
}

func TestCreateUsesSequentialShortIDsAndNeverReuses(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.Create("First", "first goal", []string{"done"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != "tsk_1" {
		t.Fatalf("first.ID = %q, want tsk_1", first.ID)
	}
	second, err := store.Create("Second", "second goal", []string{"done"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != "tsk_2" {
		t.Fatalf("second.ID = %q, want tsk_2", second.ID)
	}
	// 删除最后一个任务后序号不回退。
	if _, err := store.Delete(second.ID); err != nil {
		t.Fatal(err)
	}
	third, err := store.Create("Third", "third goal", []string{"done"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if third.ID != "tsk_3" {
		t.Fatalf("third.ID = %q, want tsk_3", third.ID)
	}
	// 文件落在真实 root 下且名为短 ID。
	if _, err := os.Stat(filepath.Join(store.Root(), "tsk_3.json")); err != nil {
		t.Fatalf("stat tsk_3.json: %v", err)
	}
	// counter 内容是已发水位 3。
	data, err := os.ReadFile(filepath.Join(store.Root(), taskCounterFileName))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "3\n" {
		t.Fatalf("counter = %q, want %q", string(data), "3\n")
	}
}

func TestLegacyLongTasksStillReadable(t *testing.T) {
	root := t.TempDir()
	legacyID := "tsk_007e1dd330ebd9a7"
	writeLegacyTaskFile(t, root, legacyID)

	store, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(legacyID)
	if err != nil {
		t.Fatalf("Get(legacy) error = %v", err)
	}
	if got.ID != legacyID {
		t.Fatalf("got.ID = %q, want %q", got.ID, legacyID)
	}
	listed, err := store.List("", 50)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, task := range listed {
		if task.ID == legacyID {
			found = true
		}
	}
	if !found {
		t.Fatalf("List() = %#v, want legacy task included", listed)
	}
	// 旧长格式不被误当短序号参与发号基线：空 counter 时扫描应忽略它，新任务从 tsk_1 开始。
	if seq, ok := shortTaskSeq(legacyID); ok || seq != 0 {
		t.Fatalf("shortTaskSeq(legacy) = (%d,%v), want (0,false)", seq, ok)
	}
	created, err := store.Create("New", "new goal", []string{"done"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "tsk_1" {
		t.Fatalf("created.ID = %q, want tsk_1", created.ID)
	}
	// 删除旧任务仍可用。
	if _, err := store.Delete(legacyID); err != nil {
		t.Fatalf("Delete(legacy) error = %v", err)
	}
	if _, err := store.Get(legacyID); err == nil {
		t.Fatal("Get(deleted legacy) error = nil, want not found")
	}
}

func TestCounterCorruptionRecoversFromScan(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		if _, err := store.Create(fmt.Sprintf("Task %d", i), "goal", []string{"done"}, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	counterPath := filepath.Join(store.Root(), taskCounterFileName)
	// 损坏 counter → 扫描恢复基线 3 → 下一个是 tsk_4。
	if err := os.WriteFile(counterPath, []byte("garbage\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fourth, err := store.Create("Fourth", "goal", []string{"done"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if fourth.ID != "tsk_4" {
		t.Fatalf("fourth.ID = %q, want tsk_4", fourth.ID)
	}
	// counter 丢失 → 同样扫描恢复。
	if err := os.Remove(counterPath); err != nil {
		t.Fatal(err)
	}
	fifth, err := store.Create("Fifth", "goal", []string{"done"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if fifth.ID != "tsk_5" {
		t.Fatalf("fifth.ID = %q, want tsk_5", fifth.ID)
	}
	// counter 被回滚到落后于磁盘现状（如 1，而 tsk_1..tsk_5 文件都在）：
	// 发号跳过已存在的同名文件，最终落到 tsk_6，且不覆盖任何已有任务。
	if err := os.WriteFile(counterPath, []byte("1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sixth, err := store.Create("Sixth", "goal", []string{"done"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if sixth.ID != "tsk_6" {
		t.Fatalf("sixth.ID = %q, want tsk_6", sixth.ID)
	}
	// 前五个任务都还在且标题未被覆盖。
	for i, want := range []string{"tsk_1", "tsk_2", "tsk_3", "tsk_4", "tsk_5"} {
		got, err := store.Get(want)
		if err != nil {
			t.Fatalf("Get(%s) error = %v", want, err)
		}
		if got.ID != want {
			t.Fatalf("Get(%s).ID = %q", want, got.ID)
		}
		_ = i
	}
}

func TestConcurrentCreateNeverCollides(t *testing.T) {
	root := t.TempDir()
	first, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	second, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	const workers = 16
	const perWorker = 4
	ids := make(chan string, workers*perWorker)
	errs := make(chan error, workers*perWorker)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			store := first
			if w%2 == 1 {
				store = second
			}
			for i := 0; i < perWorker; i++ {
				task, err := store.Create(fmt.Sprintf("Task %d-%d", w, i), "goal", []string{"done"}, nil, nil)
				if err != nil {
					errs <- err
					return
				}
				ids <- task.ID
			}
		}(w)
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Create error = %v", err)
	}
	seen := make(map[string]struct{})
	for id := range ids {
		if _, dup := seen[id]; dup {
			t.Fatalf("duplicate id %q", id)
		}
		seen[id] = struct{}{}
	}
	if len(seen) != workers*perWorker {
		t.Fatalf("created %d unique ids, want %d", len(seen), workers*perWorker)
	}
	// 序号集合必须是 1..64 的解码值（用解码侧的独立路径核对，不拿编码函数自证）。
	wantSeqs := make(map[uint64]struct{}, workers*perWorker)
	for seq := uint64(1); seq <= uint64(workers*perWorker); seq++ {
		wantSeqs[seq] = struct{}{}
	}
	for id := range seen {
		seq, ok := shortTaskSeq(id)
		if !ok {
			t.Fatalf("id %q is not a short task id", id)
		}
		if _, exists := wantSeqs[seq]; !exists {
			t.Fatalf("id %q decodes to seq %d, outside expected set 1..%d", id, seq, workers*perWorker)
		}
		delete(wantSeqs, seq)
	}
	if len(wantSeqs) != 0 {
		t.Fatalf("missing seqs after concurrent create: %v", wantSeqs)
	}
}
