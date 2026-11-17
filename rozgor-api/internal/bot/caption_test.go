package bot

import (
	"slices"
	"strings"
	"testing"

	"github.com/go-telegram/bot/models"
)

// A forwarded picture whose caption is the bank notification is read as
// text (not as a meter photo); an own photo with a caption stays a photo.
func TestForwardedCaptionIsText(t *testing.T) {
	photo := []models.PhotoSize{{FileID: "small"}, {FileID: "big"}}
	fwd := &models.Message{ID: 1, Chat: models.Chat{ID: 5, Type: models.ChatTypePrivate}, Caption: "Oplata ➖ 1 000 UZS\n💳 *1234",
		Photo: photo, ForwardOrigin: &models.MessageOrigin{Type: models.MessageOriginTypeUser}}
	if in := incoming(fwd); in.Text != fwd.Caption || in.PhotoID != "" || !in.Forwarded {
		t.Fatalf("forwarded caption: %+v", in)
	}
	own := &models.Message{ID: 2, Chat: models.Chat{ID: 5, Type: models.ChatTypePrivate}, Caption: "hisoblagich", Photo: photo}
	if in := incoming(own); in.Text != "" || in.PhotoID != "big" {
		t.Fatalf("own photo: %+v", in)
	}
	withText := &models.Message{ID: 3, Text: "matn", Caption: "x", ForwardOrigin: &models.MessageOrigin{Type: models.MessageOriginTypeUser}}
	if in := incoming(withText); in.Text != "matn" {
		t.Fatalf("text wins: %+v", in)
	}
}

// A child's command hints and help name /oy.
func TestChildHintsHaveMonth(t *testing.T) {
	if !slices.Contains(childCommands, "oy") {
		t.Fatalf("child commands: %v", childCommands)
	}
	for _, locale := range []string{"uz", "uz-Cyrl", "ru"} {
		for _, k := range []string{msgHelpChild, msgStartChild, msgChildNotForYou} {
			if s := T(locale, k); !strings.Contains(s, "/oy") {
				t.Fatalf("%s %s lacks /oy: %q", locale, k, s)
			}
		}
	}
}

// linkOnly: one http(s) link and nothing else.
func TestLinkOnly(t *testing.T) {
	for s, want := range map[string]bool{
		"https://x.uz": true, " HTTP://x.uz/a?b=1 ": true, "https://x.uz 5000": false, "non 5000": false, "ftp://x": false, "": false,
	} {
		if linkOnly(s) != want {
			t.Errorf("linkOnly(%q) = %v", s, !want)
		}
	}
}
