package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"gindemo/internal/middleware"
	"gindemo/internal/order"
	"gindemo/internal/platform/db"
	"gindemo/internal/platform/token"
	"gindemo/internal/product"
	"gindemo/internal/user"
)

// 本地便携版 Postgres 是 trust 认证，所以不用密码
const defaultDSN = "postgres://postgres@127.0.0.1:5432/learn?sslmode=disable"

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = defaultDSN
	}

	// 1. 建连接池（用池，不要用单连接）
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		fatal(logger, "创建连接池失败", err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		fatal(logger, "连接数据库失败", err)
	}
	logger.Info("数据库已连接", "dsn", dsn)

	// 2. 应用版本化迁移：表结构只由 internal/platform/db/migrations 里的 SQL 定义，
	// 已执行过的版本记录在 goose_db_version 表中，重复启动不会重跑。
	migrateCtx, cancelMigrate := context.WithTimeout(context.Background(), 30*time.Second)
	if err := db.Migrate(migrateCtx, pool); err != nil {
		cancelMigrate()
		fatal(logger, "执行数据库迁移失败", err)
	}
	cancelMigrate()

	// 3. 组装依赖：repo → cache → service → handler。
	// 没有 Spring 那种容器，依赖就是构造函数一行行传进去。
	repo := user.NewRepo(pool)
	productRepo := product.NewRepo(pool)

	redisURL := os.Getenv("REDIS_URL")
	cache, err := user.NewCache(ctx, redisURL)
	if err != nil {
		fatal(logger, "初始化缓存失败", err)
	}
	if redisURL == "" {
		logger.Info("缓存使用进程内实现（未配置 REDIS_URL）")
	} else {
		logger.Info("缓存使用 Redis", "url", redisURL)
	}

	svc := user.NewService(repo, cache)
	defer svc.Close()
	users := user.NewHandler(svc)
	products := product.NewHandler(product.NewService(productRepo))
	orders := order.NewHandler(order.NewService(pool))

	// 登录：密钥和有效期都能用环境变量覆盖。
	// 没配密钥就随机生成——服务能起来，但重启后所有旧 token 都会失效。
	jwtSecret := os.Getenv("JWT_SECRET")
	if jwtSecret == "" {
		var b [32]byte
		_, _ = rand.Read(b[:])
		jwtSecret = hex.EncodeToString(b[:])
		logger.Warn("JWT_SECRET 未设置，已生成临时密钥（重启后 token 全部失效）")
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
		logger.Warn("SEED_ADMIN_PASSWORD 未设置，当前没有可登录的账号")
	}

	// 4. 中间件 + 路由
	r := gin.New()

	// 每 IP 平均 20 req/s，允许瞬时突发 40 个；可用环境变量覆盖，方便演示和压测
	limiter := middleware.NewLimiter(
		envFloat(logger, "RATE_LIMIT_RPS", 20),
		envInt(logger, "RATE_LIMIT_BURST", 40),
	)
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
	orders.Register(protected)

	// 管理接口再叠一层角色校验：只有 admin 能管理用户、维护商品。
	admin := protected.Group("", middleware.RequireRole(user.RoleAdmin))
	users.RegisterAdmin(admin)
	products.RegisterAdmin(admin)

	r.GET("/health", health(pool)) // 基础设施探针，不属于任何业务域，留在 main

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

func health(pool *pgxpool.Pool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := pool.Ping(c.Request.Context()); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "db down", "error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	}
}
