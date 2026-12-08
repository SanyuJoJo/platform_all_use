package relaytunnel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

const (
	streamIdleTimeout   = 10 * time.Minute
	streamMaxBytes      = 128 << 20
	sessionJanitorEvery = 30 * time.Second
	maxOpenTimeout      = 15 * time.Second
)

// ErrSessionClosed 隧道已关闭。
var ErrSessionClosed = errors.New("relay tunnel 已关闭")

// DialFunc 由 Agent 侧注入的目标建连函数。
type DialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// Limits 隧道资源限制。
type Limits struct {
	MaxStreams     int
	OpensPerSecond int
}

func normalizeLimits(l Limits) Limits {
	if l.MaxStreams <= 0 {
		l.MaxStreams = MaxStreams
	}
	if l.OpensPerSecond <= 0 {
		l.OpensPerSecond = 200
	}
	return l
}

// Session 一条已升级的隧道连接。
type Session struct {
	conn       net.Conn
	isServer   bool
	dial       DialFunc
	maxStreams int
	openRate   int

	rateMu      sync.Mutex
	rateStart   time.Time
	rateCount   int
	statRateLim atomic.Uint64

	writeMu sync.Mutex

	mu       sync.Mutex
	streams  map[uint32]*Stream  // 平台侧
	conns    map[uint32]net.Conn // Agent 侧
	isClosed bool

	nextID uint32

	resolveMu   sync.Mutex
	resolves    map[uint32]chan resolveResult
	resolveNext uint32

	closed    chan struct{}
	closeOnce sync.Once
	onClose   func()

	created time.Time

	statOpenAttempts atomic.Uint64
	statOpenFailures atomic.Uint64
	statBytesIn      atomic.Uint64
	statBytesOut     atomic.Uint64
}

func newSession(conn net.Conn, isServer bool, dial DialFunc, limits Limits) *Session {
	if dial == nil {
		dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
			d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
			return d.DialContext(ctx, network, addr)
		}
	}
	limits = normalizeLimits(limits)
	return &Session{
		conn:       conn,
		isServer:   isServer,
		dial:       dial,
		maxStreams: limits.MaxStreams,
		openRate:   limits.OpensPerSecond,
		streams:    make(map[uint32]*Stream),
		conns:      make(map[uint32]net.Conn),
		resolves:   make(map[uint32]chan resolveResult),
		closed:     make(chan struct{}),
		created:    time.Now(),
		rateStart:  time.Now(),
	}
}

// NewServerSession 平台侧会话（发起 OPEN）。
func NewServerSession(conn net.Conn) *Session {
	return NewServerSessionWithLimits(conn, Limits{})
}

// NewServerSessionWithLimits 平台侧会话，可指定资源限制。
func NewServerSessionWithLimits(conn net.Conn, limits Limits) *Session {
	s := newSession(conn, true, nil, limits)
	go s.readLoop()
	go s.janitor()
	return s
}

// NewClientSession Agent 侧会话（接受 OPEN 并建连目标）。
func NewClientSession(conn net.Conn, dial DialFunc) *Session {
	return NewClientSessionWithLimits(conn, dial, Limits{})
}

// NewClientSessionWithLimits Agent 侧会话，可指定并发流限制。
func NewClientSessionWithLimits(conn net.Conn, dial DialFunc, limits Limits) *Session {
	s := newSession(conn, false, dial, limits)
	go s.readLoop()
	go s.janitor()
	return s
}

// Done 隧道关闭时关闭。
func (s *Session) Done() <-chan struct{} { return s.closed }

// OpenStreams 当前活跃流数量（用于按负载选择隧道）。
func (s *Session) OpenStreams() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.streams)
}

// Stats 隧道运行指标。
type Stats struct {
	UptimeSeconds  int64  `json:"uptime_seconds"`
	Streams        int    `json:"streams"`
	MaxStreams     int    `json:"max_streams"`
	OpensPerSecond int    `json:"opens_per_second"`
	OpenAttempts   uint64 `json:"open_attempts"`
	OpenFailures   uint64 `json:"open_failures"`
	RateLimited    uint64 `json:"rate_limited"`
	BytesIn        uint64 `json:"bytes_in"`
	BytesOut       uint64 `json:"bytes_out"`
}

