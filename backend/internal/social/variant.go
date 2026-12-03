package social

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
)

// Reaction variants of the A/B experiment: ▲▼ (Reddit) or ♥ (Threads). Both kinds are always stored; the client
// shows one.
const (
	VariantVotes = "votes"
	VariantLikes = "likes"
)

// DeviceCookie holds a visitor's random device id, so a signed-out visitor keeps one variant.
const DeviceCookie = "siva_sdev"

var reDevice = regexp.MustCompile(`^[0-9a-f]{32}$`)

// variantMode is SOCIAL_REACTION_VARIANT: "votes" or "likes" for everyone, anything else is the experiment ("ab").
func variantMode() string {
	switch m := strings.ToLower(strings.TrimSpace(config.Str("SOCIAL_REACTION_VARIANT", "ab"))); m {
	case VariantVotes, VariantLikes:
		return m
	}
	return "ab"
}

// VariantOf assigns a subject key ("u:<user id>" or "d:<device id>") to a variant: SHA-256, first 8 bytes, mod 2.
// The same key always gets the same variant, on every instance.
func VariantOf(key string) string {
	if m := variantMode(); m != "ab" {
		return m
	}
	sum := sha256.Sum256([]byte("siva-social-reaction-v1:" + key))
	if binary.BigEndian.Uint64(sum[:8])%2 == 0 {
		return VariantVotes
	}
	return VariantLikes
}

// UserVariant is the variant of a signed-in student.
func UserVariant(userID int64) string { return VariantOf("u:" + strconv.FormatInt(userID, 10)) }

// variant picks the caller's variant: by the account, else by the device cookie (issued here on the first read).
func variant(w http.ResponseWriter, r *http.Request, u *auth.User) string {
	if u != nil {
		return UserVariant(u.ID)
	}
	if variantMode() != "ab" {
		return VariantOf("")
	}
	if c, err := r.Cookie(DeviceCookie); err == nil && reDevice.MatchString(c.Value) {
		return VariantOf("d:" + c.Value)
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return VariantVotes
	}
	id := hex.EncodeToString(b[:])
	http.SetCookie(w, &http.Cookie{Name: DeviceCookie, Value: id, Path: "/", MaxAge: 365 * 24 * 3600, HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")})
	return VariantOf("d:" + id)
}
