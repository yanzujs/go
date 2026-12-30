package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"gindemo/internal/category"
	"gindemo/internal/middleware"
	"gindemo/internal/order"
	"gindemo/internal/platform/db"
	"gindemo/internal/platform/token"
	"gindemo/internal/product"
	"gindemo/internal/refund"
	"gindemo/internal/review"
	"gindemo/internal/user"
)

// 本地便携版 Postgres 是 trust 认证，所以不用密码
const defaultDSN = "postgres://postgres@127.0.0.1:5432/learn?sslmode=disable"

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	// APP_ENV=production 时启用严格配置检查（缺少生产必需配置直接拒绝启动）。
	// 不设置时为本地开发模式，保留随机 JWT 密钥等便利的兜底行为。
	production := os.Getenv("APP_ENV") == "production"

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		if production {
			fatal(logger, "生产环境必须设置 DATABASE_URL", errors.New("DATABASE_URL 未设置"))
		}
		dsn = defaultDSN
	}

	// 1. 用 GORM 打开数据库（底层是 database/sql 连接池，驱动是 pgx）
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	gdb, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		// 开启后，唯一约束 / 外键冲突会被翻译成 gorm.ErrDuplicatedKey / ErrForeignKeyViolated。
		TranslateError: true,
		Logger:         gormlogger.Default.LogMode(gormlogger.Warn),
	})
	if err != nil {
		fatal(logger, "连接数据库失败", err)
	}
	sqlDB, err := gdb.DB()
	if err != nil {
		fatal(logger, "获取数据库连接失败", err)
	}
	sqlDB.SetMaxOpenConns(25)
	sqlDB.SetMaxIdleConns(5)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)
	defer sqlDB.Close()

	if err := sqlDB.PingContext(ctx); err != nil {
		fatal(logger, "连接数据库失败", err)
	}
	// 不打印 DSN：URL 里可能带数据库密码。
	logger.Info("数据库已连接", "orm", "gorm")

	// 2. 应用版本化迁移：表结构只由 internal/platform/db/migrations 里的 SQL 定义，
	// 已执行过的版本记录在 goose_db_version 表中，重复启动不会重跑。
	migrateCtx, cancelMigrate := context.WithTimeout(context.Background(), 30*time.Second)
	if err := db.Migrate(migrateCtx, sqlDB); err != nil {
		cancelMigrate()
		fatal(logger, "执行数据库迁移失败", err)
	}
	cancelMigrate()

	// 3. 组装依赖：repo → cache → service → handler。
	// 没有 Spring 那种容器，依赖就是构造函数一行行传进去。
	repo := user.NewRepo(gdb)
	productRepo := product.NewRepo(gdb)
	categoryRepo := category.NewRepo(gdb)

	redisURL := os.Getenv("REDIS_URL")
	cache, err := user.NewCache(ctx, redisURL)
	if err != nil {
		fatal(logger, "初始化缓存失败", err)
	}
	if redisURL == "" {
		logger.Info("缓存使用进程内实现（未配置 REDIS_URL）")
	} else {
		// 不打印 Redis URL：里面可能带密码。
		logger.Info("缓存使用 Redis")
	}

	svc := user.NewService(repo, cache)
	defer svc.Close()
	users := user.NewHandler(svc)
	products := product.NewHandler(product.NewService(productRepo))
	categories := category.NewHandler(category.NewService(categoryRepo))
	orders := order.NewHandler(order.NewService(gdb))
	refunds := refund.NewHandler(refund.NewService(gdb))
	reviews := review.NewHandler(review.NewService(gdb))

	// 登录：密钥和有效期都能用环境变量覆盖。
	// 没配密钥就随机生成——服务能起来，但重启后所有旧 token 都会失效。
	jwtSecret := os.Getenv("JWT_SECRET")
	if jwtSecret == "" {
		if production {
			fatal(logger, "生产环境必须设置 JWT_SECRET", errors.New("JWT_SECRET 未设置"))
		}
		var b [32]byte
		_, _ = rand.Read(b[:])
		jwtSecret = hex.EncodeToString(b[:])
		logger.Warn("JWT_SECRET 未设置，已生成临时密钥（重启后 token 全部失效）")
	}
	if production && len(jwtSecret) < 32 {
		fatal(logger, "生产环境的 JWT_SECRET 至少需要 32 字节", errors.New("JWT_SECRET 太短"))
	}
	tokens := token.NewManager([]byte(jwtSecret), envDuration(logger, "JWT_TTL", 2*time.Hour))

	// 首次启动时用环境变量里的密码建一个 admin 账号；已存在就跳过，不覆盖改过的密码。
	if pwd := os.Getenv("SEED_ADMIN_PASSWORD"); pwd != "" {
		created, err := user.EnsureAdmin(ctx, repo, "admin", pwd)
		if err != nil {
			fatal(logger, "创建管理员账号失败", err)
		}
		if created {
			logger.Info("已创建管理员账号", "username", "admin")
		}
	} else {
		checkCtx, cancelCheck := context.WithTimeout(context.Background(), 5*time.Second)
		admins, err := repo.CountLoginAdmins(checkCtx)
		cancelCheck()
		if err != nil {
			fatal(logger, "检查可登录管理员失败", err)
		}
		if admins == 0 {
			if production {
				fatal(logger, "生产环境没有可登录的管理员账号，请设置 SEED_ADMIN_PASSWORD 完成首次初始化",
					errors.New("缺少管理员账号"))
			}
			logger.Warn("SEED_ADMIN_PASSWORD 未设置，当前没有可登录的账号")
		} else {
			logger.Info("未设置 SEED_ADMIN_PASSWORD，沿用库里已有的管理员账号", "admins", admins)
		}
	}

	// 4. 中间件 + 路由
	r := gin.New()
	// Gin 默认信任所有代理：任何人都能用 X-Forwarded-For 伪造 ClientIP，绕过按 IP 限流。
	// 默认不信任任何代理，ClientIP 直接用 TCP 连接的 RemoteAddr；
	// 部署在 Nginx 等反向代理后面时，用 TRUSTED_PROXIES 显式列代理 IP/CIDR（逗号分隔）。
	if err := r.SetTrustedProxies(parseTrustedProxies(os.Getenv("TRUSTED_PROXIES"))); err != nil {
		fatal(logger, "TRUSTED_PROXIES 配置不合法", err)
	}

	// 每 IP 平均 20 req/s，允许瞬时突发 40 个；可用环境变量覆盖，方便演示和压测。
	// 配了 REDIS_URL 时刻意用 Redis 共享令牌桶，多实例才真正共享同一份额度；
	// 没配就是单进程内存限流。
	rps := envFloat(logger, "RATE_LIMIT_RPS", 20)
	burst := envInt(logger, "RATE_LIMIT_BURST", 40)
	var limiter interface {
		Middleware() gin.HandlerFunc
		Close()
	}
	if redisURL == "" {
		limiter = middleware.NewLimiter(rps, burst)
		logger.Info("限流使用进程内令牌桶（多实例部署请配置 REDIS_URL）", "rps", rps, "burst", burst)
	} else {
		limiterCtx, cancelLimiter := context.WithTimeout(context.Background(), 5*time.Second)
		redisLimiter, limiterErr := middleware.NewRedisLimiter(limiterCtx, redisURL, rps, burst)
		cancelLimiter()
		if limiterErr != nil {
			fatal(logger, "初始化 Redis 限流器失败", limiterErr)
		}
		limiter = redisLimiter
		logger.Info("限流使用 Redis 共享令牌桶", "rps", rps, "burst", burst)
	}
	defer limiter.Close()

	r.Use(
		gin.Recovery(),
		middleware.RequestID(),
		middleware.AccessLog(logger), // 放在限流前，429 也会被记日志
		middleware.Timeout(10*time.Second),
		limiter.Middleware(),
	)

	// API_KEY 是网关级的可选门禁：设置后 /api 下所有请求（含登录）都要带 X-API-Key。
	// Web 前端对应的构建变量是 VITE_API_KEY，两边必须一致，否则连登录都会 401。
	apiKey := os.Getenv("API_KEY")
	if apiKey == "" {
		logger.Warn("API_KEY 未设置，/api 不校验 X-API-Key（仅适合本地开发）")
	} else {
		logger.Info("已启用 X-API-Key 校验；Web 前端需配置同值的 VITE_API_KEY")
	}
	api := r.Group("/api", middleware.APIKey(apiKey))
	// 登录接口必须公开，否则没法拿到第一个 token。
	user.NewAuthHandler(user.NewAuthService(repo, tokens)).Register(api)

	// 其余业务接口全部要求登录：分组就是给同一批路由套同一串中间件。
	protected := api.Group("", middleware.RequireAuth(tokens, repo))
	users.Register(protected) // GET /users/me：看自己的资料
	products.Register(protected)
	categories.Register(protected)
	orders.Register(protected)
	refunds.Register(protected)
	reviews.Register(protected)

	// 管理接口再叠一层角色校验：只有 admin 能管理用户、维护商品。
	admin := protected.Group("", middleware.RequireRole(user.RoleAdmin))
	users.RegisterAdmin(admin)
	products.RegisterAdmin(admin)
	categories.RegisterAdmin(admin)
	orders.RegisterAdmin(admin)
	refunds.RegisterAdmin(admin)
	reviews.RegisterAdmin(admin)

	r.GET("/health", health(sqlDB)) // 基础设施探针，不属于任何业务域，留在 main

	// 5. 启动 + 优雅关闭
	srv := &http.Server{Addr: ":8080", Handler: r}
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fatal(logger, "服务启动失败", err)
		}
	}()
	logger.Info("服务已启动", "addr", "http://127.0.0.1:8080")

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	logger.Info("收到退出信号，正在关闭...")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("关闭超时", "error", err)
	}
	logger.Info("已退出")
}

