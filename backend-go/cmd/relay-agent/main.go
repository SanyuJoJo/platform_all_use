// relay-agent 是部署在内网的轻量 Relay Agent（MVP：TCP connect 探测）。
//
// 认证：Export Token（scope 必须包含 relay_agent）。
// 用法：
//
//	relay-agent --server https://platform:8443 --token <token> --agent-id rly_xxx
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/ssh"
	"golang.org/x/net/html"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"

	"backend-go/internal/protoauth"
)

const version = "0.1.0"

// agentCapabilities 声明本 Agent 支持的任务类型，供平台自动调度匹配。
var agentCapabilities = []string{
	"tcp_connect", "tcp_banner", "tcp_scan", "udp_probe", "udp_scan", "syn_scan",
	"icmp_ping", "icmp_sweep", "tls_probe", "protocol_probe", "http_get", "http_fetch",
	"crawl_site", "ssh_auth", "mysql_auth", "postgres_auth", "redis_auth", "smb_auth", "rdp_auth",
	"tcp_tunnel",
}

type relayTask struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	TargetHost  string `json:"target_host"`
	TargetPort  int    `json:"target_port"`
	TargetURL   string `json:"target_url"`
	RequestJSON string `json:"request_json"`
	Secret      string `json:"secret"`
}

type apiResp struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func main() {
	server := flag.String("server", "http://127.0.0.1:8000", "平台地址，例如 https://192.168.56.14:8443")
	token := flag.String("token", "", "Export Token（scope=relay_agent）")
	agentID := flag.String("agent-id", "", "Relay Agent ID（rly_...）")
	interval := flag.Duration("interval", 3*time.Second, "无任务时的轮询间隔")
	tunnelEnabled := flag.Bool("tunnel", true, "启用 TCP 隧道（完整双向字节流）")
	maxStreams := flag.Int("max-streams", 64, "单隧道最大并发流")
	insecure := flag.Bool("insecure", true, "允许自签名 HTTPS 证书")
	flag.Parse()
	if *token == "" || *agentID == "" {
		fmt.Fprintln(os.Stderr, "--token 和 --agent-id 必填")
		os.Exit(2)
	}
	client := &http.Client{Timeout: 25 * time.Second}
	tr := &http.Transport{TLSClientConfig: tlsConfig(*insecure)}
	client.Transport = tr
	base := *server
	for len(base) > 0 && base[len(base)-1] == '/' {
		base = base[:len(base)-1]
	}
	fmt.Printf("relay-agent %s started, server=%s agent=%s\n", version, base, *agentID)
	if *tunnelEnabled {
		go tunnelLoop(base, *token, *agentID, *insecure, *maxStreams)
	}
	for {
		task, err := poll(client, base, *token, *agentID)
		if err != nil {
			fmt.Fprintf(os.Stderr, "poll: %v\n", err)
			time.Sleep(*interval)
			continue
		}
		if task == nil {
			time.Sleep(*interval)
			continue
		}
		fmt.Printf("task %s %s %s:%d\n", task.ID, task.Kind, task.TargetHost, task.TargetPort)
		status, result, errText := execute(*task)
		if err := report(client, base, *token, *agentID, task.ID, status, result, errText); err != nil {
			fmt.Fprintf(os.Stderr, "report: %v\n", err)
		}
	}
}

func tlsConfig(insecure bool) *tls.Config {
	return &tls.Config{InsecureSkipVerify: insecure}
}

func poll(client *http.Client, base, token, agentID string) (*relayTask, error) {
	body, _ := json.Marshal(map[string]any{"agent_id": agentID, "version": version, "capabilities": agentCapabilities})
	resp, err := doJSON(client, "POST", base+"/api/v1/pentest/relay/agent/poll", token, body)
	if err != nil {
		return nil, err
	}
	if resp.Code != 0 {
		return nil, fmt.Errorf("%s", resp.Message)
	}
	var data struct {
		Task *relayTask `json:"task"`
	}
	if err := json.Unmarshal(resp.Data, &data); err != nil {
		return nil, err
	}
	return data.Task, nil
}

func report(client *http.Client, base, token, agentID, taskID, status string, result map[string]any, errText string) error {
	body, _ := json.Marshal(map[string]any{
		"agent_id": agentID, "task_id": taskID, "status": status,
		"result": result, "error": errText,
	})
	resp, err := doJSON(client, "POST", base+"/api/v1/pentest/relay/agent/result", token, body)
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	return nil
}

func doJSON(client *http.Client, method, url, token string, body []byte) (*apiResp, error) {
	req, err := http.NewRequest(method, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var out apiResp
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("http %d: %s", res.StatusCode, truncate(string(raw), 200))
	}
	if res.StatusCode >= 400 {
		return &out, nil
	}
	return &out, nil
}

