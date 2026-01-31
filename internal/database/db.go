package database

import (
	"log"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// Resource 
type Resource struct {
	// === 1. 数据库中真实存在的列 ===
	ID        uint      `gorm:"primaryKey;column:id"`
	ChannelID int64     `gorm:"column:channel_id;<-:create"`
	MessageID int64     `gorm:"column:message_id;<-:create"`
	Content   string    `gorm:"column:content;<-:create"`
	Link      string    `gorm:"column:link;index;<-:create"`
	IsPinned  bool      `gorm:"column:is_pinned;<-:create"`
	CreatedAt time.Time `gorm:"column:created_at;<-:create"`

	// 核心字段：有效性 (0=死链, 1=有效)
	IsValid      bool      `gorm:"column:is_valid"`      
	
	// === 2. 内存临时字段 OR 不存在的字段 ===
	// 加上 gorm:"-" 标签，彻底屏蔽！
	UpdatedAt    time.Time `gorm:"-"` // 【修改点】标记为忽略，不读也不写
	CheckStatus  string    `gorm:"-"` 
	CheckElapsed int64     `gorm:"-"`
	CheckInfo    string    `gorm:"-"`
}

func (Resource) TableName() string {
	return "resources"
}

type Manager struct {
	DB *gorm.DB
}

func NewManager(dbPath string) (*Manager, error) {
	dsn := dbPath + "?_journal_mode=WAL&_busy_timeout=5000"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		SkipDefaultTransaction: true,
	})
	if err != nil {
		return nil, err
	}
	return &Manager{DB: db}, nil
}

func (m *Manager) GetAllResources() ([]Resource, error) {
	var list []Resource
	result := m.DB.Where("link IS NOT NULL AND link != ''").Order("id desc").Find(&list)
	return list, result.Error
}

// BatchUpdateStatus 批量更新状态
func (m *Manager) BatchUpdateStatus(items []Resource) error {
	return m.DB.Transaction(func(tx *gorm.DB) error {
		count := 0
		for _, item := range items {
			// === 核心修复 ===
			// 1. 去掉了 "updated_at"
			// 2. 仅保留 "is_valid"
			result := tx.Model(&Resource{}).
				Where("link = ?", item.Link).
				Select("is_valid"). // 只选择 is_valid 这一列
				Updates(map[string]interface{}{
					"is_valid": item.IsValid,
				})
			
			if result.Error != nil {
				log.Printf("【数据库错误】更新链接 %s 失败: %v", item.Link, result.Error)
			}
			if result.RowsAffected > 0 {
				count++
			}
		}
		log.Printf(">>> 数据库批处理完成：尝试更新 %d 条，实际生效 %d 条", len(items), count)
		return nil
	})
}

// DeleteInvalid 删除死链
func (m *Manager) DeleteInvalid() (int64, error) {
	// 删除 is_valid = 0 的记录
	result := m.DB.Where("is_valid = ?", false).Delete(&Resource{})
	log.Printf(">>> 执行删除死链：删除了 %d 条记录", result.RowsAffected)
	return result.RowsAffected, result.Error
}

func (m *Manager) BatchInsert(links []string) (int64, error) {
	var resources []Resource
	now := time.Now()
	for _, l := range links {
		if l == "" { continue }
		resources = append(resources, Resource{
			Link:        l,
			IsValid:     true,
			CreatedAt:   now,
		})
	}
	result := m.DB.CreateInBatches(resources, 100)
	return result.RowsAffected, result.Error
}