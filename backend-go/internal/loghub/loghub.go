// Package loghub 提供代理（SSL / TCPS）日志的读取、过滤与跟随能力。
//
// 设计约束（每一条都是为了不被日志反噬）：
//   - 只读白名单根目录下的文件：调用方只能给 serviceID 与 kind，
//     最终路径在这里拼装并做二次校验，绝不接受调用方直接传路径；
//   - 只从文件尾部读，且字节数有上限：日志可能几个 GB，
//     整文件读入会把内存和延迟一起打爆；
//   - 解析尽力而为：新模板输出 JSON 行，历史文件是 combined/stream 文本，
//     两种都要能显示，不能因为格式不同就报错；
//   - 过滤在服务端做：把 2000 行丢给前端再过滤，翻页和搜索都会很卡。
package loghub

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Kind 日志种类。
type Kind string

const (
	// KindAccess 访问日志（access.log）。
	KindAccess Kind = "access"
	// KindError 错误日志（error.log）。
	KindError Kind = "error"
)

// ParseKind 解析并校验日志种类。
func ParseKind(s string) (Kind, error) {
	switch Kind(s) {
	case KindAccess:
		return KindAccess, nil
	case KindError:
		return KindError, nil
	default:
		return "", fmt.Errorf("未知日志种类 %q（仅支持 access / error）", s)
	}
}

// fileName 日志种类对应的文件名。
func (k Kind) fileName() string {
	if k == KindError {
		return "error.log"
	}
	return "access.log"
}

// ErrInvalidServiceID serviceID 不合法（可能试图路径穿越）。
var ErrInvalidServiceID = errors.New("serviceID 非法")

// ErrPathEscape 拼装后的路径逃出了白名单根目录。
var ErrPathEscape = errors.New("日志路径越界")

// serviceIDPattern 只允许字母数字开头，后续允许 . _ -，长度 1..64。
//
// 刻意不允许 "/"、"\""、".."：这三者是路径穿越的全部入口。
// 服务 ID 是平台自己生成的 UUID 形态，这个约束不会误伤正常数据。
var serviceIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// ValidateServiceID 校验服务 ID。
func ValidateServiceID(id string) error {
	if !serviceIDPattern.MatchString(id) || strings.Contains(id, "..") {
		return ErrInvalidServiceID
	}
	return nil
}

