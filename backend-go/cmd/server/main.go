// backend-go/cmd/server/main.go
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"backend-go/internal/config"
	"backend-go/internal/database"
	"backend-go/internal/exception"
	"backend-go/internal/frontend"
	"backend-go/internal/health"
	"backend-go/internal/logger"
	"backend-go/internal/loghub"
	"backend-go/internal/menus"
	"backend-go/internal/middleware"
	"backend-go/internal/migrate"
	"backend-go/internal/models"
	"backend-go/internal/modules/audit_log"
	"backend-go/internal/modules/auth"
	"backend-go/internal/modules/crypto"
	"backend-go/internal/modules/license"
	"backend-go/internal/modules/license_server"
	"backend-go/internal/modules/live"
	"backend-go/internal/modules/media"
	"backend-go/internal/modules/menu"
	"backend-go/internal/modules/module_manager"
	"backend-go/internal/modules/route_perm"
	"backend-go/internal/modules/ssl_proxy"
	"backend-go/internal/modules/system_log"
	"backend-go/internal/modules/tcps_proxy"
	"backend-go/internal/modules/upgrade"
	"backend-go/internal/pentest"
)

func main() {
	// ========================================================================
	// 1. 加载配置 + 初始化日志
	// ========================================================================
	cfg, warnings, err := config.Load()
	if err != nil {
		panic(err)
	}

	logCloser, logErr := logger.Setup(logger.Options{
		Level:        cfg.LogLevel,
		File:         cfg.LogFile,
		MaxSizeMB:    cfg.LogMaxSizeMB,
		KeepDays:     cfg.LogKeepDays,
		ModuleLevels: cfg.LogLevelModules,
	})
	if logErr != nil {
		// 日志文件不可写时降级为 stdout，避免服务因日志目录权限问题无法启动。
		fmt.Fprintf(os.Stderr, "日志文件初始化失败，降级为 stdout: %v\n", logErr)
		_, _ = logger.Setup(logger.Options{
			Level:        cfg.LogLevel,
			ModuleLevels: cfg.LogLevelModules,
		})
	}
	if logCloser != nil {
		defer func() { _ = logCloser.Close() }()
	}
	log.Info().
		Str("log_file", cfg.LogFile).
		Int("log_max_size_mb", cfg.LogMaxSizeMB).
		Int("log_keep_days", cfg.LogKeepDays).
		Msg("日志初始化完成")
	for _, w := range warnings {
		if w.Level == "error" {
			log.Error().Msg(w.Message)
		} else {
			log.Warn().Msg(w.Message)
		}
	}

	// ========================================================================
	// 2. 初始化数据库
	// ========================================================================
	db, err := database.Init(cfg)
	if err != nil {
		log.Fatal().Err(err).Msg("数据库初始化失败")
	}

	// ========================================================================
	// 3. AutoMigrate（生产环境跳过，走 goose）
	// ========================================================================
	if cfg.AppEnv != "production" {
		if err := models.AutoMigrate(db); err != nil {
			log.Fatal().Err(err).Msg("AutoMigrate 失败")
		}
		if err := models.EnsureModuleTables(db); err != nil {
			log.Fatal().Err(err).Msg("模块管理表迁移失败")
		}
		if err := models.EnsureAuditLogTable(db); err != nil {
			log.Fatal().Err(err).Msg("日志审计表迁移失败")
		}
		if err := models.EnsureLicenseTable(db); err != nil {
			log.Fatal().Err(err).Msg("License 表迁移失败")
		}
		if err := models.EnsureAuthRoleMenuTable(db); err != nil {
			log.Fatal().Err(err).Msg("auth_role_menu 表迁移失败")
		}
		if err := ssl_proxy.Migrate(db); err != nil {
			log.Fatal().Err(err).Msg("SSL 代理表迁移失败")
		}
		if err := tcps_proxy.Migrate(db); err != nil {
			log.Fatal().Err(err).Msg("TCPS 代理表迁移失败")
		}
		if err := models.EnsurePentestTables(db); err != nil {
			log.Fatal().Err(err).Msg("渗透测试表迁移失败")
		}
		if err := models.EnsureMenuSchema(db); err != nil {
			log.Fatal().Err(err).Msg("菜单表迁移失败")
		}
		if err := models.EnsureRoutePermissionSchema(db); err != nil {
			log.Fatal().Err(err).Msg("路由权限表迁移失败")
		}
	} else {
		log.Info().Msg("生产环境跳过 AutoMigrate，请使用 make migrate-up")
	}

	// ========================================================================
	// 3.1 生产环境也执行的表结构兜底（纯增量 AutoMigrate）
	//
	// 背景：生产环境走 goose 建表并跳过 AutoMigrate。若某张表只由
	// GORM AutoMigrate 创建（例如 platform_media / media_live_room /
	// platform_ssl_proxy / platform_tcps_proxy / 证书元数据各表），
	// 或 goose 迁移的 DDL 与 model 不一致（例如缺 name / micro_app 列），
	// 种子会失败 / 接口会报 "no such table"。AutoMigrate 对已存在的列
	// 与索引只跳过、不删除，属于纯增量操作，因此这里在两种环境下都执行。
	// ========================================================================
	if err := models.EnsureMenuSchema(db); err != nil {
		log.Fatal().Err(err).Msg("菜单表结构校验失败")
	}
	if err := models.EnsureCryptoMetaTables(db); err != nil {
		log.Fatal().Err(err).Msg("证书元数据表迁移失败")
	}
	if err := models.EnsureSystemLogTable(db); err != nil {
		log.Fatal().Err(err).Msg("系统日志表迁移失败")
	}
	if err := ssl_proxy.Migrate(db); err != nil {
		log.Fatal().Err(err).Msg("SSL 代理表迁移失败")
	}
	if err := tcps_proxy.Migrate(db); err != nil {
		log.Fatal().Err(err).Msg("TCPS 代理表迁移失败")
	}
	if err := models.EnsurePentestTables(db); err != nil {
		log.Fatal().Err(err).Msg("渗透测试表迁移失败")
	}
	// 音视频：媒体库表迁移
	if err := media.Migrate(db); err != nil {
		log.Fatal().Err(err).Msg("媒体表迁移失败")
	}
	// 音视频：直播间表迁移
	if err := live.Migrate(db); err != nil {
		log.Fatal().Err(err).Msg("直播间表迁移失败")
	}

	// ========================================================================
	// 3.1.1 数据迁移（自动、幂等、带版本记录）
	//
	// 3 和 3.1 只保证"表和列存在"；那些只改数据的修复（权限码归一、
	// 超管标记回填）原先只写在 migrations/*.sql 里，必须运维手工跑
	// `make migrate-up` 才会生效。漏跑的后果是静默的：服务能起、
	// 登录正常，但普通角色在一批页面上持续 403，且没有任何报错线索。
	//
	// 这里把这类数据修复做成可自动执行的迁移：
	//   - 按 ID 顺序执行，成功即记录到 platform_schema_migration；
	//   - 已执行的跳过，实现本身也写成幂等（允许被手工先跑过）；
	//   - 单个失败只告警不阻塞启动，避免一个数据问题让整机不可用。
	// ========================================================================
	if report, err := migrate.Run(db, migrate.All()); err != nil {
		// 记录表都建不起来属于环境问题（如只读库），降级启动并告警。
		log.Warn().Err(err).Msg("数据迁移未执行：无法初始化迁移记录表")
	} else {
		log.Info().
			Str("summary", report.Summary()).
			Msg("数据迁移完成")
		for _, failed := range report.Failed() {
			log.Warn().
				Str("migration_id", failed.ID).
				Err(failed.Err).
				Msg("数据迁移失败（服务已降级启动，请确认相关数据）")
		}
	}

	// ========================================================================
	// 3.2 系统日志入库（WARN/ERROR 异步批量写）
	// ========================================================================
	systemLog := loghub.New(db, loghub.Options{KeepDays: cfg.LogDBKeepDays})
	logger.SetTap(systemLog.WriteLine)
	log.Info().
		Int("db_keep_days", cfg.LogDBKeepDays).
		Msg("系统日志入库已启用")

	// ========================================================================
	// 4. 种子数据
	//
	// 顺序约束（自上而下）：
	//   1. auth         ：用户/角色/权限基础种子
	//   2. media        ：音视频权限码（media:media:* / media:live:*），
	//                     必须先于 menu seed，保证 media 菜单的 perms 有归属
	//   3. module_manager：模块表种子（含 media 模块注册，
	//                     提供 entry_frontend=/sub-apps/media/，供 qiankun 加载）
	//   4. menu         ：platform_menu 菜单树（含音视频管理节点）
	//   5. auth         ：admin 角色菜单授权同步
	//   6. route_perm   ：路由权限映射种子
	// ========================================================================
	if err := auth.EnsureAuthSeedData(db); err != nil {
		log.Error().Err(err).Msg("认证种子数据失败")
	}
	if err := pentest.EnsureSeedData(db); err != nil {
		log.Error().Err(err).Msg("渗透测试内置 profile 种子失败")
	}
	if err := media.EnsureSeedData(db); err != nil {
		log.Error().Err(err).Msg("媒体模块种子失败")
	}
	if err := module_manager.EnsureModuleSeedData(db); err != nil {
		log.Error().Err(err).Msg("模块管理种子失败")
	}
	if err := menu.EnsureMenuSeedData(db); err != nil {
		log.Error().Err(err).Msg("菜单种子失败")
	}
	if err := auth.EnsureAdminRoleMenus(db); err != nil {
		log.Error().Err(err).Msg("admin 角色菜单同步失败")
	}
	if err := route_perm.EnsureSeedData(db); err != nil {
		log.Error().Err(err).Msg("路由权限种子失败")
	}

	// ========================================================================
	// 5. 模块管理服务
	// ========================================================================
	moduleSvc := module_manager.NewService(db, cfg)
	moduleSvc.CleanupResidue()
	moduleLoader := module_manager.NewLoader()
	moduleSvc.SetLoader(moduleLoader)
	frontendCfg := loadFrontendConfigOrNil(cfg.FrontendConfigPath)
	moduleSvc.SetFrontendConfig(frontendCfg)
	if order, err := moduleSvc.LoadActiveModules(db); err != nil {
		log.Warn().Err(err).Msg("加载 active 模块失败")
	} else {
		log.Info().Strs("loaded", order).Msg("已加载 active 模块")
	}

	// ========================================================================
	// 6. 业务服务（非路由依赖）
	// ========================================================================
	auditLogSvc := audit_log.NewService(db, cfg)
	licenseSvc := license.NewService(db, cfg)
	pentestSvc := pentest.NewService(db, cfg, auditLogSvc)
	if err := pentestSvc.BackfillScopeTargets(context.Background()); err != nil {
		log.Error().Err(err).Msg("渗透测试归一化目标回填失败")
	}

	// ★ A-05：License 强制点接入。
	//
	// 各业务包通过小接口 + Setter 引入校验器，避免 auth ↔ license 循环依赖。
	// 默认 fail-closed：未导入 License 时阻断，删除 License 不能变成永久免费。
	// 开发/评估环境可显式设置 LICENSE_ALLOW_MISSING=true 放行。
	licenseGuard := license.NewGuard(licenseSvc, license.GuardOptions{
		AllowWhenMissing: cfg.LicenseAllowMissing,
	})
	auth.SetLicenseQuotaChecker(licenseGuard)
	module_manager.SetLicenseModuleChecker(licenseGuard)
	ssl_proxy.SetLicenseServiceChecker(licenseGuard)
	tcps_proxy.SetLicenseServiceChecker(licenseGuard)
	live.SetLicenseServiceChecker(licenseGuard)
	cryptoSvc := crypto.NewService(cfg, auditLogSvc, db)
	menuSvc := menu.NewService(db)
	routePermSvc := route_perm.NewService(db)

	// ========================================================================
	// 7. Gin 引擎与全局中间件
	// ========================================================================
	if cfg.AppEnv == "production" {
		gin.SetMode(gin.ReleaseMode)
	} else {
		gin.SetMode(gin.DebugMode)
	}

	r := gin.New()
	r.HandleMethodNotAllowed = true
	r.Use(middleware.RequestID())
	r.Use(middleware.AccessLog())
	r.Use(middleware.SetupCORS(cfg.CORSOrigins))
	r.Use(audit_log.AuditLogMiddleware(auditLogSvc))
	r.Use(exception.Recovery())
	r.NoMethod(exception.NoMethod)

	r.GET("/health", health.Handler)

	api := r.Group("/api/v1")

	// ---- 认证（公开路由） ----
	authSvc := auth.NewService(db, cfg)
	authHandler := auth.NewHandler(authSvc)

	// 认证事件（登录/登出/刷新/改密）与业务操作写入同一张审计表，
	// 通过 request_id 与系统日志、访问日志互相跳转。
	auth.SetAuthEventSink(func(entry *models.AuditLogOperation) {
		auditLogSvc.WriteOperationLogAsync(entry)
	})

	authHandler.RegisterPublicRoutes(api)

	// ---- 受保护路由组 ----
	protected := api.Group("")
	protected.Use(middleware.AuthMiddleware(db, cfg.SecretKey))

	authHandler.RegisterProtectedRoutes(protected)
	authHandler.RegisterUserRoutes(protected)
	authHandler.RegisterRoleRoutes(protected)
	authHandler.RegisterPermissionRoutes(protected)

	moduleHandler := module_manager.NewHandler(moduleSvc)
	moduleHandler.RegisterRoutes(protected)

	auditLogHandler := audit_log.NewHandler(auditLogSvc)
	auditLogHandler.RegisterRoutes(protected)

	// 应用系统日志（WARN/ERROR 入库）查询接口，与审计日志共用"日志管理"权限。
	systemLogHandler := system_log.NewHandler(system_log.NewService(db))
	systemLogHandler.RegisterRoutes(protected)

	// ---- 渗透测试平台（MVP-0：项目/范围/资产/run/S0-S2） ----
	pentestHandler := pentest.NewHandler(pentestSvc)
	pentestHandler.RegisterRoutes(protected)
	pentestHandler.RegisterMCP(api)
	pentestHandler.RegisterRelayAgentRoutes(api)

	licenseHandler := license.NewHandler(licenseSvc)
	// 只有厂商环境才注册 parse-request；客户构建没有签发私钥，接口直接 404。
	vendorMode := false
	if _, err := os.Stat(cfg.LicenseSignKey); err == nil {
		vendorMode = true
	} else {
		log.Info().Str("path", cfg.LicenseSignKey).
			Msg("未检测到厂商签发私钥：以客户模式运行，不暴露 License 签发接口")
	}
	licenseHandler.EnableVendorTools(vendorMode)
	licenseHandler.RegisterRoutes(protected)

	// ========================================================================
	// 6.1 License 签发中心（仅厂商环境）
	//
	// 签发库独立于产品库；私钥只在 core/conf 下。客户构建没有私钥，
	// 直接跳过签发中心，避免客户侧出现任何签发/CRL/审计入口。
	// ========================================================================
	if !vendorMode {
		log.Info().Msg("License 签发中心未启用：客户模式")
	} else if lcDB, err := license_server.OpenDB(cfg.LicenseCenterDB); err != nil {
		log.Warn().Err(err).Str("db", cfg.LicenseCenterDB).
			Msg("License 签发中心未启用：打开签发库失败")
	} else {
		if err := license_server.EnsureTables(lcDB); err != nil {
			log.Warn().Err(err).Msg("License 签发中心未启用：建表失败")
		} else {
			signer := license_server.NewCoreSigner(cfg.LicenseSignBin, cfg.LicenseSignKey)
			lcSvc := license_server.NewService(lcDB, signer)
			lcSvc.EnableSealing(cfg.LicenseSignBin, cfg.LicenseSignKey, cfg.LicenseSignKid, cfg.LicenseEncKid)
			lcHandler := license_server.NewHandler(lcSvc, "")
			lcGroup := protected.Group("/license-center",
				middleware.RequirePermission("license:center:manage"))
			lcHandler.RegisterAdmin(lcGroup)

			_, keyErr := os.Stat(cfg.LicenseSignKey)
			log.Info().
				Str("db", cfg.LicenseCenterDB).
				Bool("sign_key_ready", keyErr == nil).
				Str("public_key", cfg.LicensePublicKey).
				Msg("License 签发中心已启用")
		}
	}

	cryptoHandler := crypto.NewHandler(cryptoSvc)
	cryptoHandler.RegisterRoutes(protected)

	// ---- SSL 代理（HTTP） ----
	cryptoMeta := cryptoHandler.Meta()
	certProvider := ssl_proxy.NewCryptoCertProvider(cryptoMeta.CA, cryptoMeta.Cert)
	certResolver := ssl_proxy.NewCertResolver(certProvider)
	sslProxySvc := ssl_proxy.NewService(db, certResolver)
	sslProxyHandler := ssl_proxy.NewHandler(sslProxySvc)
	sslProxyHandler.Register(protected)

	// ---- TCPS 代理（4 层） ----
	tcpsCertProvider := tcps_proxy.NewCryptoCertProvider(cryptoMeta.CA, cryptoMeta.Cert)
	tcpsCertResolver := tcps_proxy.NewCertResolver(tcpsCertProvider)
	tcpsProxySvc := tcps_proxy.NewService(db, tcpsCertResolver)
	tcpsProxyHandler := tcps_proxy.NewHandler(tcpsProxySvc)
	tcpsProxyHandler.Register(protected)

	// ========================================================================
	// 8. 音视频：媒体库 + 直播
	//
	// 说明：
	//   - mediaHandler.RegisterRoutes 需要同时拿到 protected 组（正常业务）
	//     与 api 组（download / raw 直链接口，内部手工校验 Bearer 或 ?token=）。
	//   - live 依赖 ZLM 引擎；EngineManager 统一封装：
	//       · 启动时 EnsureRunning：探活失败 + ZLM_AUTO_START=true → 托管拉起
	//       · 退出时 Shutdown：按 ZLM_ENGINE_SHUTDOWN_ON_EXIT 决定是否 kill
	//       · 运行时通过 /live/engine/{status,start,stop} 提供状态与手动启停
	//   - LiveService 增加 db 参数，用于直播间（media_live_room）持久化：
	//       · POST   /live/rooms    创建直播间（同步触发 proxy 拉流）
	//       · GET    /live/rooms    列表（DB + ZLM 实时状态合并）
	//       · DELETE /live/rooms/:id 删除（踢流 + 清理代理）
	// ========================================================================
	mediaSvc := media.NewService(db, cfg)
	mediaHandler := media.NewHandler(mediaSvc, cfg)
	mediaHandler.RegisterRoutes(protected, api)

	liveEngine := live.NewEngineManager(cfg)
	liveSvc := live.NewService(db, cfg, liveEngine)
	liveHandler := live.NewHandler(liveSvc)
	liveHandler.RegisterRoutes(protected)

	// 启动时探活：未运行 + ZLM_AUTO_START=true → 托管拉起（异步探活，不阻塞启动）
	liveEngine.EnsureRunning(context.Background())

	// ========================================================================
	// 9. 菜单管理与路由权限
	// ========================================================================
	menuHandler := menu.NewHandler(menuSvc)
	menuHandler.RegisterRoutes(protected)

	routePermHandler := route_perm.NewHandler(routePermSvc)
	routePermHandler.RegisterRoutes(protected)

	// ========================================================================
	// 9.5 升级模块
	// ========================================================================
	upgradeSvc := upgrade.NewService(cfg, "")
	upgradeHandler := upgrade.NewHandler(upgradeSvc)
	upgradeHandler.RegisterRoutes(protected)

	// ========================================================================
	// 10. 前端静态资源
	// ========================================================================
	frontendHandler := frontend.NewHandler(cfg)
	if frontendHandler.Enabled() {
		frontendHandler.Register(r)
	} else {
		r.NoRoute(frontend.HandleDisabled)
	}

	// ========================================================================
	// 11. License 启动校验（不阻断启动）
	// ========================================================================
	startupResult := licenseSvc.VerifyLicenseOnStartup()
	if ok, _ := startupResult["ok"].(bool); !ok {
		log.Warn().Interface("result", startupResult).Msg("License 校验未通过")
	}

	// ========================================================================
	// 12. HTTP 服务
	// ========================================================================
	// 渗透测试执行队列：启动前先恢复孤儿 run，再开始调度。
	pentestSvc.Start(context.Background())

	srv := &http.Server{
		Addr:         fmt.Sprintf("%s:%d", cfg.ServerHost, cfg.ServerPort),
		Handler:      r,
		ReadTimeout:  cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout,
	}

	go func() {
		log.Info().Str("addr", srv.Addr).Msg("HTTP 服务已启动")
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal().Err(err).Msg("HTTP 服务启动失败")
		}
	}()

	// ========================================================================
	// 13. 优雅退出
	// ========================================================================
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Info().Msg("收到关闭信号")

	ctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Error().Err(err).Msg("HTTP 服务关闭失败")
	}
	pentestSvc.Stop(ctx)

	// 按 ZLM_ENGINE_SHUTDOWN_ON_EXIT 决定是否 kill 托管的 ZLM
	// （未托管或已由 systemd 管理时不动作，避免误杀）
	liveEngine.Shutdown()

	auditLogSvc.Wait()
	logger.SetTap(nil)
	systemLog.Wait()
	if err := database.Close(); err != nil {
		log.Error().Err(err).Msg("数据库关闭失败")
	}
	log.Info().Msg("服务已退出")
}

// loadFrontendConfigOrNil 加载前端动态菜单配置；不存在或为空时返回 nil。
//
// 返回 nil 时 module_manager 保留 DB manifest 里的菜单（向后兼容）。
func loadFrontendConfigOrNil(path string) *menus.FrontendConfig {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	cfg, err := menus.Load(path)
	if err != nil {
		log.Fatal().Err(err).Str("path", path).Msg("前端配置加载失败")
	}
	return cfg
}
