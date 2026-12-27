package xdb

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"sync"

	"database/sql"
	"github.com/jmoiron/sqlx"
)

// Encrypter encrypts and decrypts values stored in encrypted columns.
type Encrypter interface {
	EncryptString(plaintext string) (string, error)
	DecryptString(ciphertext string) (string, error)
}

// AESEncrypter encrypts values with AES-GCM and encodes the nonce+ciphertext as base64.
type AESEncrypter struct {
	aead cipher.AEAD
}

// NewAESEncrypter creates an AES-GCM encrypter from a 16, 24, or 32 byte key.
func NewAESEncrypter(key []byte) (*AESEncrypter, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &AESEncrypter{aead: aead}, nil
}

// EncryptString encrypts plaintext with a random nonce and returns base64 text.
func (e *AESEncrypter) EncryptString(plaintext string) (string, error) {
	nonce := make([]byte, e.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := e.aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.RawStdEncoding.EncodeToString(sealed), nil
}

// DecryptString decodes base64 ciphertext and decrypts it.
func (e *AESEncrypter) DecryptString(ciphertext string) (string, error) {
	raw, err := base64.RawStdEncoding.DecodeString(ciphertext)
	if err != nil {
		return "", err
	}
	nonceSize := e.aead.NonceSize()
	if len(raw) < nonceSize {
		return "", fmt.Errorf("xdb: encrypted value is too short")
	}
	nonce, payload := raw[:nonceSize], raw[nonceSize:]
	plain, err := e.aead.Open(nil, nonce, payload, nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// Encrypted wraps a value that is encrypted when bound and decrypted when
// scanned. Non-string values are JSON-encoded before encryption. Use a pointer
// field (such as *Encrypted[[]string]) to represent NULL.
type Encrypted[T any] struct {
	Value      T
	ciphertext string
	valid      bool
}

func encodeEncryptedValue[T any](v T) (string, error) {
	if s, ok := any(v).(string); ok {
		return s, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func decodeEncryptedValue[T any](text string, dst *T) error {
	if p, ok := any(dst).(*string); ok {
		*p = text
		return nil
	}
	return json.Unmarshal([]byte(text), dst)
}

func (e Encrypted[T]) encryptedPlaintext() (string, bool, error) {
	plain, err := encodeEncryptedValue(e.Value)
	return plain, true, err
}

// Scan stores ciphertext until the surrounding query decrypts it.
func (e *Encrypted[T]) Scan(src any) error {
	if src == nil {
		var zero T
		e.Value = zero
		e.ciphertext = ""
		e.valid = false
		return nil
	}
	switch v := src.(type) {
	case string:
		e.ciphertext = v
	case []byte:
		e.ciphertext = string(v)
	default:
		return fmt.Errorf("xdb: encrypted column holds %T, want text", src)
	}
	e.valid = true
	return nil
}

type encryptedColumn interface {
	decryptValue(Encrypter) error
}

func (e *Encrypted[T]) decryptValue(enc Encrypter) error {
	if !e.valid {
		return nil
	}
	if enc == nil {
		return fmt.Errorf("xdb: encrypted column requires an Encrypter; set one with DB.WithEncrypter")
	}
	plain, err := enc.DecryptString(e.ciphertext)
	if err != nil {
		return fmt.Errorf("xdb: decrypt value: %w", err)
	}
	if err := decodeEncryptedValue(plain, &e.Value); err != nil {
		return fmt.Errorf("xdb: decode decrypted value: %w", err)
	}
	e.ciphertext = ""
	e.valid = false
	return nil
}

type encryptedArgument interface {
	encryptedPlaintext() (string, bool, error)
}

func encryptArgs(args []any, enc Encrypter) ([]any, error) {
	if len(args) == 0 {
		return args, nil
	}
	out := args
	copied := false
	copyIfNeeded := func() {
		if !copied {
			out = append([]any(nil), args...)
			copied = true
		}
	}
	for i, arg := range args {
		ev, ok := arg.(encryptedArgument)
		if !ok {
			continue
		}
		if arg == nil || reflect.ValueOf(arg).Kind() == reflect.Ptr && reflect.ValueOf(arg).IsNil() {
			copyIfNeeded()
			out[i] = nil
			continue
		}
		plain, valid, err := ev.encryptedPlaintext()
		if err != nil {
			return nil, fmt.Errorf("xdb: encode encrypted value: %w", err)
		}
		if !valid {
			copyIfNeeded()
			out[i] = nil
			continue
		}
		if enc == nil {
			return nil, fmt.Errorf("xdb: encrypted value requires an Encrypter; set one with DB.WithEncrypter")
		}
		ciphertext, err := enc.EncryptString(plain)
		if err != nil {
			return nil, fmt.Errorf("xdb: encrypt value: %w", err)
		}
		copyIfNeeded()
		out[i] = ciphertext
	}
	return out, nil
}

var encryptedColumnType = reflect.TypeFor[encryptedColumn]()
var encryptedTypeCache sync.Map

func typeHasEncryptedFields(t reflect.Type) bool {
	if v, ok := encryptedTypeCache.Load(t); ok {
		return v.(bool)
	}
	result := hasEncryptedFieldsWalk(t, map[reflect.Type]bool{})
	encryptedTypeCache.Store(t, result)
	return result
}

func hasEncryptedFieldsWalk(t reflect.Type, seen map[reflect.Type]bool) bool {
	if t == nil {
		return false
	}
	if t.Implements(encryptedColumnType) || reflect.PointerTo(t).Implements(encryptedColumnType) {
		return true
	}
	if seen[t] {
		return false
	}
	seen[t] = true
	switch t.Kind() {
	case reflect.Ptr, reflect.Slice, reflect.Array:
		return hasEncryptedFieldsWalk(t.Elem(), seen)
	case reflect.Struct:
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			if hasEncryptedFieldsWalk(f.Type, seen) {
				return true
			}
		}
	}
	return false
}

func decryptWalk(v reflect.Value, enc Encrypter) error {
	if !v.IsValid() {
		return nil
	}
	if v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return nil
		}
		if v.Type().Implements(encryptedColumnType) {
			return v.Interface().(encryptedColumn).decryptValue(enc)
		}
		return decryptWalk(v.Elem(), enc)
	}
	if v.CanAddr() && v.Addr().Type().Implements(encryptedColumnType) {
		return v.Addr().Interface().(encryptedColumn).decryptValue(enc)
	}
	switch v.Kind() {
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			f := v.Type().Field(i)
			if !f.IsExported() || !v.Field(i).CanInterface() {
				continue
			}
			if err := decryptWalk(v.Field(i), enc); err != nil {
				return err
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			if err := decryptWalk(v.Index(i), enc); err != nil {
				return err
			}
		}
	}
	return nil
}

func decryptDestination(dest any, enc Encrypter) error {
	rv := reflect.ValueOf(dest)
	if !rv.IsValid() || rv.Kind() != reflect.Ptr || rv.IsNil() {
		return nil
	}
	if !typeHasEncryptedFields(rv.Type()) {
		return nil
	}
	return decryptWalk(rv, enc)
}

type encryptingExecutor struct {
	inner     queryExecutor
	encrypter Encrypter
}

func (e encryptingExecutor) GetContext(ctx context.Context, dest any, query string, args ...any) error {
	a, err := encryptArgs(args, e.encrypter)
	if err != nil {
		return err
	}
	if err := e.inner.GetContext(ctx, dest, query, a...); err != nil {
		return err
	}
	return decryptDestination(dest, e.encrypter)
}

func (e encryptingExecutor) SelectContext(ctx context.Context, dest any, query string, args ...any) error {
	a, err := encryptArgs(args, e.encrypter)
	if err != nil {
		return err
	}
	if err := e.inner.SelectContext(ctx, dest, query, a...); err != nil {
		return err
	}
	return decryptDestination(dest, e.encrypter)
}

func (e encryptingExecutor) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	a, err := encryptArgs(args, e.encrypter)
	if err != nil {
		return nil, err
	}
	return e.inner.ExecContext(ctx, query, a...)
}

func (e encryptingExecutor) QueryxContext(ctx context.Context, query string, args ...any) (*sqlx.Rows, error) {
	a, err := encryptArgs(args, e.encrypter)
	if err != nil {
		return nil, err
	}
	return e.inner.QueryxContext(ctx, query, a...)
}

func (e encryptingExecutor) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	return e.inner.PrepareContext(ctx, query)
}
