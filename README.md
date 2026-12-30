# gin-demo

一个用 Go + React 写的电商后台示例项目：后端是 Gin REST API，前端是 Ant Design 管理台，
覆盖用户、商品、分类、订单、售后退款、商品评价等业务域。项目重点演示真实项目里常见的后端工程实践：

- 分层与依赖倒置（Handler → Service → Repo → GORM）、统一错误映射
- JWT 登录、单会话顶号、RBAC、管理员与普通用户的数据归属隔离
- `version` 乐观锁、事务、原子扣库存、订单状态机、退款审核与库存回补、商品评价与评分汇总、下单幂等键
- 用户详情缓存（进程内 / Redis）、按 IP 令牌桶限流（进程内 / Redis 共享）
- 版本化数据库迁移（goose）、GORM 访问 PostgreSQL
- React 管理台：登录/注册、用户/商品/分类/订单/退款/评价管理、亮暗主题

## 技术栈

| 层 | 技术 |
|---|---|
| 后端 | Go 1.27.4、Gin v1.12、GORM v2（PostgreSQL 驱动）、goose、go-redis v9、golang-jwt v5、bcrypt |
| 数据库 | PostgreSQL（必需）、Redis（可选；配置后共享缓存与共享限流） |
| 前端 | React 19、TypeScript、Vite 8、Ant Design 6、React Router 7、dayjs |

## 目录结构

```text
cmd/api/main.go             程序入口：配置、依赖组装、路由、中间件、优雅关闭
internal/
  user/                     用户 CRUD、注册登录、账号创建、角色修改、缓存
  product/                  商品 CRUD、分页搜索、乐观锁、原子扣/回补库存
  category/                 商品分类 CRUD、乐观锁、按名称搜索
  order/                    订单创建/查询/支付/取消/发货/确认收货、事务、幂等键、状态机、操作轨迹
  refund/                   售后退款申请、管理员审核（通过后改订单状态并回补库存）、事务
  review/                   商品评价：已完成订单评价、评分汇总、管理员隐藏/恢复与回复
  middleware/               RequestID、访问日志、超时、API Key、鉴权、RBAC、限流
  platform/                 apperr 错误类型、httpx 错误→HTTP 映射、token、page、
                            db（内嵌迁移文件、goose 迁移执行）、sqlutil
web/src/                    React 管理台（api.ts、auth.tsx、theme.tsx、pages/*）
web/src/pages/              LoginPage / RegisterPage / UsersPage / ProductsPage / CategoriesPage / OrdersPage / RefundsPage / ReviewsPage
internal/platform/db/migrations/   数据库迁移（goose，应用启动时自动执行）
internal/*/repo.go                 GORM 数据访问、事务内的 repo、领域错误映射
```

## 快速开始

### 0. 前置条件

- Go 1.27.4
- Node.js + npm
- PostgreSQL（示例默认连接 `postgres://postgres@127.0.0.1:5432/learn?sslmode=disable`）
- Redis（可选）

先建一个空库：

```sql
CREATE DATABASE learn;
```

### 1. 启动后端

PowerShell：

```powershell
$env:SEED_ADMIN_PASSWORD = 'ChangeMe-please-123'   # 首次初始化 admin 账号；已存在不会重置密码
$env:JWT_SECRET = 'replace-with-a-random-secret-of-at-least-32-bytes'
go run ./cmd/api
```

bash：

```bash
SEED_ADMIN_PASSWORD='ChangeMe-please-123' \
JWT_SECRET='replace-with-a-random-secret-of-at-least-32-bytes' \
go run ./cmd/api
```

服务监听 `http://127.0.0.1:8080`。启动时会自动执行版本化迁移；设置
`SEED_ADMIN_PASSWORD` 时会创建用户名为 `admin` 的管理员账号。

### 2. 启动前端

```powershell
cd web
npm install
npm run dev
```

打开 `http://localhost:5173`。开发服务器会把 `/api`、`/health` 代理到 `127.0.0.1:8080`。

如果后端设置了 `API_KEY`，在 `web/.env.local` 里写同一个值后重启/重新构建前端：

```dotenv
VITE_API_KEY=与后端 API_KEY 相同的值
```

### 3. 构建

```powershell
go build -o bin/api.exe ./cmd/api
cd web
npm run build
```

Go 服务只提供 API，不托管 `web/dist` 静态文件；生产环境请用 Nginx/静态服务器托管前端，
并把 `/api`、`/health` 转发到 8080。