func execute(task relayTask) (string, map[string]any, string) {
	switch task.Kind {
	case "tcp_connect":
		return executeTCP(task)
	case "tcp_banner":
		return executeTCPBanner(task)
	case "tcp_scan":
		return executeTCPScan(task)
	case "udp_scan":
		return executeUDPScan(task)
	case "syn_scan":
		return executeSYNScan(task)
	case "tls_probe":
		return executeTLSProbe(task)
	case "protocol_probe":
		return executeProtocolProbe(task)
	case "ssh_auth":
		return executeSSHAuth(task)
	case "postgres_auth":
		return executePostgresAuth(task)
	case "redis_auth":
		return executeRedisAuth(task)
	case "mysql_auth":
		return executeMySQLAuth(task)
	case "smb_auth":
		return executeSMBAuth(task)
	case "rdp_auth":
		return executeRDPAuth(task)
	case "http_get":
		return executeHTTPGet(task)
	case "http_fetch":
		return executeHTTPFetch(task)
	case "crawl_site":
		return executeCrawlSite(task)
	case "udp_probe":
		return executeUDP(task)
	case "icmp_ping":
		return executeICMP(task)
	case "icmp_sweep":
		return executeICMPSweep(task)
	default:
		return "error", nil, "unsupported task kind: " + task.Kind
	}
}

func executeTCP(task relayTask) (string, map[string]any, string) {
	addr := net.JoinHostPort(task.TargetHost, strconv.Itoa(task.TargetPort))
	start := time.Now()
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return "done", map[string]any{"open": false, "latency_ms": latency, "error": err.Error()}, ""
	}
	_ = conn.Close()
	return "done", map[string]any{"open": true, "latency_ms": latency}, ""
}

func executeTCPBanner(task relayTask) (string, map[string]any, string) {
	addr := net.JoinHostPort(task.TargetHost, strconv.Itoa(task.TargetPort))
	start := time.Now()
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return "done", map[string]any{"open": false, "latency_ms": time.Since(start).Milliseconds(), "error": err.Error()}, ""
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 8192)
	n, err := conn.Read(buf)
	latency := time.Since(start).Milliseconds()
	if err != nil && n == 0 {
		return "done", map[string]any{"open": true, "latency_ms": latency, "banner": "", "error": err.Error()}, ""
	}
	data := buf[:n]
	sum := sha256.Sum256(data)
	preview := strings.Map(func(r rune) rune {
		if r >= 32 && r < 127 || r == '\n' || r == '\r' || r == '\t' {
			return r
		}
		return '.'
	}, string(data))
	if len(preview) > 512 {
		preview = preview[:512]
	}
	return "done", map[string]any{
		"open": true, "latency_ms": latency, "bytes": len(data),
		"banner": preview, "banner_sha256": fmt.Sprintf("%x", sum),
	}, ""
}

func executeHTTPGet(task relayTask) (string, map[string]any, string) {
	target := task.TargetURL
	if target == "" {
		var req struct {
			URL string `json:"url"`
		}
		_ = json.Unmarshal([]byte(task.RequestJSON), &req)
		target = req.URL
	}
	if target == "" {
		return "error", nil, "missing target url"
	}
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		return "done", map[string]any{"ok": false, "error": err.Error()}, ""
	}
	req.Header.Set("User-Agent", "PentestPlatform-Relay/0.1 (authorized-testing)")
	start := time.Now()
	resp, err := client.Do(req)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return "done", map[string]any{"ok": false, "latency_ms": latency, "error": err.Error()}, ""
	}
	defer resp.Body.Close()
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if readErr != nil && len(data) == 0 {
		return "done", map[string]any{"ok": false, "status_code": resp.StatusCode, "latency_ms": latency, "error": readErr.Error()}, ""
	}
	sum := sha256.Sum256(data)
	preview := strings.Map(func(r rune) rune {
		if r >= 32 && r < 127 || r == '\n' || r == '\r' || r == '\t' {
			return r
		}
		return '.'
	}, string(data))
	if len(preview) > 512 {
		preview = preview[:512]
	}
	headers := map[string]string{
		"server":         resp.Header.Get("Server"),
		"content_type":   resp.Header.Get("Content-Type"),
		"content_length": resp.Header.Get("Content-Length"),
		"location":       resp.Header.Get("Location"),
	}
	result := map[string]any{
		"ok": true, "status_code": resp.StatusCode, "latency_ms": latency,
		"content_type": resp.Header.Get("Content-Type"), "body_bytes": len(data),
		"body_sha256": fmt.Sprintf("%x", sum), "body_preview": preview,
		"headers": headers,
	}
	return "done", result, ""
}

