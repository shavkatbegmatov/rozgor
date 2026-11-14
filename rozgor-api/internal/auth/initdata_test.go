package auth

import (
	"encoding/hex"
	"errors"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

const testBotToken = "123456:TEST-token_for_unit_tests"

// buildInitData signs fields with the documented algorithm, independently of
// ValidateInitData's code path (except the shared HMAC primitive).
func buildInitData(t *testing.T, fields map[string]string, token string) string {
	t.Helper()
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	pairs := make([]string, len(keys))
	for i, k := range keys {
		pairs[i] = k + "=" + fields[k]
	}
	secret := hmacSHA256([]byte("WebAppData"), []byte(token))
	hash := hex.EncodeToString(hmacSHA256(secret, []byte(strings.Join(pairs, "\n"))))
	v := url.Values{}
	for k, val := range fields {
		v.Set(k, val)
	}
	v.Set("hash", hash)
	return v.Encode()
}

func fields(authDate time.Time) map[string]string {
	return map[string]string{
		"query_id":  "AAHdF6IQAAAAAN0XohDhrOrc",
		"user":      `{"id":279058397,"first_name":"Shavkat","last_name":"B","username":"shavkat","language_code":"uz","photo_url":"https:\/\/t.me\/i\/userpic\/320\/x.jpg"}`,
		"auth_date": strconv.FormatInt(authDate.Unix(), 10),
		"signature": "abc",
	}
}

func TestValidateInitData(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)

	t.Run("valid", func(t *testing.T) {
		u, err := ValidateInitData(buildInitData(t, fields(now.Add(-time.Hour)), testBotToken), testBotToken, now)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if u.ID != 279058397 || u.FirstName != "Shavkat" || u.Username != "shavkat" || u.PhotoURL != "https://t.me/i/userpic/320/x.jpg" {
			t.Fatalf("unexpected user: %+v", u)
		}
	})

	t.Run("tampered", func(t *testing.T) {
		raw := buildInitData(t, fields(now.Add(-time.Hour)), testBotToken)
		v, _ := url.ParseQuery(raw)
		v.Set("user", strings.Replace(v.Get("user"), "279058397", "1", 1))
		if _, err := ValidateInitData(v.Encode(), testBotToken, now); !errors.Is(err, ErrInvalidInitData) {
			t.Fatalf("want ErrInvalidInitData, got %v", err)
		}
	})

	t.Run("expired", func(t *testing.T) {
		raw := buildInitData(t, fields(now.Add(-25*time.Hour)), testBotToken)
		if _, err := ValidateInitData(raw, testBotToken, now); !errors.Is(err, ErrInvalidInitData) {
			t.Fatalf("want ErrInvalidInitData, got %v", err)
		}
	})

	t.Run("future", func(t *testing.T) {
		raw := buildInitData(t, fields(now.Add(10*time.Minute)), testBotToken)
		if _, err := ValidateInitData(raw, testBotToken, now); !errors.Is(err, ErrInvalidInitData) {
			t.Fatalf("want ErrInvalidInitData, got %v", err)
		}
		raw = buildInitData(t, fields(now.Add(2*time.Minute)), testBotToken)
		if _, err := ValidateInitData(raw, testBotToken, now); err != nil {
			t.Fatalf("small clock skew must pass: %v", err)
		}
	})

	t.Run("wrong bot token", func(t *testing.T) {
		raw := buildInitData(t, fields(now.Add(-time.Hour)), "999:other")
		if _, err := ValidateInitData(raw, testBotToken, now); !errors.Is(err, ErrInvalidInitData) {
			t.Fatalf("want ErrInvalidInitData, got %v", err)
		}
	})

	t.Run("missing hash and garbage", func(t *testing.T) {
		for _, raw := range []string{"", "auth_date=1", "hash=zz", "%%%"} {
			if _, err := ValidateInitData(raw, testBotToken, now); !errors.Is(err, ErrInvalidInitData) {
				t.Fatalf("%q: want ErrInvalidInitData, got %v", raw, err)
			}
		}
	})
}