// Stats 返回当前隧道指标。
func (s *Session) Stats() Stats {
	return Stats{
		UptimeSeconds:  int64(time.Since(s.created).Seconds()),
		Streams:        s.OpenStreams(),
		MaxStreams:     s.maxStreams,
		OpensPerSecond: s.openRate,
		OpenAttempts:   s.statOpenAttempts.Load(),
		OpenFailures:   s.statOpenFailures.Load(),
		RateLimited:    s.statRateLim.Load(),
		BytesIn:        s.statBytesIn.Load(),
		BytesOut:       s.statBytesOut.Load(),
	}
}

func (s *Session) allowOpen(now time.Time) bool {
	if s.openRate <= 0 {
		return true
	}
	s.rateMu.Lock()
	defer s.rateMu.Unlock()
	if now.Sub(s.rateStart) >= time.Second {
		s.rateStart = now
		s.rateCount = 0
	}
	if s.rateCount >= s.openRate {
		s.statRateLim.Add(1)
		return false
	}
	s.rateCount++
	return true
}

// SetOnClose 注册关闭回调。
func (s *Session) SetOnClose(fn func()) { s.onClose = fn }

// Close 主动关闭隧道。
func (s *Session) Close() error {
	s.shutdown()
	return nil
}

// Open 平台侧打开一条到目标的 TCP 流。
func (s *Session) Open(ctx context.Context, host string, port int) (*Stream, error) {
	return s.OpenWithChain(ctx, host, port, nil)
}

// OpenWithChain 打开流时可指定 Agent 侧代理链。
func (s *Session) OpenWithChain(ctx context.Context, host string, port int, chain []ProxyHop) (out *Stream, err error) {
	s.statOpenAttempts.Add(1)
	defer func() {
		if err != nil {
			s.statOpenFailures.Add(1)
		}
	}()
	if !s.isServer {
		return nil, fmt.Errorf("只有平台侧可以打开流")
	}
	if host == "" || port <= 0 || port > 65535 {
		return nil, fmt.Errorf("目标地址非法")
	}
	if len(chain) > maxChainHops {
		return nil, fmt.Errorf("代理链最多 %d 跳", maxChainHops)
	}
	if !s.allowOpen(time.Now()) {
		return nil, fmt.Errorf("隧道打开速率超限（%d/s）", s.openRate)
	}
	id := atomic.AddUint32(&s.nextID, 1)
	st := &Stream{
		id:     id,
		sess:   s,
		data:   make(chan []byte, 32),
		eof:    make(chan struct{}),
		done:   make(chan struct{}),
		openCh: make(chan error, 1),
	}
	st.touch()

	s.mu.Lock()
	if s.isClosed {
		s.mu.Unlock()
		return nil, ErrSessionClosed
	}
	if len(s.streams) >= s.maxStreams {
		s.mu.Unlock()
		return nil, fmt.Errorf("隧道并发流已达上限 %d", s.maxStreams)
	}
	s.streams[id] = st
	s.mu.Unlock()

	payload, _ := json.Marshal(OpenRequest{Host: host, Port: port, Chain: chain})
	if err := s.writeFrame(Frame{Type: FrameOpen, Stream: id, Payload: payload}); err != nil {
		s.removeStream(id)
		st.closeDone()
		return nil, err
	}

	timer := time.NewTimer(maxOpenTimeout)
	defer timer.Stop()
	select {
	case openErr := <-st.openCh:
		if openErr != nil {
			s.removeStream(id)
			_ = s.writeFrame(Frame{Type: FrameReset, Stream: id})
			st.closeDone()
			return nil, openErr
		}
		return st, nil
	case <-ctx.Done():
		s.removeStream(id)
		_ = s.writeFrame(Frame{Type: FrameReset, Stream: id})
		st.closeDone()
		return nil, ctx.Err()
	case <-timer.C:
		s.removeStream(id)
		_ = s.writeFrame(Frame{Type: FrameReset, Stream: id})
		st.closeDone()
		return nil, fmt.Errorf("打开隧道流超时")
	case <-s.closed:
		return nil, ErrSessionClosed
	}
}