func executeTLSProbe(task relayTask) (string, map[string]any, string) {
	addr := net.JoinHostPort(task.TargetHost, strconv.Itoa(task.TargetPort))
	start := time.Now()
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return "done", map[string]any{"ok": false, "latency_ms": time.Since(start).Milliseconds(), "error": err.Error()}, ""
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(8 * time.Second))
	tlsConn := tls.Client(conn, &tls.Config{
		InsecureSkipVerify: true,
		ServerName:         task.TargetHost,
		NextProtos:         []string{"h2", "http/1.1"},
	})
	if err := tlsConn.Handshake(); err != nil {
		return "done", map[string]any{"ok": false, "latency_ms": time.Since(start).Milliseconds(), "error": err.Error()}, ""
	}
	state := tlsConn.ConnectionState()
	result := map[string]any{
		"ok": true, "latency_ms": time.Since(start).Milliseconds(),
		"tls_version":  tlsVersionLabel(state.Version),
		"cipher_suite": tls.CipherSuiteName(state.CipherSuite),
		"alpn":         state.NegotiatedProtocol,
	}
	if len(state.PeerCertificates) > 0 {
		cert := state.PeerCertificates[0]
		result["subject"] = cert.Subject.String()
		result["issuer"] = cert.Issuer.String()
		result["not_before"] = cert.NotBefore.Format(time.RFC3339)
		result["not_after"] = cert.NotAfter.Format(time.RFC3339)
		result["self_signed"] = cert.Issuer.String() == cert.Subject.String()
		result["expired"] = time.Now().After(cert.NotAfter)
		if len(cert.DNSNames) > 0 {
			result["dns_names"] = cert.DNSNames
		}
	}
	return "done", result, ""
}

func tlsVersionLabel(v uint16) string {
	switch v {
	case tls.VersionTLS10:
		return "TLS 1.0"
	case tls.VersionTLS11:
		return "TLS 1.1"
	case tls.VersionTLS12:
		return "TLS 1.2"
	case tls.VersionTLS13:
		return "TLS 1.3"
	default:
		return fmt.Sprintf("0x%04x", v)
	}
}

func executeSSHAuth(task relayTask) (string, map[string]any, string) {
	var creds struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.Unmarshal([]byte(task.Secret), &creds); err != nil || creds.Username == "" || creds.Password == "" {
		return "error", nil, "invalid ssh_auth credentials"
	}
	addr := net.JoinHostPort(task.TargetHost, strconv.Itoa(task.TargetPort))
	start := time.Now()
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return "done", map[string]any{"ok": false, "latency_ms": time.Since(start).Milliseconds(), "error": err.Error()}, ""
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(8 * time.Second))
	cfg := &ssh.ClientConfig{
		User:            creds.Username,
		Auth:            []ssh.AuthMethod{ssh.Password(creds.Password)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         8 * time.Second,
	}
	client, _, _, err := ssh.NewClientConn(conn, addr, cfg)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		msg := strings.ToLower(err.Error())
		lock := strings.Contains(msg, "too many") || strings.Contains(msg, "locked")
		return "done", map[string]any{
			"ok": false, "latency_ms": latency, "error": err.Error(),
			"lock_signal":   lock,
			"username_mask": maskRelayUsername(creds.Username),
			"secret_length": len(creds.Password),
			"strength":      relayPasswordStrength(creds.Password),
		}, ""
	}
	_ = client.Close()
	return "done", map[string]any{
		"ok": true, "latency_ms": latency,
		"username_mask": maskRelayUsername(creds.Username),
		"secret_length": len(creds.Password),
		"strength":      relayPasswordStrength(creds.Password),
	}, ""
}

func executePostgresAuth(task relayTask) (string, map[string]any, string) {
	var creds struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.Unmarshal([]byte(task.Secret), &creds); err != nil || creds.Username == "" || creds.Password == "" {
		return "error", nil, "invalid postgres_auth credentials"
	}
	addr := net.JoinHostPort(task.TargetHost, strconv.Itoa(task.TargetPort))
	dsn := fmt.Sprintf("postgres://%s:%s@%s/postgres?sslmode=prefer&connect_timeout=5",
		url.QueryEscape(creds.Username), url.QueryEscape(creds.Password), addr)
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return "done", map[string]any{"ok": false, "error": err.Error()}, ""
	}
	cfg.DialFunc = func(ctx context.Context, network, address string) (net.Conn, error) {
		return net.DialTimeout(network, address, 5*time.Second)
	}
	start := time.Now()
	conn, err := pgx.ConnectConfig(context.Background(), cfg)
	latency := time.Since(start).Milliseconds()
	result := map[string]any{
		"ok": err == nil, "latency_ms": latency,
		"username_mask": maskRelayUsername(creds.Username),
		"secret_length": len(creds.Password), "strength": relayPasswordStrength(creds.Password),
	}
	if err != nil {
		result["error"] = err.Error()
		result["lock_signal"] = strings.Contains(strings.ToLower(err.Error()), "too many") ||
			strings.Contains(strings.ToLower(err.Error()), "locked")
		return "done", result, ""
	}
	_ = conn.Close(context.Background())
	return "done", result, ""
}

