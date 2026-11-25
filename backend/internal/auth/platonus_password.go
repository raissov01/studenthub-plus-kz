package auth

// The student's Platonus login and password at rest (owner decision 2026-11-24, docs/PLATONUS.md «Пароль»).
// Platonus tokens expire within hours and there is no refresh token, so the server signs in again by itself.
//
//   - kept only for a link with a stored session, written at sign-in / connect after the consent; never logged,
//     never returned, never in the export (app_user has no grant on the column);
//   - AES-256-GCM, a key of its own: PLATONUS_PASSWORD_KEY (64 hex, preferred) or, without it, HKDF-SHA256 of
//     PLATONUS_SESSION_KEY with the label platonusPasswordLabel (a different key than the session's either way);
//     AAD "pw:v1:<user id>", so a row copied to another user does not decrypt;
//   - the plaintext lives in byte slices that are zeroed after use (a Go string cannot be wiped: the request's copy
//     goes with the request);
//   - wiped by DELETE /api/me/platonus (the row goes) and by deleting the account (cascade); deleted when a re-login
//     is refused (the password changed).

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
)

const (
	platonusPasswordVersion = "pw1"
	platonusPasswordLabel   = "siva platonus password v1"
)

// PlatonusPasswordKey: PLATONUS_PASSWORD_KEY when set (64 hex), else derived from PLATONUS_SESSION_KEY; nil without
// either.
func PlatonusPasswordKey() []byte {
	if h := config.Str("PLATONUS_PASSWORD_KEY", ""); reHexKey.MatchString(h) {
		k, _ := hex.DecodeString(h)
		return k
	}
	sk := PlatonusSessionKey()
	if sk == nil {
		return nil
	}
	k, err := hkdf.Key(sha256.New, sk, nil, platonusPasswordLabel, 32)
	if err != nil {
		return nil
	}
	return k
}

func platonusPasswordAAD(userID int64) []byte {
	return []byte("pw:v1:" + strconv.FormatInt(userID, 10))
}

type storedCreds struct {
	Login    string `json:"l"`
	Password []byte `json:"p"`
}

// encryptPlatonusCreds seals login + password for one user.
func encryptPlatonusCreds(userID int64, login string, password []byte, key []byte) (string, error) {
	if len(key) != 32 {
		return "", ErrPlatonusNotConfigured
	}
	plain, err := json.Marshal(storedCreds{Login: login, Password: password})
	if err != nil {
		return "", err
	}
	defer clear(plain)
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ct := gcm.Seal(nil, nonce, plain, platonusPasswordAAD(userID))
	return platonusPasswordVersion + ":" + base64.StdEncoding.EncodeToString(nonce) + ":" + base64.StdEncoding.EncodeToString(ct), nil
}

var errPlatonusBadCreds = errors.New("platonus: bad password ciphertext")

// decryptPlatonusCreds opens the row; the caller zeroes the returned password.
func decryptPlatonusCreds(userID int64, ciphertext string, key []byte) (string, []byte, error) {
	if len(key) != 32 {
		return "", nil, ErrPlatonusNotConfigured
	}
	parts := strings.Split(ciphertext, ":")
	if len(parts) != 3 || parts[0] != platonusPasswordVersion {
		return "", nil, errPlatonusBadCreds
	}
	nonce, err1 := base64.StdEncoding.DecodeString(parts[1])
	ct, err2 := base64.StdEncoding.DecodeString(parts[2])
	if err1 != nil || err2 != nil {
		return "", nil, errPlatonusBadCreds
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		return "", nil, errPlatonusBadCreds
	}
	plain, err := gcm.Open(nil, nonce, ct, platonusPasswordAAD(userID))
	if err != nil {
		return "", nil, errPlatonusBadCreds
	}
	defer clear(plain)
	var c storedCreds
	if err := json.Unmarshal(plain, &c); err != nil || c.Login == "" || len(c.Password) == 0 {
		return "", nil, errPlatonusBadCreds
	}
	return c.Login, c.Password, nil
}

var _ = context.Background