## 环境变量

### 后端

| 变量 | 默认值 | 说明 |
|---|---|---|
| `APP_ENV` | 未设置（开发模式） | 设为 `production` 开启严格检查：必须显式设置 `DATABASE_URL`、`JWT_SECRET`（≥32 字节），且必须存在可登录管理员或设置 `SEED_ADMIN_PASSWORD` |
| `DATABASE_URL` | `postgres://postgres@127.0.0.1:5432/learn?sslmode=disable` | PostgreSQL 连接串；生产环境必填 |
| `REDIS_URL` | 空 | 空：进程内缓存 + 进程内限流。设置后：Redis 共享缓存 + Redis 共享令牌桶（启动时探活，失败即退出） |
| `JWT_SECRET` | 空（开发模式随机生成） | JWT HS256 密钥。开发模式未设置时每次启动随机生成、重启旧 token 失效；生产环境必填且 ≥32 字节 |
| `JWT_TTL` | `2h` | 登录 token 有效期（Go duration 字符串，如 `30m`、`12h`） |
| `SEED_ADMIN_PASSWORD` | 空 | 设置后在启动时创建/提升 `admin` 账号（密码只在首次创建时生效，不会覆盖已有密码） |
| `API_KEY` | 空 | 可选网关级门禁。设置后 `/api` 下所有请求（含登录）都必须带 `X-API-Key`；前端用 `VITE_API_KEY` 对应 |
| `RATE_LIMIT_RPS` | `20` | 每个客户端 IP 的平均请求速率（令牌/秒） |
| `RATE_LIMIT_BURST` | `40` | 每个客户端 IP 的瞬时突发容量 |
| `TRUSTED_PROXIES` | 空 | 逗号分隔的可信反向代理 IP/CIDR。空 = 不信任任何代理，`ClientIP()` 取 TCP 连接的 RemoteAddr；部署在 Nginx 等后面时显式配置，否则所有请求的客户端 IP 都会是代理 IP，且不能信任 `X-Forwarded-For` |

### 前端

| 变量 | 说明 |
|---|---|
| `VITE_API_KEY` | 可选，与后端 `API_KEY` 相同的值。Vite 在启动/构建时注入。**该值会打进浏览器产物，只能当粗粒度门禁，不能当应用层机密** |

## API 一览

除公开接口外，均要求 `Authorization: Bearer <token>`。401 = 未登录/token 失效/被新登录顶掉；
403 = 已登录但无权限。