func executeRedisAuth(task relayTask) (string, map[string]any, string) {
	var creds struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.Unmarshal([]byte(task.Secret), &creds); err != nil || creds.Password == "" {
		return "error", nil, "invalid redis_auth credentials"
	}
	addr := net.JoinHostPort(task.TargetHost, strconv.Itoa(task.TargetPort))
	start := time.Now()
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return "done", map[string]any{"ok": false, "latency_ms": time.Since(start).Milliseconds(), "error": err.Error()}, ""
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	args := []string{"AUTH", creds.Password}
	if strings.TrimSpace(creds.Username) != "" {
		args = []string{"AUTH", creds.Username, creds.Password}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "*%d\r\n", len(args))
	for _, a := range args {
		fmt.Fprintf(&b, "$%d\r\n%s\r\n", len(a), a)
	}
	if _, err := io.WriteString(conn, b.String()); err != nil {
		return "done", map[string]any{"ok": false, "error": err.Error()}, ""
	}
	buf := make([]byte, 1024)
	n, err := conn.Read(buf)
	latency := time.Since(start).Milliseconds()
	if err != nil && n == 0 {
		return "done", map[string]any{"ok": false, "latency_ms": latency, "error": err.Error()}, ""
	}
	reply := strings.TrimSpace(string(buf[:n]))
	result := map[string]any{
		"ok": strings.HasPrefix(reply, "+OK"), "latency_ms": latency,
		"reply":         sanitizePreview(reply, 200),
		"username_mask": maskRelayUsername(creds.Username),
		"secret_length": len(creds.Password), "strength": relayPasswordStrength(creds.Password),
	}
	return "done", result, ""
}

func executeMySQLAuth(task relayTask) (string, map[string]any, string) {
	var creds struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.Unmarshal([]byte(task.Secret), &creds); err != nil || creds.Username == "" || creds.Password == "" {
		return "error", nil, "invalid mysql_auth credentials"
	}
	addr := net.JoinHostPort(task.TargetHost, strconv.Itoa(task.TargetPort))
	start := time.Now()
	res, err := protoauth.MySQL(context.Background(), relayDial, addr, creds.Username, creds.Password)
	return relayAuthResult("mysql", addr, creds.Username, creds.Password, res, err, start)
}

func executeSMBAuth(task relayTask) (string, map[string]any, string) {
	var creds struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.Unmarshal([]byte(task.Secret), &creds); err != nil || creds.Username == "" || creds.Password == "" {
		return "error", nil, "invalid smb_auth credentials"
	}
	addr := net.JoinHostPort(task.TargetHost, strconv.Itoa(task.TargetPort))
	user, domain := protoauth.SplitDomainUser(creds.Username)
	start := time.Now()
	res, err := protoauth.SMB(context.Background(), relayDial, addr, user, creds.Password, domain)
	return relayAuthResult("smb", addr, creds.Username, creds.Password, res, err, start)
}

func executeRDPAuth(task relayTask) (string, map[string]any, string) {
	var creds struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.Unmarshal([]byte(task.Secret), &creds); err != nil || creds.Username == "" || creds.Password == "" {
		return "error", nil, "invalid rdp_auth credentials"
	}
	addr := net.JoinHostPort(task.TargetHost, strconv.Itoa(task.TargetPort))
	user, domain := protoauth.SplitDomainUser(creds.Username)
	start := time.Now()
	res, err := protoauth.RDP(context.Background(), relayDial, addr, user, creds.Password, domain)
	return relayAuthResult("rdp", addr, creds.Username, creds.Password, res, err, start)
}

func relayDial(ctx context.Context, network, addr string) (net.Conn, error) {
	d := net.Dialer{Timeout: 5 * time.Second}
	return d.DialContext(ctx, network, addr)
}

func relayAuthResult(protocol, addr, user, pass string, res protoauth.AuthResult, err error, start time.Time) (string, map[string]any, string) {
	result := map[string]any{
		"ok":            res.OK,
		"protocol":      protocol,
		"latency_ms":    time.Since(start).Milliseconds(),
		"username_mask": maskRelayUsername(user),
		"secret_length": len(pass),
		"strength":      relayPasswordStrength(pass),
		"lock_signal":   res.Lock,
	}
	if err != nil {
		result["error"] = err.Error()
	}
	return "done", result, ""
}

func maskRelayUsername(s string) string {
	s, _ = protoauth.SplitDomainUser(s)
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if len(s) <= 2 {
		return strings.Repeat("*", len(s))
	}
	return s[:2] + "***"
}

func relayPasswordStrength(s string) string {
	if len(s) >= 12 {
		return "strong_length"
	}
	if len(s) >= 8 {
		return "medium_length"
	}
	return "weak_length"
}