func (s *Session) writeFrame(f Frame) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	select {
	case <-s.closed:
		return ErrSessionClosed
	default:
	}
	return WriteFrame(s.conn, f)
}

func (s *Session) readLoop() {
	defer s.shutdown()
	for {
		f, err := ReadFrame(s.conn)
		if err != nil {
			return
		}
		switch f.Type {
		case FrameOpen:
			if s.isServer {
				_ = s.writeFrame(Frame{Type: FrameReset, Stream: f.Stream})
				continue
			}
			go s.acceptOpen(f)
		case FrameOpenOK:
			s.resolveOpen(f.Stream, nil)
		case FrameOpenErr:
			s.resolveOpen(f.Stream, fmt.Errorf("%s", truncateText(string(f.Payload), 300)))
		case FrameData:
			if s.isServer {
				s.statBytesIn.Add(uint64(len(f.Payload)))
				s.deliver(f.Stream, f.Payload)
			} else {
				s.forward(f.Stream, f.Payload)
			}
		case FrameCloseWrite:
			if s.isServer {
				if st := s.getStream(f.Stream); st != nil {
					st.closeEOF()
				}
			} else {
				s.halfClose(f.Stream)
			}
		case FrameReset:
			if s.isServer {
				if st := s.getStream(f.Stream); st != nil {
					s.removeStream(f.Stream)
					st.closeDone()
				}
			} else {
				s.closeConn(f.Stream)
			}
		case FramePing:
			_ = s.writeFrame(Frame{Type: FramePong})
		case FramePong:
			// keepalive 应答
		case FrameResolve:
			if s.isServer {
				continue
			}
			go s.acceptResolve(f)
		case FrameResolveOK:
			var resp ResolveResponse
			if err := json.Unmarshal(f.Payload, &resp); err != nil {
				s.finishResolve(f.Stream, ResolveResponse{}, err)
			} else {
				s.finishResolve(f.Stream, resp, nil)
			}
		case FrameResolveErr:
			s.finishResolve(f.Stream, ResolveResponse{}, fmt.Errorf("%s", truncateText(string(f.Payload), 300)))
		}
	}
}

func (s *Session) shutdown() {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.isClosed = true
		streams := make([]*Stream, 0, len(s.streams))
		for id, st := range s.streams {
			streams = append(streams, st)
			delete(s.streams, id)
		}
		conns := make([]net.Conn, 0, len(s.conns))
		for id, c := range s.conns {
			conns = append(conns, c)
			delete(s.conns, id)
		}
		s.mu.Unlock()

		s.resolveMu.Lock()
		resolves := s.resolves
		s.resolves = make(map[uint32]chan resolveResult)
		s.resolveMu.Unlock()

		close(s.closed)
		_ = s.conn.Close()
		for _, st := range streams {
			st.closeDone()
		}
		for _, c := range conns {
			_ = c.Close()
		}
		for _, ch := range resolves {
			select {
			case ch <- resolveResult{err: ErrSessionClosed}:
			default:
			}
		}
		if s.onClose != nil {
			go s.onClose()
		}
	})
}

// ---- DNS ----

type resolveResult struct {
	resp ResolveResponse
	err  error
}