| 方法与路径 | 权限 | 说明 |
|---|---|---|
| `POST /api/auth/register` | 公开 | 注册普通账号（用户名 3–32 字符、密码 ≥8 且 ≤72 字节，bcrypt 存储） |
| `POST /api/auth/login` | 公开 | 登录，返回 `token`、`expires_at`、`user` |
| `GET /api/users/me` | 登录 | 当前用户信息 |
| `GET /api/products`、`GET /api/products/:id` | 登录 | 商品列表（`q/sort/order/limit/offset`，可加 `category_id` 按分类过滤）与详情 |
| `GET /api/categories`、`GET /api/categories/:id` | 登录 | 分类列表（`q/sort/order/limit/offset`）与详情 |
| `POST /api/categories` | 管理员 | `{name}` 新建分类；名称唯一、最长 30 个字符 |
| `PATCH /api/categories/:id` | 管理员 | 修改分类名：`{name, version}`，乐观锁 |
| `DELETE /api/categories/:id` | 管理员 | 删除分类；分类下还有商品时返回 409，不能删除 |
| `GET /api/users`、`GET /api/users/:id` | 管理员 | 用户列表 / 详情 |
| `POST /api/users` | 管理员 | `{name}` 建纯姓名记录；或 `{name, username, password, role?}` 建可登录账号（`role` 为 `user`/`admin`，默认 `user`） |
| `PATCH /api/users/:id` | 管理员 | 修改姓名：`{name, version}`，乐观锁；此接口不接受角色 |
| `PATCH /api/users/:id/role` | 管理员 | 修改角色：`{role, version}`，乐观锁 |
| `POST /api/users/batch` | 管理员 | `{names:[...]}` 批量建纯姓名用户（事务） |
| `DELETE /api/users/:id` | 管理员 | 删除；名下还有订单时返回 409 |
| `POST /api/products`、`PATCH /api/products/:id`、`DELETE /api/products/:id` | 管理员 | 商品维护；`category_id` 可空（未分类），PATCH 传 0 可清空分类；被订单引用的商品不能硬删（409），可改为下架 |
| `GET /api/orders`、`GET /api/orders/:id` | 登录 | 普通用户只能看自己的订单；管理员可看全部并按 `user_id` 过滤 |
| `POST /api/orders` | 登录 | `{user_id?, items:[{product_id, quantity}]}`；普通用户忽略 body 的 `user_id`，强制为本人；管理员可替指定用户下单 |
| `POST /api/orders/:id/pay`、`POST /api/orders/:id/cancel` | 登录 | `created → paid` / `created → cancelled`；普通用户只能操作自己的订单，越权 403 |
| `POST /api/orders/:id/ship` | 管理员 | `{tracking_no}`；`paid → shipped`，记录物流单号与发货时间；重复发货/状态不符 409 |
| `POST /api/orders/:id/confirm` | 登录（订单本人或管理员） | `shipped → completed`，记录完成时间；未发货确认 409，他人订单 403 |
| `POST /api/orders/:id/refunds` | 登录（订单本人或管理员） | `{reason}`；对 `paid/shipped/completed` 订单发起**整单**退款申请（金额取订单 `total_cents`）；同一订单最多一条进行中/已通过申请，重复申请 409；成功 201 |
| `GET /api/refunds`、`GET /api/refunds/:id` | 登录 | 普通用户只能看自己的退款申请；管理员可看全部并按 `user_id`、`order_id`、`status` 筛选（`sort/order/limit/offset` 分页） |
| `POST /api/refunds/:id/cancel` | 登录（申请人或管理员） | 撤销待审核申请：`pending → cancelled`，订单状态不变；已处理的申请 409 |
| `POST /api/refunds/:id/approve` | 管理员 | `{note?}`；`pending → approved`，同一事务里订单变 `refunded`、按明细回补整单库存、写 `refunded` 轨迹 |
| `POST /api/refunds/:id/reject` | 管理员 | `{note}`（必填驳回原因）；`pending → rejected`，订单状态不变，买家可以重新申请 |
| `POST /api/orders/:id/reviews` | 登录（订单买家本人） | `{product_id, rating, content}`；只有 `completed` 订单且商品属于该订单时可评价，评分 1–5，内容 1–500 字符；每个订单每种商品只能评价一次（重复 409） |
| `GET /api/reviews`、`GET /api/reviews/:id` | 登录 | 普通用户只能看自己的评价；管理员可看全部并按 `user_id`、`product_id`、`order_id`、`status`、`rating` 筛选；`sort` 支持 `id/rating/created_at/updated_at` |
| `GET /api/products/:id/reviews` | 登录 | 某商品已发布的评价（最新在前）+ `average_rating`、`review_count`；隐藏评价不计入 |
| `PATCH /api/reviews/:id/status` | 管理员 | `{status}`：`published` / `hidden`；隐藏后不出现在商品评价和评分汇总里 |
| `PATCH /api/reviews/:id/reply` | 管理员 | `{reply}`（1–200 字符）；回复评价，再次提交覆盖之前的回复 |
| `GET /health` | 公开 | 数据库健康检查 |

补充：

- 列表分页参数 `limit`（默认 20，最大 100）、`offset`、`q`、`sort`、`order`，排序字段有白名单。
- 创建订单支持 `Idempotency-Key` 请求头（≤128 字符）：同一个用户同一个 key 只真正建一单。
  重放返回 200 且带 `Idempotent-Replay: true`；首次创建 201。
- 错误体统一为 `{ "error": "..." }`，校验错误额外带 `field`，乐观锁冲突额外带 `current_version`。

## 数据模型

- `users`：`id, name, username(唯一,可空), password_hash, active_session_id, role(user/admin), version, created_at, updated_at`
- `categories`：`id, name(唯一), version, created_at, updated_at`
- `products`：`id, name, price_cents, stock, status(on_sale/off_shelf), category_id(可空, 外键→categories), version, created_at, updated_at`
- `orders`：`id, user_id, total_cents, status(created/paid/shipped/completed/cancelled/refunded), idempotency_key, tracking_no, shipped_at, completed_at, created_at, updated_at`；
  唯一索引 `(user_id, idempotency_key)`
- `order_items`：`id, order_id, product_id, product_name, unit_price_cents, quantity`
  （保存下单时的商品名/单价快照，之后改价改名不影响历史订单）