func fatal(logger *slog.Logger, msg string, err error) {
	logger.Error(msg, "error", err)
	os.Exit(1)
}

// envFloat / envInt 是"读环境变量，缺失或非法就用默认值"的小工具。
// 配置写错不该让服务起不来，但必须留下一条警告。
func envFloat(logger *slog.Logger, key string, def float64) float64 {
	raw := os.Getenv(key)
	if raw == "" {
		return def
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v <= 0 {
		logger.Warn("环境变量不合法，使用默认值", "key", key, "value", raw, "default", def)
		return def
	}
	return v
}

func envInt(logger *slog.Logger, key string, def int) int {
	raw := os.Getenv(key)
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		logger.Warn("环境变量不合法，使用默认值", "key", key, "value", raw, "default", def)
		return def
	}
	return v
}

func envDuration(logger *slog.Logger, key string, def time.Duration) time.Duration {
	raw := os.Getenv(key)
	if raw == "" {
		return def
	}
	v, err := time.ParseDuration(raw)
	if err != nil || v <= 0 {
		logger.Warn("环境变量不合法，使用默认值", "key", key, "value", raw, "default", def)
		return def
	}
	return v
}

// parseTrustedProxies 解析逗号分隔的代理 IP/CIDR。
// 空串返回 nil，表示不信任任何代理（Gin 的 SetTrustedProxies(nil) 语义）。
func parseTrustedProxies(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func health(sqlDB *sql.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := sqlDB.PingContext(c.Request.Context()); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "db down", "error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	}
}
