package model

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func TestPaseoTokenDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var driver gorm.Dialector
			switch dialect {
			case "sqlite":
				driver = sqlite.Open(filepath.Join(t.TempDir(), "paseo.db") + "?_pragma=busy_timeout(30000)&_pragma=journal_mode(WAL)")
			case "mysql":
				dsn := os.Getenv("TEST_MYSQL_DSN")
				if dsn == "" {
					t.Skip("TEST_MYSQL_DSN is not configured")
				}
				driver = mysql.Open(dsn)
			case "postgres":
				dsn := os.Getenv("TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("TEST_POSTGRES_DSN is not configured")
				}
				driver = postgres.Open(dsn)
			}
			db, err := gorm.Open(driver, &gorm.Config{NamingStrategy: schema.NamingStrategy{TablePrefix: "paseo_token_test_"}})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(4)
			previousDB, previousType := DB, common.MainDatabaseType()
			DB = db
			common.SetMainDatabaseType(common.DatabaseType(dialect))
			t.Cleanup(func() {
				DB = previousDB
				common.SetMainDatabaseType(previousType)
				assert.NoError(t, db.Migrator().DropTable(&Token{}, &User{}))
				assert.NoError(t, sqlDB.Close())
			})
			require.NoError(t, db.AutoMigrate(&User{}, &Token{}))
			owner := User{Username: "paseo-test", AffCode: "paseo-test", Status: common.UserStatusEnabled}
			require.NoError(t, db.Create(&owner).Error)

			const launchers = 8
			type result struct {
				token *Token
				err   error
			}
			start := make(chan struct{})
			results := make(chan result, launchers)
			for range launchers {
				go func() {
					<-start
					token, err := GetOrCreatePaseoToken(owner.Id, "")
					results <- result{token: token, err: err}
				}()
			}
			close(start)
			launchResults := make([]result, 0, launchers)
			for range launchers {
				launchResults = append(launchResults, <-results)
			}
			require.NoError(t, launchResults[0].err)
			first := launchResults[0].token
			for _, launch := range launchResults {
				require.NoError(t, launch.err)
				require.Equal(t, first.Id, launch.token.Id)
				require.True(t, first.Key == launch.token.Key, "concurrent launch reused the issued credential")
			}

			require.NoError(t, db.Model(first).Update("expired_time", common.GetTimestamp()-1).Error)
			rotated, err := GetOrCreatePaseoToken(owner.Id, "")
			require.NoError(t, err)
			require.NotEqual(t, first.Id, rotated.Id)
			require.True(t, first.Key != rotated.Key, "an expired key must be replaced")
			var count int64
			require.NoError(t, db.Model(&Token{}).Where("user_id = ?", owner.Id).Count(&count).Error)
			require.EqualValues(t, 1, count)
			require.ErrorIs(t, db.First(&Token{}, first.Id).Error, gorm.ErrRecordNotFound)

			require.NoError(t, db.Model(rotated).Update("status", common.TokenStatusDisabled).Error)
			_, err = GetOrCreatePaseoToken(owner.Id, "")
			require.ErrorIs(t, err, ErrPaseoTokenUnavailable)
		})
	}
}
