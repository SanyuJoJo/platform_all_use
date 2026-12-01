package loghub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o640); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// TestPathRejectsTraversal 路径穿越必须被拦住。
func TestPathRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	cases := []string{
		"..",
		"../etc",
		"../../etc/passwd",
		"a/b",
		`..\windows`,
		"/etc",
		"a/../../b",
		".hidden",
		strings.Repeat("a", 65),
	}
	for _, id := range cases {
		if _, err := Path(root, id, KindAccess); err == nil {
			t.Errorf("serviceID %q 未被拒绝", id)
		}
	}

	// 正常 ID 必须通过
	for _, id := range []string{"a", "svc-1", "550e8400-e29b-41d4-a716-446655440000", "a.b_c"} {
		if _, err := Path(root, id, KindAccess); err != nil {
			t.Errorf("正常 serviceID %q 被拒绝: %v", id, err)
		}
	}
}

// TestPathRejectsSymlinkEscape 目录被换成指向外部的符号链接时必须拒绝。
func TestPathRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "access.log"), "secret\n")

	if err := os.Symlink(outside, filepath.Join(root, "evil")); err != nil {
		t.Skipf("当前环境不支持符号链接: %v", err)
	}

	if _, err := Path(root, "evil", KindAccess); err == nil {
		t.Fatal("符号链接逃逸未被拒绝")
	}
}

// TestReadFileJSON 新模板的 JSON 行要能解析出结构化字段。
func TestReadFileJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "access.log")
	writeFile(t, path, strings.Join([]string{
		`{"time":"2026-11-29T10:00:00+08:00","request_id":"req-1","client":"10.0.0.1","method":"GET","uri":"/a","status":200}`,
		`{"time":"2026-11-29T10:00:01+08:00","request_id":"req-2","client":"10.0.0.2","method":"POST","uri":"/b","status":502}`,
		`{"time":"2026-11-29T10:00:02+08:00","request_id":"req-3","client":"10.0.0.3","method":"GET","uri":"/c","status":404}`,
		"",
	}, "\n"))

	res, err := ReadFile(path, KindAccess, ReadOptions{})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(res.Entries) != 3 {
		t.Fatalf("条数=%d，应为 3", len(res.Entries))
	}

	if res.Entries[0].RequestID != "req-1" || res.Entries[0].Method != "GET" ||
		res.Entries[0].URI != "/a" || res.Entries[0].Status != 200 {
		t.Errorf("首条解析错误：%+v", res.Entries[0])
	}
	if res.Entries[0].Level != "info" {
		t.Errorf("200 应为 info，实际 %q", res.Entries[0].Level)
	}
	if res.Entries[1].Level != "error" {
		t.Errorf("502 应为 error，实际 %q", res.Entries[1].Level)
	}
	if res.Entries[2].Level != "warn" {
		t.Errorf("404 应为 warn，实际 %q", res.Entries[2].Level)
	}
	if res.Entries[0].Time.IsZero() {
		t.Error("时间未解析")
	}
}

// TestReadFileTextFallback 历史文本日志（combined / nginx error）也要能看。
func TestReadFileTextFallback(t *testing.T) {
	dir := t.TempDir()
	access := filepath.Join(dir, "access.log")
	writeFile(t, access, `10.0.0.1 - - [29/Nov/2026:10:00:00 +0800] "GET /x HTTP/1.1" 500 123 "-" "curl/8.0"`+"\n")

	res, err := ReadFile(access, KindAccess, ReadOptions{})
	if err != nil {
		t.Fatalf("read access: %v", err)
	}
	if len(res.Entries) != 1 {
		t.Fatalf("access 条数=%d", len(res.Entries))
	}
	if res.Entries[0].Status != 500 {
		t.Errorf("状态码未解析：%d", res.Entries[0].Status)
	}
	if res.Entries[0].Level != "error" {
		t.Errorf("500 应为 error，实际 %q", res.Entries[0].Level)
	}

	errFile := filepath.Join(dir, "error.log")
	writeFile(t, errFile, strings.Join([]string{
		`2026/11/29 10:00:00 [error] 123#0: *5 connect() failed while connecting to upstream`,
		`2026/11/29 10:00:01 [warn] 123#0: *6 an upstream response is buffered`,
		`2026/11/29 10:00:02 [notice] 123#0: signal process started`,
	}, "\n"))

	res2, err := ReadFile(errFile, KindError, ReadOptions{})
	if err != nil {
		t.Fatalf("read error: %v", err)
	}
	if got := []string{res2.Entries[0].Level, res2.Entries[1].Level, res2.Entries[2].Level}; got[0] != "error" || got[1] != "warn" || got[2] != "info" {
		t.Errorf("级别解析错误：%v", got)
	}
	if res2.Entries[0].Time.IsZero() {
		t.Error("文本时间未解析")
	}
}

