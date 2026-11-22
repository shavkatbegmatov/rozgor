package httpx

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestWriteErrorHidesForeign: with WithVisible, the answers that depend on the target (400, 403,
// 409, 422) become 404 for a caller who cannot see it; the rest stay, and visible is not asked.
func TestWriteErrorHidesForeign(t *testing.T) {
	errs := map[int]*Error{
		400: BadRequest(), 403: Forbidden(), 409: E(409, CodeConflict), 422: Validation(map[string]string{"from": "required"}),
		401: Unauthorized(), 404: NotFound(), 429: TooManyRequests(), 503: TelegramNotConfigured(),
	}
	hides := map[int]bool{400: true, 403: true, 409: true, 422: true}
	for status, e := range errs {
		for _, canSee := range []bool{false, true} {
			asked := false
			r := httptest.NewRequest("GET", "/", nil)
			r = r.WithContext(WithVisible(r.Context(), func(context.Context) bool { asked = true; return canSee }))
			w := httptest.NewRecorder()
			WriteError(w, r, e)
			want, code := status, e.Code
			if hides[status] && !canSee {
				want, code = http.StatusNotFound, CodeNotFound
			}
			var body struct {
				Error struct{ Code string } `json:"error"`
			}
			_ = json.Unmarshal(w.Body.Bytes(), &body)
			if w.Code != want || body.Error.Code != code {
				t.Errorf("%d, visible=%v: got %d %s, want %d %s", status, canSee, w.Code, body.Error.Code, want, code)
			}
			if asked != hides[status] {
				t.Errorf("%d: visible asked = %v", status, asked)
			}
		}
	}
	// Without WithVisible nothing changes.
	w := httptest.NewRecorder()
	WriteError(w, httptest.NewRequest("GET", "/", nil), BadRequest())
	if w.Code != 400 {
		t.Fatalf("plain request: got %d", w.Code)
	}
}
