package license

import (
	"backend-go/internal/exception"
	"backend-go/internal/middleware"
	"backend-go/internal/response"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
	"io"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"
)

// Handler License 管理路由处理器。
type Handler struct {
	svc *Service
	// vendorTools 仅厂商签发环境启用 parse-request 等厂商工具。
	vendorTools bool
}

// NewHandler 创建 License 管理路由处理器。
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// EnableVendorTools 启用仅厂商使用的工具路由。
//
// 客户构建没有厂商私钥，main 会在私钥缺失时保持关闭，
// 使 parse-request 等厂商接口返回 404 而不是暴露给客户。
func (h *Handler) EnableVendorTools(enabled bool) {
	h.vendorTools = enabled
}

// RegisterRoutes 注册 License 管理路由（受保护）。
func (h *Handler) RegisterRoutes(r *gin.RouterGroup) {
	licenses := r.Group("/license")
	licenses.GET("/status", middleware.RequirePermission("license:license:view"), h.GetStatus)
	// 签发界面需要"本机机器码"来绑定授权；单独给个只读接口，
	// 避免前端为了拿机器码去解析 status（status 里刻意不含机器码）。
	licenses.GET("/machine-code", middleware.RequirePermission("license:license:view"), h.GetMachineCode)
	// 客户端下载"本机申请文件"，拿到签发端申请授权。
	licenses.GET("/machine-request", middleware.RequirePermission("license:license:view"), h.GetMachineRequest)
	if h.vendorTools {
		// 仅厂商签发环境：解析客户提交的申请串。
		licenses.POST("/parse-request", middleware.RequirePermission("license:center:manage"), h.ParseRequest)
	}
	licenses.POST("/import", middleware.RequirePermission("license:license:create"), h.Import)
	licenses.GET("/modules", middleware.RequirePermission("license:license:view"), h.GetModules)
	licenses.GET("/clock", middleware.RequirePermission("license:license:view"), h.GetClock)
}

// GetMachineRequest 生成"本机申请文件"。
//
// 文件只包含机器标识与运行环境，不包含任何密钥：
// 客户端把它交给签发端，签发端据此绑定机器码生成 .lic。
func (h *Handler) GetMachineRequest(c *gin.Context) {
	if res, err := h.svc.BuildMachineRequest(); err == nil {
		response.Success(c, res, "success")
		return
	} else {
		log.Debug().Err(err).Msg("生成密封申请失败，回退旧格式")
	}
	host, _ := os.Hostname()
	mc := GetMachineCode()

	info := map[string]interface{}{
		"type":         "plats-license-request",
		"version":      1,
		"machine_code": mc,
		"hostname":     host,
		"platform":     runtime.GOOS + "/" + runtime.GOARCH,
		"created_at":   time.Now().UTC().Format(time.RFC3339),
	}
	// 补充运行时/硬件信息：让申请文件"可读"，也便于签发端人工核对。
	if runtime.GOARCH != "" {
		info["arch"] = runtime.GOARCH
	}
	if v := os.Getenv("KERNEL_VERSION"); v != "" {
		info["kernel"] = v
	}
	hostID, _ := os.Hostname()
	_ = hostID
	if p := readProcUptime(); p != "" {
		info["uptime"] = p
	}

	// 序列化为单行字符串：k=v&k=v，值做 URL 转义。
	// 与 License 文件保持同一"单行文本"风格，客户端直接保存/复制。
	content := BuildMachineRequestString(info)
	response.Success(c, gin.H{
		"content":      content,
		"filename":     "license-request-" + mc + ".txt",
		"machine_code": mc,
		"hostname":     host,
	}, "success")
}