- `order_events`：`id, order_id, action(created/paid/shipped/completed/cancelled/refunded), actor_user_id, note, created_at`
  （订单操作轨迹；`GET /api/orders/:id` 的 `events` 字段按时间顺序返回）
- `refunds`：`id, order_id, user_id, amount_cents, reason, status(pending/approved/rejected/cancelled), admin_note, handled_by, handled_at, created_at, updated_at`；
  部分唯一索引 `refunds_active_order_uidx (order_id) where status in ('pending', 'approved')` 防止同一订单重复退款
- `product_reviews`：`id, order_id, product_id, user_id, rating(1–5), content, status(published/hidden), admin_reply, replied_by, replied_at, created_at, updated_at`；
  唯一约束 `(order_id, product_id)` 保证同一订单里的同一商品只能评价一次

## 设计说明

### 鉴权与权限

- 密码用 bcrypt；登录生成 128 位随机会话 ID 写进 JWT 的 `jti`，同时写入
  `users.active_session_id`。同一账号再次登录会覆盖它，旧 token 的下一次请求立即 401（单会话）。
- `RequireAuth` 每次请求都要核对会话是否有效，并且**从数据库读取当前角色覆盖 token 里的旧 `role`**。
  所以修改角色/降权后立即生效，不用等旧 token 过期；查不清时 fail-closed（503）。
- JWT 只认 HS256，必须带 `exp` 和 `jti`。
- 普通用户与订单的归属隔离在订单 handler 内完成：`user_id` 一律取 token 身份，
  查询/支付/取消他人订单返回 403。管理员可以管理所有订单。
- 公开注册只能创建 `user` 角色；只有管理员能通过 `POST /api/users`、
  `PATCH /api/users/:id/role` 指定角色。

### 并发与一致性

- 用户/商品更新用 `version` 乐观锁：`UPDATE ... WHERE id=$1 AND version=$2`；0 行时区分 404 与 409，并返回 `current_version`。
- 分类同样用 `version` 乐观锁；分类名唯一，重名翻译成 `field=name` 的 400；删除仍有商品的分类会被外键挡住，返回 409。
- 下单在一个事务里：按 `product_id` 升序逐件原子扣库存（`WHERE status='on_sale' AND stock >= qty`）→ 写订单头 → 写明细。
  任何一步失败全部回滚；取消订单在同一事务里改状态并按同一顺序回补库存。
- 订单状态用带 `WHERE status = $from` 的条件 UPDATE 翻转，并发取消只有一个成功。
- 幂等键靠 `(user_id, idempotency_key)` 唯一索引兜底；并发同键时事务回滚后读回已落库的那一单。
- 退款审核用"条件 UPDATE + 事务"保证幂等：同一申请重复/并发审核只成功一次；退款单的部分唯一索引防止同一订单同时出现多条有效申请。

### 订单履约

- 状态机：`created → paid → shipped → completed`，`created` 也可以直接 `→ cancelled`；`paid/shipped/completed` 在退款审核通过后 `→ refunded`（见"售后退款"）。
- `POST /api/orders/:id/ship` 只有管理员能调，要求 `paid` 状态并填写 `tracking_no`（≤64 字符）；同一事务里改状态、
  写 `tracking_no / shipped_at` 并插入一条 `shipped` 轨迹，写轨迹失败会整体回滚。
- `POST /api/orders/:id/confirm` 由订单本人确认收货（管理员可代为确认），只接受 `shipped` 状态，写入 `completed_at` 和轨迹。
- 创建、支付、取消、发货、确认收货都会各写一条 `order_events`，记录操作人和备注（发货备注为快递单号）；
  订单详情 `GET /api/orders/:id` 的 `events` 字段返回完整轨迹。迁移 `00003_order_fulfillment.sql` 会给老订单补上可推断的历史事件。
- 状态变更都使用带 `WHERE status = ...` 的条件 UPDATE，重复支付、重复发货、重复确认都会返回 409，不会重复写轨迹或重复扣库存。

### 售后退款

- 独立领域 `internal/refund`。`refund.Service` 通过窄接口依赖订单域（`order.Repo.Get / Refund / AddEvent`）和商品域（`product.Repo.IncreaseStock`），
  审核在同一个 GORM 事务里完成（`gorm.DB.Transaction`），对应迁移 `00004_refunds.sql`。
- 买家（或管理员代为）对 `paid` / `shipped` / `completed` 的订单发起**整单**退款申请；金额和买家归属直接取订单表的
  `total_cents / user_id`，客户端只能填 `reason`（去掉首尾空白后 1–200 字符），不能篡改退款金额。
