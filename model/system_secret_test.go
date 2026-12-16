package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupSessionSecretTest(t *testing.T, sessionFromEnv, cryptoFromEnv bool) {
	t.Helper()
	oldSession, oldCrypto := common.SessionSecret, common.CryptoSecret
	oldSessionFromEnv, oldCryptoFromEnv := common.SessionSecretFromEnv, common.CryptoSecretFromEnv
	require.NoError(t, DB.Migrator().DropTable(&SystemSecret{}))
	common.SessionSecret = "env-session-secret"
	common.CryptoSecret = "env-crypto-secret"
	common.SessionSecretFromEnv = sessionFromEnv
	common.CryptoSecretFromEnv = cryptoFromEnv
	t.Cleanup(func() {
		common.SessionSecret, common.CryptoSecret = oldSession, oldCrypto
		common.SessionSecretFromEnv, common.CryptoSecretFromEnv = oldSessionFromEnv, oldCryptoFromEnv
		_ = DB.Migrator().DropTable(&SystemSecret{})
	})
}

func TestInitSessionSecretPersistsAndReusesSecret(t *testing.T) {
	setupSessionSecretTest(t, false, false)

	require.NoError(t, InitSessionSecret())
	first := common.SessionSecret
	assert.Len(t, first, 64)
	assert.Equal(t, first, common.CryptoSecret)

	// Simulate a restart: the process starts with a fresh random secret.
	common.SessionSecret = "random-after-restart"
	common.CryptoSecret = "random-after-restart"
	require.NoError(t, InitSessionSecret())
	assert.Equal(t, first, common.SessionSecret)
	assert.Equal(t, first, common.CryptoSecret)

	var count int64
	require.NoError(t, DB.Model(&SystemSecret{}).Count(&count).Error)
	assert.Equal(t, int64(1), count)
}

func TestInitSessionSecretKeepsExistingRow(t *testing.T) {
	setupSessionSecretTest(t, false, false)
	require.NoError(t, DB.AutoMigrate(&SystemSecret{}))
	require.NoError(t, DB.Create(&SystemSecret{Name: sessionSecretName, Value: "shared-by-other-node"}).Error)

	require.NoError(t, InitSessionSecret())
	assert.Equal(t, "shared-by-other-node", common.SessionSecret)
}

func TestInitSessionSecretKeepsExplicitCryptoSecret(t *testing.T) {
	setupSessionSecretTest(t, false, true)

	require.NoError(t, InitSessionSecret())
	assert.NotEqual(t, "env-session-secret", common.SessionSecret)
	assert.Equal(t, "env-crypto-secret", common.CryptoSecret)
}

func TestInitSessionSecretSkipsTableWhenConfiguredByEnv(t *testing.T) {
	setupSessionSecretTest(t, true, false)

	require.NoError(t, InitSessionSecret())
	assert.Equal(t, "env-session-secret", common.SessionSecret)
	assert.Equal(t, "env-crypto-secret", common.CryptoSecret)
	assert.False(t, DB.Migrator().HasTable(&SystemSecret{}))
}
