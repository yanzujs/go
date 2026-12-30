package user

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"gindemo/internal/platform/sqlutil"
)

// userRow 是 users 表的 GORM 持久化模型。
// 领域模型 User 不包含 password_hash / active_session_id，避免它们被 JSON 序列化或写进缓存。
type userRow struct {
	ID              int64
	Name            string
	Username        *string
	PasswordHash    *string
	ActiveSessionID *string
	Role            string
	Version         int64
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (userRow) TableName() string { return "users" }

// Repo 只负责数据库访问：所有查询和写入都通过 GORM 完成，并把数据库错误翻译成领域错误。
type Repo struct {
	db *gorm.DB
}

func NewRepo(db *gorm.DB) *Repo {
	return &Repo{db: db}
}

func userFromRow(u userRow) *User {
	username := ""
	if u.Username != nil {
		username = *u.Username
	}
	return &User{
		ID:        u.ID,
		Name:      u.Name,
		Username:  username,
		Role:      u.Role,
		Version:   u.Version,
		CreatedAt: u.CreatedAt,
		UpdatedAt: u.UpdatedAt,
	}
}

// List 返回一页数据和过滤后的总条数。
// 排序字段和方向由 Service 在进入 Repo 前用白名单校验。
func (r *Repo) List(ctx context.Context, f ListFilter) ([]User, int, error) {
	pattern := sqlutil.LikePattern(f.Query)
	base := func() *gorm.DB {
		return r.db.WithContext(ctx).Model(&userRow{}).Where("name ILIKE ? ESCAPE '\\'", pattern)
	}

	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("统计用户总数: %w", err)
	}

	sortBy, sortDir := f.SortBy, f.Order
	if sortBy == "" {
		sortBy = "id"
	}
	if sortDir == "" {
		sortDir = "asc"
	}
	var rows []userRow
	if err := base().Order(sortBy + " " + sortDir).Limit(f.Limit).Offset(f.Offset).Find(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("查询用户列表: %w", err)
	}
	users := make([]User, 0, len(rows))
	for _, row := range rows {
		users = append(users, *userFromRow(row))
	}
	return users, int(total), nil
}

func (r *Repo) Get(ctx context.Context, id int64) (*User, error) {
	var row userRow
	err := r.db.WithContext(ctx).First(&row, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询用户 %d: %w", id, err)
	}
	return userFromRow(row), nil
}

// GetByUsername 是登录专用查询：一次拿到用户和密码哈希。
// 哈希单独返回而不是塞进 User，避免它被 JSON 序列化或写进缓存。
func (r *Repo) GetByUsername(ctx context.Context, username string) (*User, string, error) {
	var row userRow
	err := r.db.WithContext(ctx).Where("username = ?", username).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", fmt.Errorf("按用户名查询用户 %q: %w", username, err)
	}
	hash := ""
	if row.PasswordHash != nil {
		hash = *row.PasswordHash
	}
	return userFromRow(row), hash, nil
}

// CreateUser 建一个可登录的普通账号。密码只收哈希，明文永远不进这一层。
func (r *Repo) CreateUser(ctx context.Context, username, passwordHash string) (*User, error) {
	return r.CreateCredential(ctx, username, username, passwordHash, RoleUser)
}

// CreateCredential 建一个可登录账号：显示名和登录名可以不同，角色由调用方给定。
// 唯一索引才是用户名的最终裁判：撞了翻译成 field=username 的 400。
func (r *Repo) CreateCredential(ctx context.Context, name, username, passwordHash, role string) (*User, error) {
	row := userRow{
		Name:         name,
		Username:     &username,
		PasswordHash: &passwordHash,
		Role:         role,
		Version:      1,
	}
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return nil, invalid("username", "用户名已被使用")
		}
		return nil, fmt.Errorf("创建账号 %q: %w", username, err)
	}
	return userFromRow(row), nil
}

// UpsertCredential 建一个指定角色的可登录账号。用户名已存在就什么也不做，
// 这样每次启动都跑一遍也不会把用户后来改的密码重置掉。
// 返回 true 表示这次真的创建了新账号。
func (r *Repo) UpsertCredential(ctx context.Context, username, hash, role string) (bool, error) {
	row := userRow{
		Name:         username,
		Username:     &username,
		PasswordHash: &hash,
		Role:         role,
		Version:      1,
	}
	res := r.db.WithContext(ctx).
		Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "username"}}, DoNothing: true}).
		Create(&row)
	if res.Error != nil {
		return false, fmt.Errorf("创建登录账号 %q: %w", username, res.Error)
	}
	return res.RowsAffected > 0, nil
}

