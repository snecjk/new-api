package model

import (
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm/clause"
)

const sessionSecretName = "session_secret"

// SystemSecret stores process-wide secrets that must stay stable across
// restarts and across nodes sharing the same database. It is intentionally
// kept out of the options table so it never reaches OptionMap or admin APIs.
type SystemSecret struct {
	Name      string `gorm:"primaryKey;size:64"`
	Value     string `gorm:"type:text;not null"`
	CreatedAt int64  `gorm:"bigint"`
}

// InitSessionSecret makes the session signing secret stable when SESSION_SECRET
// is not configured: the first node to start persists a random secret and every
// later start (and every node sharing the database) reuses it.
func InitSessionSecret() error {
	if common.SessionSecretFromEnv {
		return nil
	}
	// Every node migrates this table: slave nodes skip migrateDB but may start first.
	if err := DB.AutoMigrate(&SystemSecret{}); err != nil {
		return err
	}
	generated, err := common.GenerateRandomCharsKey(64)
	if err != nil {
		return err
	}
	candidate := SystemSecret{Name: sessionSecretName, Value: generated, CreatedAt: time.Now().Unix()}
	if err := DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&candidate).Error; err != nil {
		return err
	}
	// Re-read so concurrent first starts all converge on the winning row.
	var stored SystemSecret
	if err := DB.Where("name = ?", sessionSecretName).First(&stored).Error; err != nil {
		return err
	}
	if stored.Value == "" {
		return errors.New("persisted session secret is empty")
	}
	common.ApplyPersistedSessionSecret(stored.Value)
	return nil
}