// TestReadFileFilters 关键字 + 级别过滤 + Limit 只保留最后 N 条。
func TestReadFileFilters(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "error.log")
	var lines []string
	for i := 0; i < 10; i++ {
		level := "notice"
		if i%2 == 0 {
			level = "error"
		}
		lines = append(lines, "2026/11/29 10:00:0"+string(rune('0'+i))+" ["+level+"] 1#0: *"+string(rune('0'+i))+" boom-"+string(rune('a'+i)))
	}
	writeFile(t, path, strings.Join(lines, "\n"))

	all, _ := ReadFile(path, KindError, ReadOptions{})
	if len(all.Entries) != 10 {
		t.Fatalf("不限级别应有 10 条，实际 %d", len(all.Entries))
	}

	errs, _ := ReadFile(path, KindError, ReadOptions{Level: "error"})
	if len(errs.Entries) != 5 {
		t.Errorf("error 级别应为 5 条，实际 %d", len(errs.Entries))
	}
	for _, e := range errs.Entries {
		if e.Level != "error" {
			t.Errorf("过滤后混入了 %q", e.Level)
		}
	}

	kw, _ := ReadFile(path, KindError, ReadOptions{Keyword: "boom-c"})
	if len(kw.Entries) != 1 {
		t.Errorf("关键字应命中 1 条，实际 %d", len(kw.Entries))
	}

	limited, _ := ReadFile(path, KindError, ReadOptions{Limit: 3})
	if len(limited.Entries) != 3 {
		t.Fatalf("Limit=3 应返回 3 条，实际 %d", len(limited.Entries))
	}
	if !strings.Contains(limited.Entries[0].Raw, "boom-h") {
		t.Errorf("Limit 应保留最后 3 条，首条为 %q", limited.Entries[0].Raw)
	}
	if limited.Matched != 10 {
		t.Errorf("Matched 应为 10，实际 %d", limited.Matched)
	}
}

// TestReadFileTruncated 大文件只读尾部，且不返回被切碎的首行。
func TestReadFileTruncated(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "access.log")
	var b strings.Builder
	for i := 0; i < 500; i++ {
		b.WriteString(`{"uri":"/` + strings.Repeat("x", 80) + `","status":200}`)
		b.WriteByte('\n')
	}
	writeFile(t, path, b.String())

	res, err := ReadFile(path, KindAccess, ReadOptions{MaxBytes: 1000, Limit: 5})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !res.Truncated {
		t.Error("应标记 Truncated")
	}
	if res.BytesRead > 1000 {
		t.Errorf("读取字节 %d 超过上限", res.BytesRead)
	}
	for _, e := range res.Entries {
		if !strings.HasPrefix(e.Raw, "{") || !strings.HasSuffix(e.Raw, "}") {
			t.Errorf("返回了被截断的半行：%q", e.Raw)
		}
	}
}

// TestReadFileMissing 文件不存在时返回空结果而非错误。
func TestReadFileMissing(t *testing.T) {
	res, err := ReadFile(filepath.Join(t.TempDir(), "access.log"), KindAccess, ReadOptions{})
	if err != nil {
		t.Fatalf("不应返回错误: %v", err)
	}
	if len(res.Entries) != 0 {
		t.Errorf("应为空，实际 %d", len(res.Entries))
	}
}

