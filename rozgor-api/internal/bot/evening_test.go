package bot

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/i18n"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
)

// buttonsOf lists a reply's buttons as "text|callback_data|web app URL".
func buttonsOf(r reply) [][]string {
	var rows [][]string
	if r.Markup == nil {
		return nil
	}
	for _, row := range r.Markup.InlineKeyboard {
		var out []string
		for _, b := range row {
			url := ""
			if b.WebApp != nil {
				url = b.WebApp.URL
			}
			out = append(out, b.Text+"|"+b.CallbackData+"|"+url)
		}
		rows = append(rows, out)
	}
	return rows
}

func TestEveningNotice(t *testing.T) {
	n := notify.Notification{ID: 1, HouseholdID: 7, UserID: 42, Kind: notify.KindEveningReminder,
		Payload: []byte(`{"date":"2026-11-15","hour":21}`)}
	want := map[string][]string{
		"uz":      {"🌙 <b>Bugun hali hech narsa yozmadingiz</b>", "<code>non 5000</code>", "har birini alohida qatorda", "/eslatma"},
		"ru":      {"🌙 <b>Сегодня вы ещё ничего не записали</b>", "<code>хлеб 5000</code>", "каждый с новой строки", "/eslatma"},
		"uz-Cyrl": {"Бугун ҳали ҳеч нарса ёзмадингиз", "<code>нон 5000</code>", "/eslatma"},
	}
	for _, locale := range i18n.Locales {
		c := &Money{AppURL: "https://r.example"}
		r, err := c.eveningNotice(n, locale)
		if err != nil {
			t.Fatalf("%s: %v", locale, err)
		}
		if !r.HTML {
			t.Errorf("%s: not HTML", locale)
		}
		for _, s := range want[locale] {
			if !strings.Contains(r.Text, s) {
				t.Errorf("%s: no %q in %q", locale, s, r.Text)
			}
		}
		rows := buttonsOf(r)
		if len(rows) != 2 || len(rows[0]) != 1 || rows[0][0] != T(locale, msgBtnEveningStop)+"|eo:42:1|" ||
			rows[1][0] != T(locale, msgOpenAppButton)+"||https://r.example" {
			t.Errorf("%s: buttons %v", locale, rows)
		}
		// Without the app's address: the off button alone.
		if rows := buttonsOf(func() reply { r, _ := (&Money{}).eveningNotice(n, locale); return r }()); len(rows) != 1 {
			t.Errorf("%s without the app: %v", locale, rows)
		}
	}
	for _, payload := range []string{`{`, `{"hour":21}`} {
		bad := n
		bad.Payload = []byte(payload)
		if _, err := (&Money{}).eveningNotice(bad, "uz"); !errors.Is(err, notify.ErrPermanent) {
			t.Errorf("payload %s: %v", payload, err)
		}
	}
}

func TestEveningView(t *testing.T) {
	hour := func(h int) *int { return &h }
	// hourRows are the two rows of hour buttons, mark ticked.
	hourRows := func(mark int) [][]string {
		var rows [][]string
		for i, h := range eveningHours {
			label := hourLabel(h)
			if h == mark {
				label = "✅ " + label
			}
			if i%3 == 0 {
				rows = append(rows, nil)
			}
			rows[len(rows)-1] = append(rows[len(rows)-1], fmt.Sprintf("%s|eh:42:%d|", label, h+1))
		}
		return rows
	}
	cases := []struct {
		name    string
		hour    *int
		records bool
		rows    [][]string
		texts   []string
	}{
		{"off", nil, true, nil, []string{"🌙 <b>Kechki eslatma</b>", "🔕 Oʻchiq.", "Soatni tanlang:"}},
		{"21:00", hour(21), true, nil, []string{"🔔 Yoqilgan: har kuni soat <b>21:00</b>."}},
		{"07:00 from the app", hour(7), true, [][]string{{"✅ 07:00|eh:42:8|"}}, []string{"<b>07:00</b>"}},
		{"no household that records", nil, false, nil, []string{"⚠️ Hozircha eslatma kelmaydi"}},
	}
	for _, c := range cases {
		r := eveningReply("uz", 42, c.hour, c.records)
		for _, s := range c.texts {
			if !strings.Contains(r.Text, s) {
				t.Errorf("%s: no %q in %q", c.name, s, r.Text)
			}
		}
		if strings.Contains(r.Text, T("uz", msgEveningNoHousehold)) == c.records {
			t.Errorf("%s: the no-household warning is wrong: %q", c.name, r.Text)
		}
		mark := -1
		if c.hour != nil {
			mark = *c.hour
		}
		want := append(slices.Clone(c.rows), hourRows(mark)...)
		if c.hour != nil {
			want = append(want, []string{"🔕 Oʻchirish|eo:42:2|"})
		}
		if got := buttonsOf(r); !slices.EqualFunc(got, want, slices.Equal) {
			t.Errorf("%s: buttons\n got %v\nwant %v", c.name, got, want)
		}
	}
	if r := eveningReply("ru", 42, hour(22), true); !strings.Contains(r.Text, "Включено: каждый день в <b>22:00</b>") {
		t.Errorf("ru: %q", r.Text)
	}
}

func TestEveningCallbackData(t *testing.T) {
	for _, c := range []struct {
		data  string
		valid bool
	}{
		{"eh:42:19", true}, {"eh:42:24", true}, {"eo:42:1", true}, {"eo:42:2", true},
		{"eh:42", false}, {"eh:42:0", false}, {"eh:0:19", false}, {"eo:42:1:1", false}, {"eh:42:-1", false},
	} {
		a, known, valid := parseAction(c.data)
		if !known || valid != c.valid {
			t.Errorf("%s: known %v valid %v", c.data, known, valid)
		}
		if valid && !isEveningOp(a.op) {
			t.Errorf("%s: %+v", c.data, a)
		}
	}
	for _, d := range []string{cbData(cbEveningHour, math.MaxInt64, 24), cbData(cbEveningOff, math.MaxInt64, eveningFromView)} {
		if len(d) > maxCallbackData {
			t.Errorf("%s: %d bytes", d, len(d))
		}
	}
}

func TestEveningHelpAndHints(t *testing.T) {
	if !slices.Contains(childCommands, "eslatma") {
		t.Fatalf("child commands: %v", childCommands)
	}
	for _, name := range childCommands {
		if childCommandText[name] == "" {
			t.Errorf("/%s: no description key", name)
		}
	}
	b := &Bot{money: &Money{Drafts: NewDrafts(nil)}}
	for _, locale := range i18n.Locales {
		for _, key := range []string{msgHelp, msgStartHowTo, msgHelpChild, msgStartChild} {
			text := T(locale, key)
			if !strings.Contains(text, "/eslatma") {
				t.Errorf("%s %s: no /eslatma", locale, key)
			}
			if n := utf16Len(text); n > 4096 {
				t.Errorf("%s %s: %d units", locale, key, n)
			}
		}
		found := false
		for _, c := range b.commandList(locale) {
			if c.Command == "eslatma" {
				found = c.Description == T(locale, msgCommandEvening) && c.Description != ""
			}
		}
		if !found {
			t.Errorf("%s: /eslatma not in the command hints", locale)
		}
	}
}