// Path 拼装并校验某个服务的日志文件路径。
//
// 双重校验：
//  1. serviceID 必须匹配白名单正则；
//  2. 拼装后再用 filepath.Rel 确认结果仍在 root 之内。
//
// 第 2 步看起来冗余，但它挡住的是"符号链接"这类第 1 步看不出来的情况。
func Path(root, serviceID string, kind Kind) (string, error) {
	if err := ValidateServiceID(serviceID); err != nil {
		return "", err
	}
	if root == "" {
		return "", errors.New("日志根目录未配置")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	p := filepath.Join(absRoot, serviceID, kind.fileName())

	rel, err := filepath.Rel(absRoot, p)
	if err != nil {
		return "", ErrPathEscape
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", ErrPathEscape
	}

	// 目标已存在时再看真实路径，防止 serviceID 目录被换成指向外部的符号链接。
	if real, err := filepath.EvalSymlinks(p); err == nil {
		realRel, relErr := filepath.Rel(absRoot, real)
		if relErr != nil || realRel == ".." ||
			strings.HasPrefix(realRel, ".."+string(filepath.Separator)) {
			return "", ErrPathEscape
		}
	}
	return p, nil
}

// Limits 读取上限。
const (
	// DefaultLimit 默认返回条数。
	DefaultLimit = 200
	// MaxLimit 单次最多返回条数。
	MaxLimit = 2000
	// DefaultMaxBytes 默认只读文件末尾这么多字节。
	DefaultMaxBytes int64 = 4 << 20
	// MaxMaxBytes 单次读取字节上限（防止调用方把上限调成 0 或极大）。
	MaxMaxBytes int64 = 16 << 20
)

// ReadOptions 读取/过滤选项。
type ReadOptions struct {
	// Keyword 关键字（不区分大小写，子串匹配整行）。
	Keyword string
	// Level 级别下限：error > warn > info。空表示不过滤。
	Level string
	// Limit 返回条数上限（取最后 N 条）。
	Limit int
	// MaxBytes 读取的尾部字节数上限。
	MaxBytes int64
}

// Normalize 补齐默认值并夹紧上限。
func (o ReadOptions) Normalize() ReadOptions {
	if o.Limit <= 0 {
		o.Limit = DefaultLimit
	}
	if o.Limit > MaxLimit {
		o.Limit = MaxLimit
	}
	if o.MaxBytes <= 0 {
		o.MaxBytes = DefaultMaxBytes
	}
	if o.MaxBytes > MaxMaxBytes {
		o.MaxBytes = MaxMaxBytes
	}
	o.Level = strings.ToLower(strings.TrimSpace(o.Level))
	switch o.Level {
	case "error", "warn", "info":
	default:
		o.Level = ""
	}
	return o
}

// Entry 一条日志。
type Entry struct {
	// Time 解析出的时间戳；无法解析时为文件行原文对应的时间（可能为零值）。
	Time time.Time `json:"time,omitempty"`
	// Level info / warn / error。
	Level string `json:"level"`
	// RequestID 请求 ID（新模板写入，历史日志为空）。
	RequestID string `json:"requestId,omitempty"`
	// Client 客户端地址。
	Client string `json:"client,omitempty"`
	// Method / URI / Status 仅访问日志有值。
	Method string `json:"method,omitempty"`
	URI    string `json:"uri,omitempty"`
	Status int    `json:"status,omitempty"`
	// Message 供前端直接显示的摘要。
	Message string `json:"message"`
	// Raw 原始行，便于复制排查。
	Raw string `json:"raw"`
}

// Result 一次读取的结果。
type Result struct {
	// Path 实际读取的文件（已校验）。
	Path string `json:"path"`
	// Kind access / error。
	Kind string `json:"kind"`
	// Entries 按时间正序（旧 → 新）。
	Entries []Entry `json:"entries"`
	// Scanned 本次实际解析的行数。
	Scanned int `json:"scanned"`
	// Matched 过滤后命中的行数（可能大于 len(Entries)，因为只保留最后 Limit 条）。
	Matched int `json:"matched"`
	// Truncated 文件大于 MaxBytes，只读取了尾部。
	Truncated bool `json:"truncated"`
	// BytesRead 实际读取字节数。
	BytesRead int64 `json:"bytesRead"`
	// Size 文件当前大小。
	Size int64 `json:"size"`
	// ModTime 文件修改时间。
	ModTime time.Time `json:"modTime"`
}

// ReadFile 读取日志文件尾部并按条件过滤。
//
// 文件不存在时返回空结果而不是错误：服务还没启动过就会这样，
// 对使用方来说"没有日志"和"文件不存在"是同一件事。
func ReadFile(path string, kind Kind, opt ReadOptions) (*Result, error) {
	opt = opt.Normalize()

	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &Result{Path: path, Kind: string(kind), Entries: []Entry{}}, nil
		}
		return nil, err
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := st.Size()

	readFrom := int64(0)
	truncated := false
	if size > opt.MaxBytes {
		readFrom = size - opt.MaxBytes
		truncated = true
	}

	buf := make([]byte, size-readFrom)
	if len(buf) > 0 {
		if _, err := f.ReadAt(buf, readFrom); err != nil {
			return nil, err
		}
	}

	data := string(buf)
	// 从文件中间开始读时，第一行大概率是被截断的半行，必须丢掉。
	if readFrom > 0 {
		if idx := strings.IndexByte(data, '\n'); idx >= 0 {
			data = data[idx+1:]
		} else {
			data = ""
		}
	}

	lines := splitLines(data)
	res := &Result{
		Path:      path,
		Kind:      string(kind),
		Scanned:   len(lines),
		Truncated: truncated,
		BytesRead: int64(len(buf)),
		Size:      size,
		ModTime:   st.ModTime(),
	}

	// 只保留最后 Limit 条命中项：用环形截断而不是先全存再切，
	// 日志行数可能上万，没必要为了一屏显示全留在内存里。
	kept := make([]Entry, 0, opt.Limit)
	for i := range lines {
		e := parseEntry(lines[i], kind)
		if !opt.match(e) {
			continue
		}
		res.Matched++
		if len(kept) == opt.Limit {
			copy(kept, kept[1:])
			kept[len(kept)-1] = e
			continue
		}
		kept = append(kept, e)
	}
	res.Entries = kept
	return res, nil
}

// FollowResult 一次增量读取的结果。
type FollowResult struct {
	Entries []Entry `json:"entries"`
	// Offset 下次读取的起始偏移。
	Offset int64 `json:"offset"`
	// Rotated 文件变小（被轮转/重建），调用方应提示"日志已轮转"。
	Rotated bool `json:"rotated"`
	// Size 当前文件大小。
	Size int64 `json:"size"`
}