// EnsureRole 把指定用户名的账号角色改成 role，只动角色，不碰密码和其它资料。
func (r *Repo) EnsureRole(ctx context.Context, username, role string) error {
	res := r.db.WithContext(ctx).Model(&userRow{}).Where("username = ?", username).UpdateColumn("role", role)
	if res.Error != nil {
		return fmt.Errorf("更新账号 %q 的角色: %w", username, res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// SetActiveSession 把用户当前的登录会话换成 sessionID。
// 同一账号后一次登录直接覆盖前一次，旧 token 的 jti 对不上，下一次请求就会被踢下线。
// 故意不改 version / updated_at：登录不算修改用户资料，不该影响乐观锁。
func (r *Repo) SetActiveSession(ctx context.Context, userID int64, sessionID string) error {
	res := r.db.WithContext(ctx).Model(&userRow{}).Where("id = ?", userID).UpdateColumn("active_session_id", sessionID)
	if res.Error != nil {
		return fmt.Errorf("更新用户 %d 的会话: %w", userID, res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// IsSessionActive 判断 sessionID 是否仍是该用户当前唯一有效的会话。
// 用户不存在、从未登录、或者已被更新的登录顶掉，都返回 false。
func (r *Repo) IsSessionActive(ctx context.Context, userID int64, sessionID string) (bool, error) {
	if sessionID == "" {
		return false, nil
	}
	var n int64
	err := r.db.WithContext(ctx).Model(&userRow{}).
		Where("id = ? AND active_session_id = ?", userID, sessionID).
		Count(&n).Error
	if err != nil {
		return false, fmt.Errorf("查询用户 %d 的会话: %w", userID, err)
	}
	return n > 0, nil
}

// CurrentRole 返回用户此刻在数据库里的角色。鉴权中间件每次请求都用它覆盖
// token 里的角色快照，所以角色被修改后立即生效。
func (r *Repo) CurrentRole(ctx context.Context, userID int64) (string, error) {
	var row userRow
	err := r.db.WithContext(ctx).Select("role").First(&row, userID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("查询用户 %d 的角色: %w", userID, err)
	}
	return row.Role, nil
}

// CountLoginAdmins 返回"既有登录名又有密码哈希"的管理员数量。
func (r *Repo) CountLoginAdmins(ctx context.Context) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&userRow{}).
		Where("role = ? AND username IS NOT NULL AND password_hash IS NOT NULL", RoleAdmin).
		Count(&n).Error
	if err != nil {
		return 0, fmt.Errorf("统计可登录管理员: %w", err)
	}
	return n, nil
}

func (r *Repo) Create(ctx context.Context, name string) (*User, error) {
	row := userRow{Name: name, Role: RoleUser, Version: 1}
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		return nil, fmt.Errorf("创建用户: %w", err)
	}
	return userFromRow(row), nil
}

// Update 用乐观锁实现：只有客户端手里的版本和库里一致才更新。
func (r *Repo) Update(ctx context.Context, id int64, name string, version int64) (*User, error) {
	return r.updateWithVersion(ctx, id, version, map[string]any{"name": name})
}

// UpdateRole 修改角色并做乐观锁检查。允许的角色值由 service 白名单校验。
func (r *Repo) UpdateRole(ctx context.Context, id int64, role string, version int64) (*User, error) {
	return r.updateWithVersion(ctx, id, version, map[string]any{"role": role})
}

func (r *Repo) updateWithVersion(ctx context.Context, id int64, version int64, fields map[string]any) (*User, error) {
	fields["version"] = gorm.Expr("version + 1")
	fields["updated_at"] = gorm.Expr("now()")

	var out userRow
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&userRow{}).Where("id = ? AND version = ?", id, version).Updates(fields)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			var cur userRow
			if err := tx.Select("version").First(&cur, id).Error; err != nil {
				return err
			}
			return &ConflictError{CurrentVersion: cur.Version}
		}
		return tx.First(&out, id).Error
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		if errors.Is(err, ErrConflict) {
			return nil, err
		}
		return nil, fmt.Errorf("更新用户 %d: %w", id, err)
	}
	return userFromRow(out), nil
}

func (r *Repo) Delete(ctx context.Context, id int64) error {
	res := r.db.WithContext(ctx).Delete(&userRow{}, id)
	if res.Error != nil {
		if errors.Is(res.Error, gorm.ErrForeignKeyViolated) {
			return fmt.Errorf("%w: 该用户名下还有订单，不能删除", ErrInUse)
		}
		return fmt.Errorf("删除用户 %d: %w", id, res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// CreateBatch 用 GORM 事务保证"要么全成功，要么一条都不写"。
func (r *Repo) CreateBatch(ctx context.Context, names []string) ([]User, error) {
	users := make([]User, 0, len(names))
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, name := range names {
			row := userRow{Name: name, Role: RoleUser, Version: 1}
			if err := tx.Create(&row).Error; err != nil {
				return fmt.Errorf("批量插入 %q: %w", name, err)
			}
			users = append(users, *userFromRow(row))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return users, nil
}