func executeProtocolProbe(task relayTask) (string, map[string]any, string) {
	var req struct {
		Protocol string `json:"protocol"`
	}
	_ = json.Unmarshal([]byte(task.RequestJSON), &req)
	proto := strings.ToLower(strings.TrimSpace(req.Protocol))
	addr := net.JoinHostPort(task.TargetHost, strconv.Itoa(task.TargetPort))
	start := time.Now()
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return "done", map[string]any{"protocol": proto, "ok": false, "latency_ms": time.Since(start).Milliseconds(), "error": err.Error()}, ""
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	result := map[string]any{"protocol": proto, "ok": true}
	switch proto {
	case "ssh", "ftp", "smtp":
		buf := make([]byte, 4096)
		n, err := conn.Read(buf)
		if err != nil && n == 0 {
			result["ok"] = false
			result["error"] = err.Error()
		} else {
			result["banner"] = sanitizePreview(string(buf[:n]), 512)
			result["bytes"] = n
		}
	case "mysql":
		head := make([]byte, 4)
		if _, err := io.ReadFull(conn, head); err != nil {
			result["ok"] = false
			result["error"] = err.Error()
			break
		}
		length := int(head[0]) | int(head[1])<<8 | int(head[2])<<16
		if length <= 0 || length > 65535 {
			result["ok"] = false
			result["error"] = "invalid mysql packet length"
			break
		}
		payload := make([]byte, length)
		if _, err := io.ReadFull(conn, payload); err != nil {
			result["ok"] = false
			result["error"] = err.Error()
			break
		}
		if len(payload) > 1 {
			pos := 1
			end := pos
			for end < len(payload) && payload[end] != 0 {
				end++
			}
			result["server_version"] = string(payload[pos:end])
			text := string(payload)
			for _, plugin := range []string{"caching_sha2_password", "mysql_native_password", "sha256_password"} {
				if strings.Contains(text, plugin) {
					result["auth_plugin"] = plugin
					break
				}
			}
		}
	case "redis":
		if _, err := conn.Write([]byte("*1\r\n$4\r\nPING\r\n")); err != nil {
			result["ok"] = false
			result["error"] = err.Error()
			break
		}
		buf := make([]byte, 1024)
		n, err := conn.Read(buf)
		if err != nil && n == 0 {
			result["ok"] = false
			result["error"] = err.Error()
			break
		}
		line := strings.TrimSpace(string(buf[:n]))
		result["reply"] = sanitizePreview(line, 200)
		if strings.HasPrefix(line, "+PONG") {
			result["auth_required"] = false
		} else if strings.HasPrefix(line, "-NOAUTH") || strings.Contains(strings.ToUpper(line), "AUTH") {
			result["auth_required"] = true
		}
	case "postgres":
		// PostgreSQL SSLRequest
		if _, err := conn.Write([]byte{0x00, 0x00, 0x00, 0x08, 0x04, 0xd2, 0x16, 0x2f}); err != nil {
			result["ok"] = false
			result["error"] = err.Error()
			break
		}
		buf := make([]byte, 1)
		if _, err := io.ReadFull(conn, buf); err != nil {
			result["ok"] = false
			result["error"] = err.Error()
			break
		}
		result["ssl_supported"] = buf[0] == 'S'
	default:
		result["ok"] = false
		result["error"] = "unsupported protocol"
	}
	result["latency_ms"] = time.Since(start).Milliseconds()
	return "done", result, ""
}

func sanitizePreview(s string, limit int) string {
	s = strings.Map(func(r rune) rune {
		if r >= 32 && r < 127 || r == '\n' || r == '\r' || r == '\t' {
			return r
		}
		return '.'
	}, s)
	if len(s) > limit {
		s = s[:limit]
	}
	return s
}

func executeHTTPFetch(task relayTask) (string, map[string]any, string) {
	target := task.TargetURL
	var payload struct {
		URL    string `json:"url"`
		Origin string `json:"origin"`
	}
	_ = json.Unmarshal([]byte(task.RequestJSON), &payload)
	if target == "" {
		target = payload.URL
	}
	if target == "" {
		return "error", nil, "missing target url"
	}
	client := &http.Client{
		Timeout: 12 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		return "done", map[string]any{"ok": false, "error": err.Error()}, ""
	}
	req.Header.Set("User-Agent", "PentestPlatform-Relay/0.1 (authorized-testing)")
	if strings.TrimSpace(payload.Origin) != "" {
		req.Header.Set("Origin", payload.Origin)
	}
	start := time.Now()
	resp, err := client.Do(req)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return "done", map[string]any{"ok": false, "latency_ms": latency, "error": err.Error()}, ""
	}
	defer resp.Body.Close()
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if readErr != nil && len(data) == 0 {
		return "done", map[string]any{"ok": false, "status_code": resp.StatusCode, "error": readErr.Error()}, ""
	}
	sum := sha256.Sum256(data)
	title, links := parseHTMLDocument(target, data)
	headers := map[string]string{
		"content_security_policy":          resp.Header.Get("Content-Security-Policy"),
		"x_frame_options":                  resp.Header.Get("X-Frame-Options"),
		"x_content_type_options":           resp.Header.Get("X-Content-Type-Options"),
		"referrer_policy":                  resp.Header.Get("Referrer-Policy"),
		"strict_transport_security":        resp.Header.Get("Strict-Transport-Security"),
		"server":                           resp.Header.Get("Server"),
		"access_control_allow_origin":      resp.Header.Get("Access-Control-Allow-Origin"),
		"access_control_allow_credentials": resp.Header.Get("Access-Control-Allow-Credentials"),
	}
	cookies := make([]map[string]any, 0)
	for _, c := range resp.Cookies() {
		cookies = append(cookies, map[string]any{
			"secure": c.Secure, "httponly": c.HttpOnly, "samesite": c.SameSite,
		})
	}
	result := map[string]any{
		"ok": true, "status_code": resp.StatusCode, "latency_ms": latency,
		"content_type": resp.Header.Get("Content-Type"), "server": resp.Header.Get("Server"),
		"body_bytes": len(data), "body_sha256": fmt.Sprintf("%x", sum),
		"title": title, "links": links, "headers": headers, "cookies": cookies,
		"body_preview": sanitizePreview(string(data), 4096),
	}
	return "done", result, ""
}

