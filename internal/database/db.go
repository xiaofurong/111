package database

import (
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// Resource 严格对应你 SQLiteStudio 截图中的表结构
type Resource struct {
	// === 1. 原始数据区 (核心修改点) ===
	// 标签 <-:create 表示：
	// 1. INSERT (插入新数据) 时：允许写入！
	// 2. UPDATE (更新状态) 时：禁止写入！(保护数据)
	ID        uint      `gorm:"primaryKey;column:id"`
	ChannelID int64     `gorm:"column:channel_id;<-:create"` // 仅创建时可写
	MessageID int64     `gorm:"column:message_id;<-:create"` // 仅创建时可写
	Content   string    `gorm:"column:content;<-:create"`    // 仅创建时可写
	Link      string    `gorm:"column:link;index;<-:create"` // 仅创建时可写
	IsPinned  bool      `gorm:"column:is_pinned;<-:create"`  // 仅创建时可写
	CreatedAt time.Time `gorm:"column:created_at;<-:create"` // 仅创建时可写

	// === 2. 状态区 (这是检测程序主要维护的字段) ===
	// 默认允许读写
	IsValid      bool      `gorm:"column:is_valid"`      
	
	// === 3. 软件辅助显示区 ===
	CheckStatus  string    `gorm:"column:check_status"`
	CheckElapsed int64     `gorm:"column:check_elapsed"`
	CheckInfo    string    `gorm:"column:check_info"`
	UpdatedAt    time.Time `gorm:"column:updated_at"`
}

func (Resource) TableName() string {
	return "resources"
}

type Manager struct {
	DB *gorm.DB
}

func NewManager(dbPath string) (*Manager, error) {
	// WAL 模式 + 忙碌超时设置 (提升并发性能)
	dsn := dbPath + "?_journal_mode=WAL&_busy_timeout=5000"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		SkipDefaultTransaction: true,
	})
	if err != nil {
		return nil, err
	}
	
	// 不自动迁移，保护表结构
	return &Manager{DB: db}, err
}

func (m *Manager) GetAllResources() ([]Resource, error) {
	var list []Resource
	// 读取所有非空链接
	result := m.DB.Where("link IS NOT NULL AND link != ''").Order("id desc").Find(&list)
	return list, result.Error
}

// BatchUpdateStatus 批量更新状态 (只更新检测结果，受 <-:create 保护)
func (m *Manager) BatchUpdateStatus(items []Resource) error {
	return m.DB.Transaction(func(tx *gorm.DB) error {
		for _, item := range items {
			// 这里的双重保护机制：
			// 1. Struct 里的 <-:create 标签，让 GORM 知道这些字段在 Update 时是“隐身”的。
			// 2. 这里显式 Select，只允许更新指定的 5 个字段。
			tx.Model(&Resource{}).
				Where("link = ?", item.Link).
				Select("is_valid", "check_status", "check_elapsed", "check_info", "updated_at").
				Updates(map[string]interface{}{
					"is_valid":      item.IsValid,
					"check_status":  item.CheckStatus,
					"check_elapsed": item.CheckElapsed,
					"check_info":    item.CheckInfo,
					"updated_at":    time.Now(),
				})
		}
		return nil
	})
}

// DeleteInvalid 删除死链
func (m *Manager) DeleteInvalid() (int64, error) {
	// 仅删除 is_valid = 0 的记录
	result := m.DB.Where("is_valid = ?", false).Delete(&Resource{})
	return result.RowsAffected, result.Error
}

// BatchInsert 导入新数据 (保留给未来爬虫使用)
func (m *Manager) BatchInsert(links []string) (int64, error) {
	// 注意：如果你有完整的爬虫数据（包含标题、频道ID等），
	// 你需要修改这个函数的入参，传入完整的 []Resource 结构体。
	// 目前这个函数仅用于简单的“文本导入链接”。
	
	var resources []Resource
	now := time.Now()
	for _, l := range links {
		if l == "" { continue }
		resources = append(resources, Resource{
			Link:        l,
			CheckStatus: "待检测",
			IsValid:     true, // 默认为有效
			CreatedAt:   now,  // <-:create 允许写入这个时间
			// Content: "爬虫填入的内容", // <-:create 允许写入这个内容
		})
	}
	result := m.DB.CreateInBatches(resources, 100)
	return result.RowsAffected, result.Error
}