// Resolve 通过 Agent 所在网络解析域名。
func (s *Session) Resolve(ctx context.Context, host string) ([]net.IP, error) {
	resp, err := s.doResolve(ctx, ResolveRequest{Host: host})
	if err != nil {
		return nil, err
	}
	out := make([]net.IP, 0, len(resp.IPs))
	for _, raw := range resp.IPs {
		if ip := net.ParseIP(raw); ip != nil {
			out = append(out, ip)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("隧道 DNS 无结果")
	}
	return out, nil
}

// LookupCNAME 通过 Agent 所在网络解析 CNAME。
func (s *Session) LookupCNAME(ctx context.Context, host string) (string, error) {
	resp, err := s.doResolve(ctx, ResolveRequest{Host: host, CNAME: true})
	if err != nil {
		return "", err
	}
	return resp.CNAME, nil
}

func (s *Session) doResolve(ctx context.Context, req ResolveRequest) (ResolveResponse, error) {
	if !s.isServer {
		return ResolveResponse{}, fmt.Errorf("只有平台侧可以发起 DNS 请求")
	}
	id := atomic.AddUint32(&s.resolveNext, 1)
	ch := make(chan resolveResult, 1)
	s.resolveMu.Lock()
	s.resolves[id] = ch
	s.resolveMu.Unlock()

	payload, _ := json.Marshal(req)
	if err := s.writeFrame(Frame{Type: FrameResolve, Stream: id, Payload: payload}); err != nil {
		s.dropResolve(id)
		return ResolveResponse{}, err
	}
	timer := time.NewTimer(maxOpenTimeout)
	defer timer.Stop()
	select {
	case r := <-ch:
		return r.resp, r.err
	case <-ctx.Done():
		s.dropResolve(id)
		return ResolveResponse{}, ctx.Err()
	case <-timer.C:
		s.dropResolve(id)
		return ResolveResponse{}, fmt.Errorf("隧道 DNS 超时")
	case <-s.closed:
		return ResolveResponse{}, ErrSessionClosed
	}
}

func (s *Session) dropResolve(id uint32) {
	s.resolveMu.Lock()
	delete(s.resolves, id)
	s.resolveMu.Unlock()
}

func (s *Session) finishResolve(id uint32, resp ResolveResponse, err error) {
	s.resolveMu.Lock()
	ch := s.resolves[id]
	delete(s.resolves, id)
	s.resolveMu.Unlock()
	if ch == nil {
		return
	}
	select {
	case ch <- resolveResult{resp: resp, err: err}:
	default:
	}
}

func (s *Session) acceptResolve(f Frame) {
	var req ResolveRequest
	if err := json.Unmarshal(f.Payload, &req); err != nil || req.Host == "" {
		_ = s.writeFrame(Frame{Type: FrameResolveErr, Stream: f.Stream, Payload: []byte("非法的 DNS 请求")})
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp := ResolveResponse{}
	var err error
	if req.CNAME {
		resp.CNAME, err = net.DefaultResolver.LookupCNAME(ctx, req.Host)
	} else {
		var addrs []net.IPAddr
		addrs, err = net.DefaultResolver.LookupIPAddr(ctx, req.Host)
		for _, a := range addrs {
			if a.IP != nil {
				resp.IPs = append(resp.IPs, a.IP.String())
			}
		}
	}
	if err != nil {
		_ = s.writeFrame(Frame{Type: FrameResolveErr, Stream: f.Stream, Payload: []byte(truncateText(err.Error(), 300))})
		return
	}
	payload, _ := json.Marshal(resp)
	_ = s.writeFrame(Frame{Type: FrameResolveOK, Stream: f.Stream, Payload: payload})
}

func (s *Session) getStream(id uint32) *Stream {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.streams[id]
}

func (s *Session) removeStream(id uint32) {
	s.mu.Lock()
	delete(s.streams, id)
	s.mu.Unlock()
}

func (s *Session) resolveOpen(id uint32, err error) {
	select {
	case <-s.closed:
		return
	default:
	}
	st := s.getStream(id)
	if st == nil {
		return
	}
	select {
	case st.openCh <- err:
	default:
	}
}

func (s *Session) deliver(id uint32, payload []byte) {
	st := s.getStream(id)
	if st == nil {
		return
	}
	if !st.push(payload) {
		_ = s.writeFrame(Frame{Type: FrameReset, Stream: id})
	}
}

// ---- Agent 侧 ----

func (s *Session) acceptOpen(f Frame) {
	var req OpenRequest
	if err := json.Unmarshal(f.Payload, &req); err != nil || req.Host == "" || req.Port <= 0 || req.Port > 65535 {
		_ = s.writeFrame(Frame{Type: FrameOpenErr, Stream: f.Stream, Payload: []byte("非法的打开请求")})
		return
	}
	s.mu.Lock()
	if s.isClosed {
		s.mu.Unlock()
		return
	}
	if _, exists := s.conns[f.Stream]; exists {
		s.mu.Unlock()
		_ = s.writeFrame(Frame{Type: FrameReset, Stream: f.Stream})
		return
	}
	if len(s.conns) >= s.maxStreams {
		s.mu.Unlock()
		_ = s.writeFrame(Frame{Type: FrameOpenErr, Stream: f.Stream, Payload: []byte("隧道并发流已达上限")})
		return
	}
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	var conn net.Conn
	var err error
	if len(req.Chain) > 0 {
		conn, err = DialViaChain(ctx, s.dial, req.Chain, req.Addr())
	} else {
		conn, err = s.dial(ctx, "tcp", req.Addr())
	}
	cancel()
	if err != nil {
		_ = s.writeFrame(Frame{Type: FrameOpenErr, Stream: f.Stream, Payload: []byte(truncateText(err.Error(), 300))})
		return
	}
	s.mu.Lock()
	if s.isClosed {
		s.mu.Unlock()
		_ = conn.Close()
		return
	}
	s.conns[f.Stream] = conn
	s.mu.Unlock()
	if err := s.writeFrame(Frame{Type: FrameOpenOK, Stream: f.Stream}); err != nil {
		s.closeConn(f.Stream)
		return
	}
	go s.pipeFromTarget(f.Stream, conn)
}

func (s *Session) pipeFromTarget(id uint32, conn net.Conn) {
	defer s.closeConn(id)
	buf := make([]byte, MaxPayload)
	var total int64
	for {
		n, err := conn.Read(buf)
		if n > 0 {
			total += int64(n)
			if total > streamMaxBytes {
				_ = s.writeFrame(Frame{Type: FrameReset, Stream: id, Payload: []byte("单流流量超过上限")})
				return
			}
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			if werr := s.writeFrame(Frame{Type: FrameData, Stream: id, Payload: chunk}); werr != nil {
				return
			}
		}
		if err != nil {
			if err == io.EOF {
				_ = s.writeFrame(Frame{Type: FrameCloseWrite, Stream: id})
			} else {
				_ = s.writeFrame(Frame{Type: FrameReset, Stream: id})
			}
			return
		}
	}
}

func (s *Session) forward(id uint32, payload []byte) {
	s.mu.Lock()
	conn := s.conns[id]
	s.mu.Unlock()
	if conn == nil || len(payload) == 0 {
		return
	}
	_ = conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
	_, err := conn.Write(payload)
	_ = conn.SetWriteDeadline(time.Time{})
	if err != nil {
		s.closeConn(id)
		_ = s.writeFrame(Frame{Type: FrameReset, Stream: id})
	}
}

func (s *Session) halfClose(id uint32) {
	s.mu.Lock()
	conn := s.conns[id]
	s.mu.Unlock()
	if conn == nil {
		return
	}
	if cw, ok := conn.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
}

func (s *Session) closeConn(id uint32) {
	s.mu.Lock()
	conn := s.conns[id]
	delete(s.conns, id)
	s.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
}

func (s *Session) janitor() {
	ticker := time.NewTicker(sessionJanitorEvery)
	defer ticker.Stop()
	for {
		select {
		case <-s.closed:
			return
		case <-ticker.C:
			if s.isServer {
				_ = s.writeFrame(Frame{Type: FramePing})
			}
			cutoff := time.Now().Add(-streamIdleTimeout).UnixNano()
			if s.isServer {
				var idle []uint32
				s.mu.Lock()
				for id, st := range s.streams {
					if st.lastActive.Load() < cutoff {
						idle = append(idle, id)
					}
				}
				s.mu.Unlock()
				for _, id := range idle {
					if st := s.getStream(id); st != nil {
						s.removeStream(id)
						st.closeDone()
						_ = s.writeFrame(Frame{Type: FrameReset, Stream: id})
					}
				}
			}
		}
	}
}

// ---- Stream（平台侧 net.Conn） ----

// Stream 平台侧隧道流，实现 net.Conn。
type Stream struct {
	id   uint32
	sess *Session

	data   chan []byte
	eof    chan struct{}
	done   chan struct{}
	openCh chan error

	eofOnce  sync.Once
	doneOnce sync.Once
	readBuf  []byte

	readDeadline  atomic.Int64
	writeDeadline atomic.Int64
	lastActive    atomic.Int64
}

func (st *Stream) touch() { st.lastActive.Store(time.Now().UnixNano()) }

func (st *Stream) closeEOF() {
	st.eofOnce.Do(func() { close(st.eof) })
}

func (st *Stream) closeDone() {
	st.doneOnce.Do(func() { close(st.done) })
}

func (st *Stream) push(payload []byte) bool {
	st.touch()
	select {
	case st.data <- payload:
		return true
	default:
		return false
	}
}

// Read 实现 net.Conn。
func (st *Stream) Read(p []byte) (int, error) {
	for {
		if len(st.readBuf) > 0 {
			n := copy(p, st.readBuf)
			st.readBuf = st.readBuf[n:]
			st.touch()
			return n, nil
		}
		// 优先消费已到达的数据，避免半关闭时丢数据。
		select {
		case b := <-st.data:
			st.readBuf = b
			continue
		default:
		}
		select {
		case <-st.done:
			return 0, io.EOF
		default:
		}
		select {
		case <-st.eof:
			// 半关闭前可能还有数据排队。
			select {
			case b := <-st.data:
				st.readBuf = b
				continue
			default:
				return 0, io.EOF
			}
		default:
		}

		var timer *time.Timer
		var timeoutCh <-chan time.Time
		if dl := st.readDeadline.Load(); dl > 0 {
			d := time.Until(time.Unix(0, dl))
			if d <= 0 {
				return 0, timeoutError{}
			}
			timer = time.NewTimer(d)
			timeoutCh = timer.C
		}

		select {
		case b, ok := <-st.data:
			if timer != nil {
				timer.Stop()
			}
			if !ok {
				return 0, io.EOF
			}
			st.readBuf = b
		case <-st.eof:
			if timer != nil {
				timer.Stop()
			}
			select {
			case b := <-st.data:
				st.readBuf = b
				continue
			default:
				return 0, io.EOF
			}
		case <-st.done:
			if timer != nil {
				timer.Stop()
			}
			return 0, io.EOF
		case <-timeoutCh:
			return 0, timeoutError{}
		}
	}
}

// Write 实现 net.Conn。
func (st *Stream) Write(p []byte) (int, error) {
	written := 0
	for len(p) > 0 {
		if dl := st.writeDeadline.Load(); dl > 0 && time.Now().After(time.Unix(0, dl)) {
			return written, timeoutError{}
		}
		select {
		case <-st.done:
			return written, io.ErrClosedPipe
		default:
		}
		n := len(p)
		if n > MaxPayload {
			n = MaxPayload
		}
		if err := st.sess.writeFrame(Frame{Type: FrameData, Stream: st.id, Payload: p[:n]}); err != nil {
			return written, err
		}
		st.sess.statBytesOut.Add(uint64(n))
		written += n
		p = p[n:]
		st.touch()
	}
	return written, nil
}

// Close 实现 net.Conn。
func (st *Stream) Close() error {
	st.sess.removeStream(st.id)
	_ = st.sess.writeFrame(Frame{Type: FrameReset, Stream: st.id})
	st.closeDone()
	return nil
}

// LocalAddr 实现 net.Conn。
func (st *Stream) LocalAddr() net.Addr { return tunnelAddr{} }

// RemoteAddr 实现 net.Conn。
func (st *Stream) RemoteAddr() net.Addr { return tunnelAddr{} }

// SetDeadline 实现 net.Conn。
func (st *Stream) SetDeadline(t time.Time) error {
	st.SetReadDeadline(t)
	return st.SetWriteDeadline(t)
}

// SetReadDeadline 实现 net.Conn。
func (st *Stream) SetReadDeadline(t time.Time) error {
	if t.IsZero() {
		st.readDeadline.Store(0)
	} else {
		st.readDeadline.Store(t.UnixNano())
	}
	return nil
}

// SetWriteDeadline 实现 net.Conn。
func (st *Stream) SetWriteDeadline(t time.Time) error {
	if t.IsZero() {
		st.writeDeadline.Store(0)
	} else {
		st.writeDeadline.Store(t.UnixNano())
	}
	return nil
}

type tunnelAddr struct{}

func (tunnelAddr) Network() string { return "relay-tunnel" }
func (tunnelAddr) String() string  { return "relay-tunnel" }

type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

func truncateText(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max]
}