func parseHTMLDocument(baseURL string, body []byte) (string, []string) {
	base, _ := url.Parse(baseURL)
	title := ""
	links := make([]string, 0)
	seen := map[string]struct{}{}
	z := html.NewTokenizer(bytes.NewReader(body))
	inTitle := false
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		switch tt {
		case html.StartTagToken:
			name, hasAttr := z.TagName()
			tag := strings.ToLower(string(name))
			if tag == "title" {
				inTitle = true
			}
			if hasAttr {
				for {
					key, val, more := z.TagAttr()
					if string(key) == "href" || string(key) == "src" {
						u, err := url.Parse(strings.TrimSpace(string(val)))
						if err == nil && base != nil {
							abs := base.ResolveReference(u)
							if (abs.Scheme == "http" || abs.Scheme == "https") && abs.Host != "" {
								s := abs.String()
								if _, ok := seen[s]; !ok && len(links) < 100 {
									seen[s] = struct{}{}
									links = append(links, s)
								}
							}
						}
					}
					if !more {
						break
					}
				}
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			if strings.ToLower(string(name)) == "title" {
				inTitle = false
			}
		case html.TextToken:
			if inTitle {
				title += string(z.Text())
			}
		}
	}
	title = strings.Join(strings.Fields(title), " ")
	if len(title) > 300 {
		title = title[:300]
	}
	return title, links
}

