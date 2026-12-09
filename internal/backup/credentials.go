package backup

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

type storageCredentials struct {
	ID, Secret, Token string
}

func credentialCipher(secret []byte) (cipher.AEAD, error) {
	if len(secret) != 32 {
		return nil, errors.New("备份凭据加密密钥无效")
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte("my-navs/backup-credentials/v1"))
	block, err := aes.NewCipher(mac.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func (b *Service) sealCredentials(creds storageCredentials) ([]byte, error) {
	if creds.ID == "" || creds.Secret == "" {
		return nil, errors.New("请同时填写访问密钥 ID 和访问密钥")
	}
	data, err := json.Marshal(creds)
	if err != nil {
		return nil, err
	}
	return b.cipher.Seal(nil, nil, data, nil), nil
}

func (t backupTask) HasCredentials() bool {
	return len(t.SealedCredentials) != 0 || t.Credential != ""
}

func (b *Service) credentials(t backupTask) (storageCredentials, error) {
	var creds storageCredentials
	if len(t.SealedCredentials) != 0 {
		data, err := b.cipher.Open(nil, nil, t.SealedCredentials, nil)
		if err != nil || json.Unmarshal(data, &creds) != nil {
			return storageCredentials{}, errors.New("已保存的凭据无法解密，请重新填写访问密钥 ID 和访问密钥")
		}
	} else if t.Credential != "" {
		creds = storageCredentials{
			ID:     os.Getenv(t.Credential + "_ACCESS_KEY_ID"),
			Secret: os.Getenv(t.Credential + "_SECRET_ACCESS_KEY"),
			Token:  os.Getenv(t.Credential + "_SESSION_TOKEN"),
		}
		if creds.ID == "" || creds.Secret == "" {
			return storageCredentials{}, fmt.Errorf("找不到原有环境变量凭据 %s，请在页面填写访问密钥", t.Credential)
		}
	}
	if creds.ID == "" || creds.Secret == "" {
		return storageCredentials{}, errors.New("请填写访问密钥 ID 和访问密钥")
	}
	return creds, nil
}

func (b *Service) storageError(t backupTask, err error) error {
	if err == nil {
		return nil
	}
	creds, credentialErr := b.credentials(t)
	if credentialErr != nil {
		return err
	}
	msg := err.Error()
	for _, value := range []string{creds.Secret, creds.Token, creds.ID} {
		if value != "" {
			msg = strings.ReplaceAll(msg, value, "[已隐藏]")
		}
	}
	return errors.New(msg)
}