// ReadSince 读取 offset 之后新增的完整行。
//
// 用于 SSE 跟随：只发增量，不重复发已经推过的内容。
// 不完整的最后一行会留到下次（offset 只推进到最后一个换行符之后），
// 否则一条日志会被拆成两半推送。
func ReadSince(path string, offset int64, kind Kind, opt ReadOptions) (*FollowResult, error) {
	opt = opt.Normalize()

	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &FollowResult{Entries: []Entry{}, Offset: 0}, nil
		}
		return nil, err
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := st.Size()

	rotated := false
	if size < offset {
		// 文件被轮转或清空：从头发，并让调用方提示一次。
		rotated = true
		offset = 0
		if size == 0 {
			return &FollowResult{Entries: []Entry{}, Rotated: true, Size: size}, nil
		}
	}

	if size == offset {
		return &FollowResult{Entries: []Entry{}, Offset: offset, Size: size}, nil
	}

	n := size - offset
	if n > opt.MaxBytes {
		// 增量过大（长时间没有客户端在读）：只取尾部，并推进 offset 到当前末尾。
		offset = size - opt.MaxBytes
		n = opt.MaxBytes
	}

	buf := make([]byte, n)
	if _, err := f.ReadAt(buf, offset); err != nil {
		return nil, err
	}

	data := string(buf)
	// 只消费到最后一个换行符；剩余的半行下次再读。
	cut := strings.LastIndexByte(data, '\n')
	if cut < 0 {
		return &FollowResult{Entries: []Entry{}, Offset: offset, Size: size}, nil
	}
	complete := data[:cut+1]
	newOffset := offset + int64(len(complete))

	res := &FollowResult{Offset: newOffset, Size: size, Rotated: rotated}
	for _, line := range splitLines(complete) {
		e := parseEntry(line, kind)
		if opt.match(e) {
			res.Entries = append(res.Entries, e)
		}
	}
	return res, nil
}

// splitLines 按 \n 切分并去掉 \r 与空行。
func splitLines(data string) []string {
	raw := strings.Split(data, "\n")
	out := make([]string, 0, len(raw))
	for _, ln := range raw {
		ln = strings.TrimSuffix(ln, "\r")
		if strings.TrimSpace(ln) == "" {
			continue
		}
		out = append(out, ln)
	}
	return out
}

// match 判断是否命中过滤条件。
func (o ReadOptions) match(e Entry) bool {
	if o.Keyword != "" && !strings.Contains(strings.ToLower(e.Raw), strings.ToLower(o.Keyword)) {
		return false
	}
	if o.Level == "" {
		return true
	}
	rank := map[string]int{"info": 0, "warn": 1, "error": 2}
	return rank[e.Level] >= rank[o.Level]
}

// ---------- 解析 ----------

// jsonLog 新模板输出的 JSON 行。
type jsonLog struct {
	Time      string      `json:"time"`
	Level     string      `json:"level"`
	RequestID string      `json:"request_id"`
	Client    string      `json:"client"`
	Remote    string      `json:"remote_addr"`
	Method    string      `json:"method"`
	URI       string      `json:"uri"`
	Request   string      `json:"request"`
	Status    int         `json:"status"`
	Message   string      `json:"message"`
	Msg       string      `json:"msg"`
	Upstream  string      `json:"upstream"`
	Extra     interface{} `json:"-"`
}

var (
	// nginx error.log 级别标记：2024/01/02 15:04:05 [error] 123#0: ...
	errorLevelPattern = regexp.MustCompile(`\[(emerg|alert|crit|error|warn|notice|info|debug)\]`)
	// combined 访问日志里的状态码："GET /x HTTP/1.1" 200 123
	accessStatusPattern = regexp.MustCompile(`"\s+(\d{3})\s+\d+`)
	// 文本日志开头的本地时间
	textTimePattern = regexp.MustCompile(`^(\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2})`)
)