- 创建申请在一个 GORM 事务里读取订单的 `total_cents / user_id / status`，确认状态是 `paid/shipped/completed` 后写入；
  部分唯一索引保证同一订单最多一条 `pending`/`approved` 申请，重复申请返回 409。申请被驳回或撤销后可以重新申请，每次都是新退款单。
- 审核通过（`POST /api/refunds/:id/approve`，管理员）在一个事务里依次：
  1. 条件更新退款单 `pending → approved`（同时抢占这一行，重复/并发审核只有一个成功）；
  2. `orders.Refund` 把订单从 `paid/shipped/completed → refunded`；
  3. 按 `product_id` 升序回补订单明细里每件商品的数量（与下单/取消使用相同加锁顺序，避免死锁）；
  4. 写一条 `refunded` 订单轨迹，操作人是审核的管理员，备注含退款单号和金额。
  任何一步失败整体回滚，不会出现"退款通过但库存没退 / 订单状态没变"。
- 驳回（`reject`）必须填写 `note`（≤200 字符），订单状态和库存不变；买家或管理员可以撤销待审核申请（`cancel`）。
  管理员可以代买家申请退款，`refund.user_id` 仍记订单买家，`handled_by` 记最后处理人（审核管理员或撤销操作人）。
- 订单变为 `refunded` 后不能再支付、取消、发货或确认收货，都会返回 409；原有的 `tracking_no / shipped_at / completed_at` 保留为历史记录。
- 前端新增"售后退款"页（所有登录用户可见）：普通用户看到自己的申请并可撤销；管理员可按状态、订单筛选，通过或驳回（驳回时弹窗填原因）。
  订单页对 `paid/shipped/completed` 订单显示"申请退款"按钮并弹出原因表单，订单详情时间线会显示 `refunded` 轨迹。

### 商品评价

- 独立领域 `internal/review`，迁移 `00005_product_reviews.sql`。同一订单里的每种商品只能评价一次（`(order_id, product_id)` 唯一），评分 1–5 星、内容 1–500 字符。
- 只有订单买家本人、订单状态为 `completed`、且商品在订单明细里时才能评价；管理员也不能代写评价。
  service 先读订单给出更明确的 403/409/400；repo 在一个 GORM 事务里用 `SELECT ... FOR UPDATE` 锁住订单行，
  再校验状态和订单明细后插入，唯一约束兜底并发重复评价（`gorm.ErrDuplicatedKey` → 409）。
- 订单退款变成 `refunded` 后不能再提交评价；已经存在的评价不会因为退款自动隐藏（需要管理员手动处理）。
- `GET /api/reviews` 普通用户强制只看自己的评价；管理员可看全部并按 `user_id`、`product_id`、`order_id`、`status`、`rating` 筛选。
  `GET /api/reviews/:id` 只有管理员或评价作者本人可以访问；隐藏的评价只有管理员和作者能看到。
- `GET /api/products/:id/reviews` 只返回 `published` 的评价（按提交时间倒序），并同时返回 `average_rating`（四舍五入到 1 位小数）和 `review_count`；
  平均分和数量也只统计 `published` 的评价，没有评价时为 0。`hidden` 评价不出现在商品评价与评分汇总里。
- 管理员用 `PATCH /api/reviews/:id/status` 隐藏/恢复展示，用 `PATCH /api/reviews/:id/reply` 回复评价（写入 `admin_reply`、`replied_by`、`replied_at`，再次提交覆盖旧回复）。
- 前端新增“商品评价”页：普通用户查看自己的评价；管理员可按商品/用户/状态筛选，并回复、隐藏或恢复评价。
  订单页对本人已完成的订单提供“评价”入口（选择订单里的商品、评分、填写内容）；商品管理页展开每一行可查看平均分和最新 5 条已发布评价。

### 商品分类

- 分类是独立领域（`internal/category`），管理员在“分类管理”页维护；所有登录用户都可以读取分类列表用于商品筛选和下拉选择。
- `products.category_id` 可空，NULL 表示未分类；迁移 `00002_categories.sql` 不改变已有商品的分类状态。
- 商品创建/更新接受 `category_id`：创建时省略或传 0 为未分类；更新时省略保持原样、传 0 清空、传正数归类；不存在的分类返回 400 `category_id`。
- 商品列表支持 `GET /api/products?category_id=<id>`；管理端删除分类时如果分类下还有商品会返回 409，需要先把商品移走或改分类。