// TestReadSinceFollow 增量读取只返回新增的完整行。
func TestReadSinceFollow(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "access.log")
	writeFile(t, path, "line-1\nline-2\n")

	first, err := ReadSince(path, 0, KindAccess, ReadOptions{})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(first.Entries) != 2 {
		t.Fatalf("首次应 2 条，实际 %d", len(first.Entries))
	}

	// 追加一行完整 + 一行未写完
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		t.Fatalf("open append: %v", err)
	}
	if _, err := f.WriteString("line-3\nline-4-half"); err != nil {
		t.Fatalf("write: %v", err)
	}
	f.Close()

	second, err := ReadSince(path, first.Offset, KindAccess, ReadOptions{})
	if err != nil {
		t.Fatalf("follow: %v", err)
	}
	if len(second.Entries) != 1 || second.Entries[0].Raw != "line-3" {
		t.Fatalf("应只返回 line-3，实际 %+v", second.Entries)
	}

	// 补完半行后再读
	f, _ = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o640)
	f.WriteString("-done\n")
	f.Close()

	third, _ := ReadSince(path, second.Offset, KindAccess, ReadOptions{})
	if len(third.Entries) != 1 || third.Entries[0].Raw != "line-4-half-done" {
		t.Fatalf("半行补齐后应返回完整行，实际 %+v", third.Entries)
	}

	// 轮转：文件变短
	writeFile(t, path, "after-rotate\n")
	fourth, _ := ReadSince(path, third.Offset, KindAccess, ReadOptions{})
	if !fourth.Rotated {
		t.Error("应标记 Rotated")
	}
	if len(fourth.Entries) != 1 || fourth.Entries[0].Raw != "after-rotate" {
		t.Errorf("轮转后应从头发送，实际 %+v", fourth.Entries)
	}
}

// TestReadFileRealNginxJSON 用真实 nginx 输出的一行做契约测试。
//
// 这一行是从实际运行的 tengine（新模板）里抓下来的，不是手工编的：
// 模板改了字段名而解析器没跟着改，这个测试会立刻失败。
func TestReadFileRealNginxJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "access.log")
	line := `{"time":"2026-11-29T22:49:30+08:00","request_id":"b725112e1ee0c1cb6b782a6dd727df3f","client":"127.0.0.1","method":"GET","uri":"/probe-1?x=1","status":502,"bytes":583,"rt":0.000,"upstream":"127.0.0.1:18080","host":"127.0.0.1","ua":"curl/7.68.0"}`
	writeFile(t, path, line+"\n")

	res, err := ReadFile(path, KindAccess, ReadOptions{})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(res.Entries) != 1 {
		t.Fatalf("条数=%d", len(res.Entries))
	}
	e := res.Entries[0]
	if e.RequestID != "b725112e1ee0c1cb6b782a6dd727df3f" {
		t.Errorf("request_id 丢失：%q", e.RequestID)
	}
	if e.Method != "GET" || e.URI != "/probe-1?x=1" || e.Status != 502 {
		t.Errorf("请求字段解析错误：%+v", e)
	}
	if e.Client != "127.0.0.1" {
		t.Errorf("client 解析错误：%q", e.Client)
	}
	if e.Level != "error" {
		t.Errorf("502 应为 error，实际 %q", e.Level)
	}
	if e.Time.IsZero() {
		t.Error("时间未解析")
	}
	if !strings.Contains(e.Message, "/probe-1?x=1") || !strings.Contains(e.Message, "502") {
		t.Errorf("摘要不包含关键信息：%q", e.Message)
	}
}

// TestList 枚举服务日志文件，且跳过非法目录名。
func TestList(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "svc-a", "access.log"), "x\n")
	writeFile(t, filepath.Join(root, "svc-a", "error.log"), "y\n")
	writeFile(t, filepath.Join(root, "svc-b", "access.log"), "z\n")
	// 非法目录名（含 ..）不应出现
	writeFile(t, filepath.Join(root, "bad..dir", "access.log"), "w\n")

	files := List(root)
	if len(files) != 3 {
		t.Fatalf("应枚举 3 个文件，实际 %d：%+v", len(files), files)
	}
	for _, f := range files {
		if f.ServiceID == "bad..dir" {
			t.Error("非法目录名被枚举出来")
		}
	}
	if files[0].ServiceID != "svc-a" || files[0].Size == 0 {
		t.Errorf("首项异常：%+v", files[0])
	}
}