func executeCrawlSite(task relayTask) (string, map[string]any, string) {
	var req struct {
		SeedURL  string `json:"url"`
		MaxPages int    `json:"max_pages"`
		MaxDepth int    `json:"max_depth"`
	}
	_ = json.Unmarshal([]byte(task.RequestJSON), &req)
	seed := strings.TrimSpace(req.SeedURL)
	if seed == "" {
		seed = task.TargetURL
	}
	if seed == "" {
		return "error", nil, "missing crawl seed url"
	}
	if req.MaxPages <= 0 || req.MaxPages > 200 {
		req.MaxPages = 50
	}
	if req.MaxDepth <= 0 || req.MaxDepth > 3 {
		req.MaxDepth = 2
	}
	seedURL, err := url.Parse(seed)
	if err != nil || seedURL.Host == "" {
		return "error", nil, "invalid crawl seed url"
	}
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	type crawlPage struct {
		URL         string   `json:"url"`
		StatusCode  int      `json:"status_code"`
		Title       string   `json:"title"`
		ContentType string   `json:"content_type"`
		Server      string   `json:"server"`
		Links       []string `json:"links"`
	}
	type item struct {
		url   string
		depth int
	}
	queue := []item{{url: seed, depth: 0}}
	visited := map[string]struct{}{}
	pages := make([]crawlPage, 0)
	totalLinks := 0
	host := seedURL.Hostname()
	for len(queue) > 0 && len(pages) < req.MaxPages {
		cur := queue[0]
		queue = queue[1:]
		norm := strings.TrimSuffix(cur.url, "#")
		if _, ok := visited[norm]; ok {
			continue
		}
		visited[norm] = struct{}{}
		httpReq, err := http.NewRequest(http.MethodGet, cur.url, nil)
		if err != nil {
			continue
		}
		httpReq.Header.Set("User-Agent", "PentestPlatform-Relay/0.1 (authorized-testing)")
		resp, err := client.Do(httpReq)
		if err != nil {
			continue
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		title, links := parseHTMLDocument(cur.url, data)
		sameHost := make([]string, 0, len(links))
		for _, link := range links {
			u, err := url.Parse(link)
			if err != nil || !strings.EqualFold(u.Hostname(), host) {
				continue
			}
			sameHost = append(sameHost, link)
			if totalLinks < 1000 {
				totalLinks++
				if cur.depth < req.MaxDepth {
					queue = append(queue, item{url: link, depth: cur.depth + 1})
				}
			}
		}
		pages = append(pages, crawlPage{
			URL: cur.url, StatusCode: resp.StatusCode, Title: title,
			ContentType: resp.Header.Get("Content-Type"), Server: resp.Header.Get("Server"),
			Links: sameHost,
		})
	}
	return "done", map[string]any{"ok": true, "seed": seed, "pages": pages}, ""
}

func executeTCPScan(task relayTask) (string, map[string]any, string) {
	var req struct {
		Ports         []int `json:"ports"`
		ScanTimeoutMS int   `json:"scan_timeout_ms"`
	}
	if err := json.Unmarshal([]byte(task.RequestJSON), &req); err != nil || len(req.Ports) == 0 {
		return "error", nil, "invalid tcp_scan request"
	}
	timeout := time.Duration(req.ScanTimeoutMS) * time.Millisecond
	if timeout <= 0 || timeout > 10*time.Second {
		timeout = 1200 * time.Millisecond
	}
	type openPort struct {
		Port      int   `json:"port"`
		LatencyMS int64 `json:"latency_ms"`
	}
	var mu sync.Mutex
	open := make([]openPort, 0)
	sem := make(chan struct{}, 64)
	var wg sync.WaitGroup
	for _, port := range req.Ports {
		if port <= 0 || port > 65535 {
			continue
		}
		wg.Add(1)
		go func(port int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			addr := net.JoinHostPort(task.TargetHost, strconv.Itoa(port))
			start := time.Now()
			conn, err := net.DialTimeout("tcp", addr, timeout)
			if err != nil {
				return
			}
			_ = conn.Close()
			mu.Lock()
			open = append(open, openPort{Port: port, LatencyMS: time.Since(start).Milliseconds()})
			mu.Unlock()
		}(port)
	}
	wg.Wait()
	sort.Slice(open, func(i, j int) bool { return open[i].Port < open[j].Port })
	return "done", map[string]any{
		"scanned": len(req.Ports), "open_ports": open,
	}, ""
}

func executeSYNScan(task relayTask) (string, map[string]any, string) {
	nmap, err := exec.LookPath("nmap")
	if err != nil {
		return "error", nil, "nmap not installed on relay agent host"
	}
	var req struct {
		Ports []int `json:"ports"`
	}
	if err := json.Unmarshal([]byte(task.RequestJSON), &req); err != nil || len(req.Ports) == 0 {
		return "error", nil, "invalid syn_scan request"
	}
	portParts := make([]string, 0, len(req.Ports))
	for _, p := range req.Ports {
		if p > 0 && p <= 65535 {
			portParts = append(portParts, strconv.Itoa(p))
		}
	}
	if len(portParts) == 0 {
		return "error", nil, "empty syn_scan ports"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, nmap, "-sS", "-n", "-Pn", "-T4",
		"--max-retries", "1", "--host-timeout", "120s", "-p", strings.Join(portParts, ","), "-oG", "-", task.TargetHost)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "done", map[string]any{"ok": false, "error": err.Error(), "output": sanitizePreview(string(out), 300)}, ""
	}
	type openPort struct {
		Port      int `json:"port"`
		LatencyMS int `json:"latency_ms"`
	}
	open := make([]openPort, 0)
	for _, line := range strings.Split(string(out), "\n") {
		if !strings.Contains(line, "Ports:") {
			continue
		}
		fields := strings.Split(line, "\t")
		for _, f := range fields {
			if !strings.HasPrefix(f, "Ports:") {
				continue
			}
			for _, item := range strings.Split(strings.TrimPrefix(f, "Ports:"), ",") {
				parts := strings.Split(strings.TrimSpace(item), "/")
				if len(parts) < 2 || parts[1] != "open" {
					continue
				}
				if p, err := strconv.Atoi(parts[0]); err == nil {
					open = append(open, openPort{Port: p})
				}
			}
		}
	}
	sort.Slice(open, func(i, j int) bool { return open[i].Port < open[j].Port })
	return "done", map[string]any{
		"ok": true, "scanned": len(portParts), "open_ports": open,
	}, ""
}