### 缓存

- 只缓存用户详情，cache-aside，TTL 30 秒；列表不缓存。
- 未配置 `REDIS_URL` 用带锁和后台清理的进程内 map；配置后用 Redis，并在 Redis 故障时退化为 miss 回源数据库。
- **更新/改角色成功后删除缓存，不写新值**，让下一次读取回源；再配合 30 秒 TTL 限制极端并发下的不一致窗口。
- 多实例部署如果不配 `REDIS_URL`，每个实例各有一份缓存，最多可能旧 30 秒；需要共享缓存请配 Redis。

### 限流与客户端 IP

- 按客户端 IP 的令牌桶：默认 20 req/s、突发 40；429 带 `Retry-After`。
- 未配置 `REDIS_URL` 是进程内限流，多实例各自计算；配置 `REDIS_URL` 后用 Redis Lua 脚本原子完成共享令牌桶
  （时间用 Redis 服务器 `TIME`，实例间不依赖本地时钟）。Redis 运行期故障时降级为本地令牌桶，避免把所有请求拒掉。
- 默认不信任反向代理（`TRUSTED_PROXIES` 为空）；部署在 Nginx 等代理后必须显式配置可信代理 CIDR，
  否则所有请求会按代理 IP 限流；同时也避免客户端伪造 `X-Forwarded-For` 绕过限流。

### 错误映射

`internal/platform/httpx` 是领域错误到 HTTP 状态码的唯一映射点：
400 校验、401 未授权、403 无权限、404 不存在、409 版本/状态/库存/下架/资源被引用冲突、
504 请求超时、500 其他。

## 开发提示

- 修改表结构：在 `internal/platform/db/migrations/` 新增编号更大的迁移文件，不要改已经执行过的历史迁移。
- 数据访问在各业务域的 `repo.go`，统一用 GORM：`gorm.DB.Transaction` 管事务，`gorm.Config{TranslateError: true}`
  把唯一约束 / 外键冲突翻译成 `gorm.ErrDuplicatedKey` / `gorm.ErrForeignKeyViolated`。
- 表结构不用 GORM AutoMigrate，继续在 `internal/platform/db/migrations/` 写 goose 迁移；应用启动时自动执行。
- 前端请求封装在 `web/src/api.ts`：自动带 `Authorization` 和（若配置的）`X-API-Key`；
  非登录接口 401 会清本地会话并跳回登录页。

## 已知边界（有意保留的取舍）

- `VITE_API_KEY` 属于前端构建产物，任何访问者都能看到；它只是粗粒度门禁，真正的用户鉴权靠 JWT。
  高安全场景请只在服务端到服务端之间使用 API Key，并配合 HTTPS、网关鉴权。
- 用户缓存是 cache-aside + TTL；跨实例、跨请求的极端并发下仍可能有最长约 30 秒的脏读窗口，需要更强一致请直接读库。
- 幂等键只记录下单成功的结果，没有实现"请求进行中"的占位锁；并发同键由唯一索引回滚兜底，调用方仍应使用相同 key 重试。
- 订单状态机为 `created → paid → shipped → completed`（created 也可直接 cancelled）；已支付订单不能直接取消，需走售后退款审核，通过后变为 `refunded`。
- 售后退款目前只支持**整单全额**退款，不支持部分金额/部分商品、换货或同一订单多次退款；审核通过即为终态。
- 审核通过即视为商品已退回并回补库存（不管订单此前是 paid、shipped 还是 completed），没有单独的退货物流/收货确认环节。
- 没有接入真实支付渠道：`approved` 只是订单系统内的记账状态，不会真的原路退款；接入真实支付时需要另加退款流水、对账和失败重试。
- 商品评价只能对 `completed` 订单发起，提交后不支持修改、删除；管理员只能回复和隐藏/恢复展示。订单退款后不能再新增评价，已有评价不会自动隐藏。
- 商品评分只统计 `published` 的评价；评价没有图片、匿名、追评等功能，管理员回复只有一条、再次提交会覆盖旧回复。
- 管理员可以在 API 上修改自己的角色（管理界面刻意隐藏了这一操作，避免把自己锁在门外）。
- 当前前端在登录时把用户资料缓存在 localStorage；若角色被别的管理员修改，后端权限立即生效，
  但界面菜单要等下一次刷新（`GET /api/users/me`）才会同步。
