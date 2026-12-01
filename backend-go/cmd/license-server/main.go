// license-server 是内部 License 签发服务。
//
// 与产品服务（cmd/server）是两个独立进程：
//   - 它持有 SM2 私钥，产品侧只内嵌公钥；
//   - 它使用自己的数据库，不接触客户环境数据；
//   - 部署在内网，不对外暴露。
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"backend-go/internal/modules/license_server"
)

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func main() {
	zerolog.TimeFieldFormat = time.RFC3339
	log.Logger = zerolog.New(os.Stdout).With().Timestamp().Logger()
	zerolog.SetGlobalLevel(zerolog.InfoLevel)

	listen := env("LICENSE_SERVER_LISTEN", ":8081")
	dbPath := env("LICENSE_SERVER_DB", "./license_server.db")
	token := env("LICENSE_SERVER_TOKEN", "")
	issuer := env("LICENSE_SERVER_ISSUER", "license-server")
	bin := env("LICENSE_SIGN_BIN", "")
	privKey := env("LICENSE_SIGN_KEY", "")

	if bin == "" || privKey == "" {
		log.Fatal().
			Str("LICENSE_SIGN_BIN", bin).
			Str("LICENSE_SIGN_KEY", privKey).
			Msg("必须配置 license_core 路径与 SM2 私钥路径")
	}
	if token == "" {
		log.Warn().Msg("未配置 LICENSE_SERVER_TOKEN：管理接口将不校验令牌，仅限本机调试")
	}
	if _, err := os.Stat(privKey); err != nil {
		log.Fatal().Err(err).Str("path", privKey).Msg("SM2 私钥不可读")
	}

	if err := os.MkdirAll(filepath.Dir(dbPath), 0o750); err != nil {
		log.Fatal().Err(err).Msg("创建数据库目录失败")
	}

	db, err := gorm.Open(sqlite.Open(dbPath+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		log.Fatal().Err(err).Msg("打开数据库失败")
	}
	if sqlDB, e := db.DB(); e == nil {
		sqlDB.SetMaxOpenConns(1)
		sqlDB.SetMaxIdleConns(1)
	}

	if err := license_server.EnsureTables(db); err != nil {
		log.Fatal().Err(err).Msg("建表失败")
	}

	signer := license_server.NewCoreSigner(bin, privKey)
	signer.UserID = env("LICENSE_SIGN_USER_ID", "")

	svc := license_server.NewService(db, signer)
	h := license_server.NewHandler(svc, token)

	if os.Getenv("GIN_MODE") == "" {
		gin.SetMode(gin.ReleaseMode)
	}
	r := gin.New()
	r.Use(gin.Recovery())
	h.Register(r)

	log.Info().
		Str("listen", listen).
		Str("db", dbPath).
		Str("issuer", issuer).
		Str("core_bin", bin).
		Msg("License 签发服务启动")

	if err := r.Run(listen); err != nil {
		fmt.Fprintf(os.Stderr, "服务退出: %v\n", err)
		os.Exit(1)
	}
}