// parseEntry 解析一行日志。
//
// 先试 JSON（新模板），失败则按 nginx 文本格式尽力提取。
// 解析失败也不丢行：Raw 始终保留，Message 退化为整行。
func parseEntry(line string, kind Kind) Entry {
	e := Entry{Raw: line, Message: line, Level: "info"}

	if strings.HasPrefix(strings.TrimSpace(line), "{") {
		var j jsonLog
		if err := json.Unmarshal([]byte(line), &j); err == nil {
			e.RequestID = j.RequestID
			e.Client = firstNonEmpty(j.Client, j.Remote)
			e.Method = j.Method
			e.URI = j.URI
			if e.URI == "" {
				e.URI = j.Request
			}
			e.Status = j.Status
			e.Time = parseJSONTime(j.Time)
			e.Level = normalizeLevel(j.Level)
			if e.Level == "" {
				e.Level = levelFromStatus(e.Status)
			}
			msg := firstNonEmpty(j.Message, j.Msg)
			if msg == "" {
				msg = buildAccessMessage(e, j.Upstream)
			}
			if msg != "" {
				e.Message = msg
			}
			return e
		}
		// 形似 JSON 但解析失败（例如 upstream 返回的错误体）：
		// 继续走文本解析，不要整行丢弃。
	}

	if m := errorLevelPattern.FindStringSubmatch(line); m != nil {
		e.Level = normalizeLevel(m[1])
	}
	if e.Level == "" || e.Level == "info" {
		if kind == KindError {
			if strings.Contains(line, " error ") || strings.Contains(line, " failed") {
				e.Level = "error"
			}
		}
	}
	if e.Level == "" {
		e.Level = "info"
	}

	if m := textTimePattern.FindStringSubmatch(line); m != nil {
		if ts, err := time.ParseInLocation("2006/01/02 15:04:05", m[1], time.Local); err == nil {
			e.Time = ts
		}
	}

	// nginx 文本错误日志没有状态码；访问日志（combined）有。
	if e.Status == 0 {
		if m := accessStatusPattern.FindStringSubmatch(line); m != nil {
			fmt.Sscanf(m[1], "%d", &e.Status)
		}
	}
	if kind == KindAccess {
		if e.Level == "info" {
			e.Level = levelFromStatus(e.Status)
		}
	}
	return e
}

// buildAccessMessage 把 JSON 访问日志拼成人类可读的一行。
func buildAccessMessage(e Entry, upstream string) string {
	var b strings.Builder
	if e.Method != "" {
		b.WriteString(e.Method)
		b.WriteByte(' ')
	}
	b.WriteString(e.URI)
	if e.Status != 0 {
		fmt.Fprintf(&b, " → %d", e.Status)
	}
	if upstream != "" {
		fmt.Fprintf(&b, " (upstream %s)", upstream)
	}
	return strings.TrimSpace(b.String())
}

func levelFromStatus(status int) string {
	switch {
	case status >= 500:
		return "error"
	case status >= 400:
		return "warn"
	default:
		return "info"
	}
}

// normalizeLevel 把各种来源的级别名收敛成 info/warn/error。
func normalizeLevel(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "error", "err", "emerg", "alert", "crit", "critical", "fatal":
		return "error"
	case "warn", "warning":
		return "warn"
	case "info", "notice", "debug", "trace":
		return "info"
	default:
		return ""
	}
}

func parseJSONTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05-07:00",
		"2006/01/02 15:04:05",
	}
	for _, l := range layouts {
		if ts, err := time.ParseInLocation(l, s, time.Local); err == nil {
			return ts
		}
	}
	return time.Time{}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// ---------- 目录枚举 ----------

// File 一个服务的日志文件概况。
type File struct {
	// ServiceID 服务 ID（目录名）。
	ServiceID string `json:"serviceId"`
	// Kind access / error。
	Kind string `json:"kind"`
	// Size 字节数。
	Size int64 `json:"size"`
	// ModTime 最后写入时间。
	ModTime time.Time `json:"modTime"`
}

// List 枚举根目录下所有服务的日志文件。
//
// 不存在或不可读时返回空列表：前端据此显示"暂无日志"，
// 而不是弹一个错误框。
func List(root string) []File {
	entries, err := os.ReadDir(root)
	if err != nil {
		return []File{}
	}
	out := make([]File, 0, len(entries)*2)
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		id := ent.Name()
		if ValidateServiceID(id) != nil {
			continue
		}
		for _, kind := range []Kind{KindAccess, KindError} {
			p := filepath.Join(root, id, kind.fileName())
			st, err := os.Stat(p)
			if err != nil || st.IsDir() {
				continue
			}
			out = append(out, File{
				ServiceID: id,
				Kind:      string(kind),
				Size:      st.Size(),
				ModTime:   st.ModTime(),
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ServiceID != out[j].ServiceID {
			return out[i].ServiceID < out[j].ServiceID
		}
		return out[i].Kind < out[j].Kind
	})
	return out
}
