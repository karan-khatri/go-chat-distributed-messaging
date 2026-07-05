package database

import (
	"time"

	"gorm.io/gorm"
)

// ConfigurePool sets sane connection-pool limits on the underlying sql.DB.
// Call once after gorm.Open to prevent connection exhaustion under load.
func ConfigurePool(db *gorm.DB) error {
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	sqlDB.SetMaxOpenConns(50)
	sqlDB.SetMaxIdleConns(25)
	sqlDB.SetConnMaxLifetime(5 * time.Minute)
	sqlDB.SetConnMaxIdleTime(2 * time.Minute)
	return nil
}
