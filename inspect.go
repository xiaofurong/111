package main

import (
	"fmt"
	"log"

	"github.com/glebarez/sqlite" // 纯Go驱动
	"gorm.io/gorm"
)

func main() {
	// 这里填你的数据库文件名
	dbName := "resources.db"

	fmt.Printf("正在尝试打开数据库: %s ...\n", dbName)
	db, err := gorm.Open(sqlite.Open(dbName), &gorm.Config{})
	if err != nil {
		log.Fatalf("打开失败: %v\n请确认 %s 文件在当前文件夹下！", err, dbName)
	}
	fmt.Println("数据库连接成功！正在读取表结构...\n")

	// 1. 获取所有表名
	var tables []string
	// SQLite 系统表查询
	db.Raw("SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'").Scan(&tables)

	if len(tables) == 0 {
		fmt.Println("⚠️  数据库是空的，或者没有普通数据表。")
		return
	}

	// 2. 遍历表，获取字段信息
	for _, tableName := range tables {
		fmt.Printf("======== 发现数据表: 【%s】 ========\n", tableName)
		
		var columns []struct {
			Cid  int
			Name string
			Type string
		}
		// 获取表结构
		db.Raw(fmt.Sprintf("PRAGMA table_info('%s')", tableName)).Scan(&columns)

		fmt.Printf("字段列表:\n")
		for _, col := range columns {
			fmt.Printf("  - 列名: %-15s (类型: %s)\n", col.Name, col.Type)
		}
		fmt.Println("")
		
		// 尝试读取第一条数据看看
		var count int64
		db.Table(tableName).Count(&count)
		fmt.Printf("  (表中共有 %d 条数据)\n\n", count)
	}
	
	fmt.Println("请将以上内容复制并发送给我！")
}