// readProcUptime 读取系统运行时长（尽力而为，读不到返回空）。
func readProcUptime() string {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// BuildMachineRequestString 把申请信息序列化成单行 k=v&k=v 字符串。
//
// 顺序固定（type,version,machine_code,hostname,arch,platform,uptime,created_at），
// 值做 URL 转义，保证整行不含换行/空白。末尾追加 mac=HMAC-SHA256，
// 用于让服务端检测申请串是否被篡改。
func BuildMachineRequestString(info map[string]interface{}) string {
	order := []string{"type", "version", "machine_code", "hostname", "arch",
		"platform", "uptime", "created_at"}
	parts := make([]string, 0, len(order))
	for _, k := range order {
		v, ok := info[k]
		if !ok {
			continue
		}
		parts = append(parts, k+"="+url.QueryEscape(fmt.Sprint(v)))
	}
	body := strings.Join(parts, "&")
	mac := machineRequestMAC(machineCodeFromInfo(info), body)
	return body + "&mac=" + url.QueryEscape(mac) + "\n"
}

// machineRequestMAC 计算申请串内容的 HMAC-SHA256。
//
// 密钥取 machine_code（它本身是硬件指纹），对"去掉 mac 字段后的有序 k=v&k=v"做 HMAC。
// 作用：检测申请串在传输中被手工改动（改 machine_code 之外任何字段都会校验失败）。
// 注意：真正的授权安全不依赖它，而是由服务端 SM2 签名 + machine_code 硬件指纹保证。
func machineRequestMAC(machineCode, body string) string {
	h := hmac.New(sha256.New, []byte(machineCode))
	h.Write([]byte(body))
	return hex.EncodeToString(h.Sum(nil))
}

func machineCodeFromInfo(info map[string]interface{}) string {
	if v, ok := info["machine_code"].(string); ok {
		return v
	}
	return ""
}

// ParseMachineRequestString 解析单行申请字符串，返回 map。
//
// 兼容旧 JSON：首字符是 '{' 时按 JSON 解析；否则按 k=v&k=v 解析。
// 返回的 map 中，若输入含 mac 字段，会额外写入 "integrity_ok" 表示
// HMAC 校验是否通过（用于服务端提示"申请串可能被篡改"）。
func ParseMachineRequestString(raw string) map[string]interface{} {
	trimmed := strings.TrimSpace(raw)
	out := map[string]interface{}{}
	if strings.HasPrefix(trimmed, "{") {
		if err := json.Unmarshal([]byte(trimmed), &out); err == nil {
			return out
		}
		return nil
	}
	var macVal string
	for _, pair := range strings.Split(trimmed, "&") {
		if pair == "" {
			continue
		}
		idx := strings.Index(pair, "=")
		if idx < 0 {
			continue
		}
		key := pair[:idx]
		val, err := url.QueryUnescape(pair[idx+1:])
		if err != nil {
			continue
		}
		if key == "mac" {
			macVal = val
			continue
		}
		out[key] = val
	}
	if len(out) == 0 {
		return nil
	}

	// 校验完整性：对"有序 k=v&k=v（不含 mac）"重算 HMAC。
	order := []string{"type", "version", "machine_code", "hostname", "arch",
		"platform", "uptime", "created_at"}
	reBody := make([]string, 0, len(order))
	for _, k := range order {
		v, ok := out[k]
		if !ok {
			continue
		}
		reBody = append(reBody, k+"="+url.QueryEscape(fmt.Sprint(v)))
	}
	recomputed := machineRequestMAC(machineCodeFromInfo(out), strings.Join(reBody, "&"))
	out["integrity_ok"] = macVal != "" && strings.EqualFold(recomputed, macVal)
	return out
}

// ParseRequest 解析申请串（服务端粘贴/上传），返回机器码与完整性状态。
//
// 完整性：申请串带 mac=HMAC-SHA256(machine_code, 字段内容)。
// 若字段被改或机器码被改，integrity_ok=false，前端据此提示可能被篡改。
func (h *Handler) ParseRequest(c *gin.Context) {
	var req struct {
		RequestString string `json:"request_string"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusUnprocessableEntity,
			exception.CodeValidationFail, "请求参数校验失败", err.Error())
		return
	}
	if payload, sealed, err := h.svc.ParseMachineRequest(req.RequestString); sealed {
		if err != nil {
			response.Error(c, http.StatusBadRequest,
				exception.CodeLicenseDecryptFailed, "申请文件无效或无法解密", nil)
			return
		}
		response.Success(c, gin.H{
			"format":       "plrq1",
			"machine_code": payload["machine_code"],
			"fp_version":   payload["fp_version"],
			"install_id":   payload["install_id"],
			"install_pub":  payload["install_pub"],
			"hostname":     payload["hostname"],
			"platform":     payload["platform"],
			"integrity_ok": true,
			"signature_ok": true,
			"created_at":   payload["created_at"],
		}, "success")
		return
	}
	info := ParseMachineRequestString(req.RequestString)
	if info == nil {
		response.Error(c, http.StatusBadRequest,
			exception.CodeLicenseInvalidFile, "申请串格式不正确", nil)
		return
	}
	integrityOK, _ := info["integrity_ok"].(bool)
	response.Success(c, gin.H{
		"format":       "request-v2",
		"machine_code": info["machine_code"],
		"hostname":     info["hostname"],
		"integrity_ok": integrityOK,
	}, "success")
}

func (h *Handler) GetMachineCode(c *gin.Context) {
	response.Success(c, gin.H{"machine_code": h.svc.CurrentMachineCode()}, "success")
}

// GetStatus 获取 License 状态。
func (h *Handler) GetStatus(c *gin.Context) {
	data, err := h.svc.GetLicenseStatus()
	if err != nil {
		handleError(c, err)
		return
	}
	response.Success(c, data, "success")
}

// GetModules 获取模块授权状态。
func (h *Handler) GetModules(c *gin.Context) {
	data, err := h.svc.GetModuleAuthorization()
	if err != nil {
		handleError(c, err)
		return
	}
	response.Success(c, data, "success")
}

// GetClock 获取授权时钟诊断信息（不含密钥与内部路径）。
func (h *Handler) GetClock(c *gin.Context) {
	response.Success(c, h.svc.GetClockState(), "success")
}

// Import 导入 License（multipart/form-data）。
//
// 支持：
//   - license_file：.lic / .json 文件（≤ 1MB）；
//   - activation_code：在线激活码（≤ 255 位）。
//
// 二者二选一。
func (h *Handler) Import(c *gin.Context) {
	operatorID, operatorName, ok := currentOperator(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized,
			exception.CodeAuthUnauthorized, "未认证", nil)
		return
	}
	var fileContent []byte
	file, err := c.FormFile("license_file")
	if err == nil && file != nil {
		if file.Size > LicenseFileMaxSize {
			response.Error(c, http.StatusBadRequest,
				exception.CodeLicenseInvalidFile, "License 文件超过大小上限", nil)
			return
		}
		// 扩展名校验
		lower := strings.ToLower(file.Filename)
		extOK := false
		for _, ext := range LicenseFileExtensions {
			if strings.HasSuffix(lower, ext) {
				extOK = true
				break
			}
		}
		if !extOK {
			response.Error(c, http.StatusBadRequest,
				exception.CodeLicenseInvalidFile,
				"License 文件扩展名无效，仅支持 .plic / .lic / .json", nil)
			return
		}
		f, err := file.Open()
		if err != nil {
			response.Error(c, http.StatusInternalServerError,
				exception.CodeInternalError, "读取上传文件失败", nil)
			return
		}
		defer f.Close()
		fileContent, err = io.ReadAll(io.LimitReader(f, LicenseFileMaxSize+1))
		if err != nil {
			response.Error(c, http.StatusInternalServerError,
				exception.CodeInternalError, "读取上传文件失败", nil)
			return
		}
		if int64(len(fileContent)) > LicenseFileMaxSize {
			response.Error(c, http.StatusBadRequest,
				exception.CodeLicenseInvalidFile, "License 文件超过大小上限", nil)
			return
		}
	}
	// 支持粘贴 License 文本：优先用 multipart 的 license_text，其次尝试 JSON body。
	licenseText := strings.TrimSpace(c.PostForm("license_text"))
	if licenseText == "" {
		if body, err := io.ReadAll(io.LimitReader(c.Request.Body, LicenseFileMaxSize+1)); err == nil && len(body) > 0 {
			var j struct {
				LicenseText string `json:"license_text"`
			}
			if json.Unmarshal(body, &j) == nil {
				licenseText = strings.TrimSpace(j.LicenseText)
			}
		}
	}
	if fileContent == nil && licenseText != "" {
		fileContent = []byte(licenseText)
	}
	licenseObj, err := h.svc.ImportLicense(fileContent, operatorID, operatorName)
	if err != nil {
		handleError(c, err)
		return
	}
	response.Success(c, SerializeLicenseForImport(licenseObj), "License 导入成功")
}

// currentOperator 从 gin.Context 获取操作者 ID 与用户名。
func currentOperator(c *gin.Context) (uint, string, bool) {
	uid := uint(0)
	name := ""
	if val, ok := c.Get(middleware.ContextKeyUserID); ok {
		if v, ok := val.(uint); ok {
			uid = v
		}
	}
	if val, ok := c.Get(middleware.ContextKeyUserInfo); ok {
		if uc, ok := val.(middleware.UserContext); ok {
			name = uc.Username
		}
	}
	return uid, name, uid != 0
}

// handleError 统一处理 PlatformError。
func handleError(c *gin.Context, err error) {
	var pe *exception.PlatformError
	if errors.As(err, &pe) {
		response.Error(c, pe.HTTPStatus, pe.Code, pe.Message, pe.Data)
		return
	}
	response.Error(c, http.StatusInternalServerError,
		exception.CodeInternalError, "服务器内部错误", nil)
}
