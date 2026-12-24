package model

import (
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const paseoKeyPrefix = "paseo."
const paseoAccountingKeyPrefix = paseoKeyPrefix + "accounting."

var ErrPaseoTokenUnavailable = errors.New("Paseo accounting is unavailable")

func IsPaseoTokenKey(key string) bool {
	return len(key) >= len(paseoKeyPrefix) && strings.EqualFold(key[:len(paseoKeyPrefix)], paseoKeyPrefix)
}

func visibleUserTokens(db *gorm.DB, userID int) *gorm.DB {
	return db.Where("user_id = ?", userID).
		Where(clause.Not(clause.Like{Column: clause.Column{Name: "key"}, Value: paseoKeyPrefix + "%"}))
}

// PaseoAccountingToken supplies the stable server-only row used by relay
// accounting. Office validates the workload identity before this is called.
func PaseoAccountingToken(userID int) (*Token, error) {
	db := DB.Session(&gorm.Session{Logger: logger.Discard})
	lookup := func(tx *gorm.DB) *gorm.DB {
		return tx.Where("user_id = ?", userID).
			Where(clause.Like{Column: clause.Column{Name: "key"}, Value: paseoAccountingKeyPrefix + "%"})
	}
	var token Token
	err := lookup(db).First(&token).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = db.Transaction(func(tx *gorm.DB) error {
			// Take SQLite's write lock before reading a snapshot.
			if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
				if err := tx.Model(&User{}).Where("id = ?", userID).
					UpdateColumn("id", gorm.Expr("id")).Error; err != nil {
					return err
				}
			}
			var owner User
			if err := lockForUpdate(tx).Select("id", "status").First(&owner, userID).Error; err != nil {
				return err
			}
			if owner.Status != common.UserStatusEnabled {
				return ErrPaseoTokenUnavailable
			}
			if err := lookup(tx).First(&token).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			key, err := common.GenerateKey()
			if err != nil {
				return err
			}
			now := common.GetTimestamp()
			token = Token{
				UserId: userID, Key: paseoAccountingKeyPrefix + key,
				Name: "Paseo workspace", Status: common.TokenStatusEnabled,
				CreatedTime: now, AccessedTime: now, ExpiredTime: -1,
				UnlimitedQuota: true,
			}
			return tx.Create(&token).Error
		})
	}
	if err != nil {
		return nil, err
	}
	if token.Status != common.TokenStatusEnabled {
		return nil, ErrPaseoTokenUnavailable
	}
	return &token, nil
}
