package xdb

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAESEncrypterRoundTrip(t *testing.T) {
	enc, err := NewAESEncrypter([]byte("0123456789abcdef0123456789abcdef"))
	require.NoError(t, err)

	cipher, err := enc.EncryptString("top secret")
	require.NoError(t, err)
	assert.NotEqual(t, "top secret", cipher)

	plain, err := enc.DecryptString(cipher)
	require.NoError(t, err)
	assert.Equal(t, "top secret", plain)

	other, err := NewAESEncrypter([]byte("abcdef0123456789abcdef0123456789"))
	require.NoError(t, err)
	_, err = other.DecryptString(cipher)
	assert.Error(t, err)

	_, err = enc.DecryptString("!!!")
	assert.Error(t, err)
	_, err = enc.DecryptString("YQ")
	assert.Error(t, err)
}

func TestEncryptedScanAndDecrypt(t *testing.T) {
	enc, err := NewAESEncrypter([]byte("0123456789abcdef0123456789abcdef"))
	require.NoError(t, err)

	cipher, err := enc.EncryptString("secret")
	require.NoError(t, err)
	var s Encrypted[string]
	require.NoError(t, s.Scan(cipher))
	require.NoError(t, s.decryptValue(enc))
	assert.Equal(t, "secret", s.Value)

	codesCipher, err := enc.EncryptString(`["a","b"]`)
	require.NoError(t, err)
	var codes Encrypted[[]string]
	require.NoError(t, codes.Scan([]byte(codesCipher)))
	require.NoError(t, codes.decryptValue(enc))
	assert.Equal(t, []string{"a", "b"}, codes.Value)

	var nullable Encrypted[[]string]
	require.NoError(t, nullable.Scan(nil))
	require.NoError(t, nullable.decryptValue(enc))
	assert.Nil(t, nullable.Value)

	var bad Encrypted[string]
	require.NoError(t, bad.Scan(cipher))
	err = bad.decryptValue(nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "WithEncrypter")

	require.Error(t, bad.Scan(42))
}

func TestEncryptArgs(t *testing.T) {
	enc, err := NewAESEncrypter([]byte("0123456789abcdef0123456789abcdef"))
	require.NoError(t, err)

	args, err := encryptArgs([]any{Encrypted[string]{Value: "a"}, 1}, enc)
	require.NoError(t, err)
	require.Len(t, args, 2)
	plain, err := enc.DecryptString(args[0].(string))
	require.NoError(t, err)
	assert.Equal(t, "a", plain)
	assert.Equal(t, 1, args[1])

	args, err = encryptArgs([]any{(*Encrypted[[]string])(nil)}, enc)
	require.NoError(t, err)
	assert.Nil(t, args[0])

	_, err = encryptArgs([]any{Encrypted[string]{Value: "a"}}, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "WithEncrypter")
}
