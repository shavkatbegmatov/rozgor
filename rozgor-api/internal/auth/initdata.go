package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ErrInvalidInitData is returned for any initData that fails validation.
var ErrInvalidInitData = errors.New("invalid telegram init data")

const (
	initDataMaxAge    = 24 * time.Hour
	initDataMaxFuture = 5 * time.Minute
)

// TelegramUser is the identity Telegram vouches for (initData `user` or a bot update's `from`).
type TelegramUser struct {
	ID           int64  `json:"id"`
	FirstName    string `json:"first_name"`
	LastName     string `json:"last_name"`
	Username     string `json:"username"`
	PhotoURL     string `json:"photo_url"`
	LanguageCode string `json:"language_code"`
}

// ValidateInitData checks a Telegram Mini App initData string:
//
//	secret        = HMAC_SHA256(key="WebAppData", msg=botToken)
//	data_check    = "k=v" pairs except hash, sorted by key, joined by "\n"
//	expected hash = hex(HMAC_SHA256(key=secret, msg=data_check))
//
// auth_date must be at most 24h old and at most 5 minutes in the future.
func ValidateInitData(initData, botToken string, now time.Time) (TelegramUser, error) {
	var zero TelegramUser
	if botToken == "" || initData == "" {
		return zero, ErrInvalidInitData
	}
	vals, err := url.ParseQuery(initData)
	if err != nil {
		return zero, fmt.Errorf("%w: parse: %v", ErrInvalidInitData, err)
	}
	given := vals.Get("hash")
	if given == "" {
		return zero, fmt.Errorf("%w: no hash", ErrInvalidInitData)
	}
	pairs := make([]string, 0, len(vals))
	for k, v := range vals {
		if len(v) != 1 {
			return zero, fmt.Errorf("%w: duplicate key %q", ErrInvalidInitData, k)
		}
		if k == "hash" {
			continue
		}
		pairs = append(pairs, k+"="+v[0])
	}
	sort.Strings(pairs)

	givenMAC, err := hex.DecodeString(given)
	if err != nil {
		return zero, fmt.Errorf("%w: hash is not hex", ErrInvalidInitData)
	}
	if !hmac.Equal(givenMAC, InitDataHash(strings.Join(pairs, "\n"), botToken)) {
		return zero, fmt.Errorf("%w: hash mismatch", ErrInvalidInitData)
	}

	ts, err := strconv.ParseInt(vals.Get("auth_date"), 10, 64)
	if err != nil {
		return zero, fmt.Errorf("%w: bad auth_date", ErrInvalidInitData)
	}
	authDate := time.Unix(ts, 0)
	if now.Sub(authDate) > initDataMaxAge {
		return zero, fmt.Errorf("%w: expired", ErrInvalidInitData)
	}
	if authDate.Sub(now) > initDataMaxFuture {
		return zero, fmt.Errorf("%w: auth_date in the future", ErrInvalidInitData)
	}

	var u TelegramUser
	if err := json.Unmarshal([]byte(vals.Get("user")), &u); err != nil || u.ID <= 0 {
		return zero, fmt.Errorf("%w: bad user", ErrInvalidInitData)
	}
	return u, nil
}

// InitDataHash computes the raw HMAC of a data-check-string; exported for tests
// and tooling that need to build valid initData.
func InitDataHash(dataCheckString, botToken string) []byte {
	secret := hmacSHA256([]byte("WebAppData"), []byte(botToken))
	return hmacSHA256(secret, []byte(dataCheckString))
}

func hmacSHA256(key, msg []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write(msg)
	return m.Sum(nil)
}