func executeUDPScan(task relayTask) (string, map[string]any, string) {
	var req struct {
		Ports []int `json:"ports"`
	}
	if err := json.Unmarshal([]byte(task.RequestJSON), &req); err != nil || len(req.Ports) == 0 {
		return "error", nil, "invalid udp_scan request"
	}
	type udpOpen struct {
		Port        int   `json:"port"`
		LatencyMS   int64 `json:"latency_ms"`
		ResponseLen int   `json:"response_len"`
	}
	var mu sync.Mutex
	open := make([]udpOpen, 0)
	closed := make([]int, 0)
	sem := make(chan struct{}, 32)
	var wg sync.WaitGroup
	for _, port := range req.Ports {
		if port <= 0 || port > 65535 {
			continue
		}
		wg.Add(1)
		go func(port int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			addr := net.JoinHostPort(task.TargetHost, strconv.Itoa(port))
			start := time.Now()
			conn, err := net.DialTimeout("udp", addr, 2*time.Second)
			if err != nil {
				return
			}
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(800 * time.Millisecond))
			if _, err := conn.Write([]byte("pentest-probe\n")); err != nil {
				return
			}
			buf := make([]byte, 2048)
			n, err := conn.Read(buf)
			if err != nil {
				if strings.Contains(strings.ToLower(err.Error()), "connection refused") {
					mu.Lock()
					closed = append(closed, port)
					mu.Unlock()
				}
				return
			}
			mu.Lock()
			open = append(open, udpOpen{Port: port, LatencyMS: time.Since(start).Milliseconds(), ResponseLen: n})
			mu.Unlock()
		}(port)
	}
	wg.Wait()
	sort.Slice(open, func(i, j int) bool { return open[i].Port < open[j].Port })
	sort.Ints(closed)
	return "done", map[string]any{
		"scanned": len(req.Ports), "responded_ports": open, "closed_ports": closed,
	}, ""
}

func executeUDP(task relayTask) (string, map[string]any, string) {
	addr := net.JoinHostPort(task.TargetHost, strconv.Itoa(task.TargetPort))
	start := time.Now()
	conn, err := net.DialTimeout("udp", addr, 5*time.Second)
	if err != nil {
		return "done", map[string]any{"responded": false, "error": err.Error()}, ""
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := conn.Write([]byte("pentest-probe\n")); err != nil {
		return "done", map[string]any{"responded": false, "error": err.Error()}, ""
	}
	buf := make([]byte, 2048)
	n, err := conn.Read(buf)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return "done", map[string]any{"responded": false, "latency_ms": latency, "error": err.Error()}, ""
	}
	return "done", map[string]any{"responded": true, "latency_ms": latency, "response_len": n}, ""
}

func executeICMP(task relayTask) (string, map[string]any, string) {
	ok, latency, err := pingICMP(task.TargetHost)
	if err != nil {
		return "done", map[string]any{"reachable": false, "latency_ms": latency, "error": err.Error()}, ""
	}
	return "done", map[string]any{"reachable": ok, "latency_ms": latency}, ""
}

func executeICMPSweep(task relayTask) (string, map[string]any, string) {
	var req struct {
		Hosts []string `json:"hosts"`
	}
	if err := json.Unmarshal([]byte(task.RequestJSON), &req); err != nil || len(req.Hosts) == 0 {
		return "error", nil, "invalid icmp_sweep request"
	}
	type aliveHost struct {
		Host      string `json:"host"`
		LatencyMS int64  `json:"latency_ms"`
	}
	var mu sync.Mutex
	alive := make([]aliveHost, 0)
	sem := make(chan struct{}, 16)
	var wg sync.WaitGroup
	for _, host := range req.Hosts {
		host = strings.TrimSpace(host)
		if host == "" {
			continue
		}
		wg.Add(1)
		go func(host string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ok, latency, _ := pingICMP(host)
			if ok {
				mu.Lock()
				alive = append(alive, aliveHost{Host: host, LatencyMS: latency})
				mu.Unlock()
			}
		}(host)
	}
	wg.Wait()
	sort.Slice(alive, func(i, j int) bool { return alive[i].Host < alive[j].Host })
	return "done", map[string]any{"scanned": len(req.Hosts), "alive_hosts": alive}, ""
}

func pingICMP(host string) (bool, int64, error) {
	dst, err := net.ResolveIPAddr("ip4", host)
	if err != nil {
		return false, 0, err
	}
	conn, err := icmp.ListenPacket("ip4:icmp", "0.0.0.0")
	if err != nil {
		conn, err = icmp.ListenPacket("udp4", "0.0.0.0")
	}
	if err != nil {
		return false, 0, err
	}
	defer conn.Close()
	msg := icmp.Message{
		Type: ipv4.ICMPTypeEcho, Code: 0,
		Body: &icmp.Echo{ID: os.Getpid() & 0xffff, Seq: 1, Data: []byte("pentest-probe")},
	}
	raw, err := msg.Marshal(nil)
	if err != nil {
		return false, 0, err
	}
	start := time.Now()
	if _, err := conn.WriteTo(raw, dst); err != nil {
		return false, 0, err
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 1500)
	for {
		n, _, err := conn.ReadFrom(buf)
		if err != nil {
			return false, time.Since(start).Milliseconds(), err
		}
		reply, err := icmp.ParseMessage(1, buf[:n])
		if err != nil {
			continue
		}
		if reply.Type == ipv4.ICMPTypeEchoReply {
			return true, time.Since(start).Milliseconds(), nil
		}
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
