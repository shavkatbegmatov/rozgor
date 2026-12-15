package smartentry

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func zlibCompress(b []byte) []byte {
	var buf bytes.Buffer
	w := zlib.NewWriter(&buf)
	_, _ = w.Write(b)
	_ = w.Close()
	return buf.Bytes()
}

func buildTestPDF(objects []string, rootNum int, extraTrailer string) []byte {
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.5\n")
	offsets := make([]int, len(objects)+1)
	for i, body := range objects {
		id := i + 1
		offsets[id] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", id, body)
	}
	xrefPos := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for i := 1; i <= len(objects); i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root %d 0 R %s >>\nstartxref\n%d\n%%%%EOF\n",
		len(objects)+1, rootNum, extraTrailer, xrefPos)
	return buf.Bytes()
}

func TestExtractPDFText_TabularCMapFlateObjStm(t *testing.T) {
	// Synthetic Uzbek/Russian bank receipt encoded with:
	// - /Type /ObjStm (contains Font & Resources objects)
	// - Identity-H Type0 font with ToUnicode CMap (bfchar + bfrange + array bfrange)
	// - FlateDecode page content stream with tabular left/right columns by Y coordinate
	// All names/cards/IDs below are completely invented.
	cmapLines := []string{
		"/CIDInit /ProcSet findresource begin",
		"12 dict begin begincmap",
		"1 begincodespacerange",
		"<0001> <00FF>",
		"endcodespacerange",
	}

	// Build deterministic 2-byte glyph table starting at 0x0001 for every distinct rune used.
	receiptRows := [][2]string{
		{"Отправителя", "986006******4321"},
		{"Имя отправителя", "DILSHOD KARIMOV"},
		{"№ транзакции", "11111111-2222-3333-4444-555555555555"},
		{"Дата транзакции", "15.09.2024 14:20:05"},
		{"Комиссия отправителя", "0.00 UZS"},
		{"Сумма отправителя", "1,700.00 UZS"},
		{"Название", "CITY BUS TRANSIT (оплата в автобусах)"},
		{"Кешбэк", "340.00 UZS"},
	}

	glyphFor := map[rune]uint16{}
	var ordered []rune
	for _, r := range receiptRows {
		for _, s := range r {
			for _, ch := range s {
				if _, exists := glyphFor[ch]; !exists {
					ordered = append(ordered, ch)
					glyphFor[ch] = uint16(len(ordered))
				}
			}
		}
	}

	encodeHex := func(s string) string {
		var sb strings.Builder
		sb.WriteByte('<')
		for _, ch := range s {
			fmt.Fprintf(&sb, "%04X", glyphFor[ch])
		}
		sb.WriteByte('>')
		return sb.String()
	}

	// Use all three CMap forms (bfchar, sequential bfrange, array bfrange) in one CMap.
	if len(ordered) >= 4 {
		cmapLines = append(cmapLines, "2 beginbfchar")
		fmt.Fprintf(&strings.Builder{}, "")
		cmapLines = append(cmapLines, fmt.Sprintf("<%04X> <%04X>", glyphFor[ordered[0]], uint16(ordered[0])))
		cmapLines = append(cmapLines, fmt.Sprintf("<%04X> <%04X>", glyphFor[ordered[1]], uint16(ordered[1])))
		cmapLines = append(cmapLines, "endbfchar")

		cmapLines = append(cmapLines, "1 beginbfrange")
		arr := fmt.Sprintf("<%04X> <%04X> [ <%04X> <%04X> ]", glyphFor[ordered[2]], glyphFor[ordered[3]], uint16(ordered[2]), uint16(ordered[3]))
		cmapLines = append(cmapLines, arr)
		cmapLines = append(cmapLines, "endbfrange")

		if len(ordered) > 4 {
			cmapLines = append(cmapLines, fmt.Sprintf("%d beginbfchar", len(ordered)-4))
			for _, ch := range ordered[4:] {
				cmapLines = append(cmapLines, fmt.Sprintf("<%04X> <%04X>", glyphFor[ch], uint16(ch)))
			}
			cmapLines = append(cmapLines, "endbfchar")
		}
	}
	cmapLines = append(cmapLines, "endcmap")
	cmapBytes := zlibCompress([]byte(strings.Join(cmapLines, "\n")))

	// Page stream: tabular rows placed top-to-bottom (higher Y = earlier row).
	var content strings.Builder
	content.WriteString("BT\n/F1 10 Tf\n")
	y := 750
	for _, row := range receiptRows {
		fmt.Fprintf(&content, "1 0 0 1 60 %d Tm\n%s Tj\n", y, encodeHex(row[0]))
		fmt.Fprintf(&content, "1 0 0 1 320 %d Tm\n%s Tj\n", y, encodeHex(row[1]))
		y -= 25
	}
	content.WriteString("ET\n")
	contentCompressed := zlibCompress([]byte(content.String()))

	// Pack Font (obj 6) and Descendant/Encoding wrapper inside Object Stream (obj 7).
	obj6 := "<< /Type /Font /Subtype /Type0 /Encoding /Identity-H /ToUnicode 5 0 R >>"
	objStmHeader := "6 0 "
	objStmBody := objStmHeader + obj6
	objStmCompressed := zlibCompress([]byte(objStmBody))

	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 6 0 R >> >> /Contents 4 0 R >>",
		fmt.Sprintf("<< /Length %d /Filter /FlateDecode >>\nstream\n%s\nendstream", len(contentCompressed), string(contentCompressed)),
		fmt.Sprintf("<< /Length %d /Filter /FlateDecode >>\nstream\n%s\nendstream", len(cmapBytes), string(cmapBytes)),
		"null", // overridden by ObjStm? Wait: parsePDFObjects sets obj 6 = "null", unpackObjectStreams only fills when objs[6] == nil!
		fmt.Sprintf("<< /Type /ObjStm /N 1 /First %d /Length %d /Filter /FlateDecode >>\nstream\n%s\nendstream",
			len(objStmHeader), len(objStmCompressed), string(objStmCompressed)),
	}
	// Make object 6 an empty placeholder ONLY if not present: let's shift ObjStm to 6 and font inside ObjStm to 7!
	_ = objects
	obj7Body := "<< /Type /Font /Subtype /Type0 /Encoding /Identity-H /ToUnicode 5 0 R >>"
	objStmHdr2 := "7 0 "
	objStmComp2 := zlibCompress([]byte(objStmHdr2 + obj7Body))
	objects = []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 7 0 R >> >> /Contents 4 0 R >>",
		fmt.Sprintf("<< /Length %d /Filter /FlateDecode >>\nstream\n%s\nendstream", len(contentCompressed), string(contentCompressed)),
		fmt.Sprintf("<< /Length %d /Filter /FlateDecode >>\nstream\n%s\nendstream", len(cmapBytes), string(cmapBytes)),
		fmt.Sprintf("<< /Type /ObjStm /N 1 /First %d /Length %d /Filter /FlateDecode >>\nstream\n%s\nendstream",
			len(objStmHdr2), len(objStmComp2), string(objStmComp2)),
	}

	raw := buildTestPDF(objects, 1, "")
	b, ok, err := ParseBankPDF(raw, tashkentLoc)
	if err != nil {
		t.Fatalf("ParseBankPDF unexpected err: %v", err)
	}
	if !ok {
		txt, _ := ExtractPDFText(raw)
		t.Fatalf("ParseBankPDF did not recognise extracted text:\n%s", txt)
	}
	if b.Direction != Expense || b.AmountMinor != 170_000 || b.Currency != "UZS" {
		t.Fatalf("main mismatch: %+v", b)
	}
	if b.CardLast4 != "4321" {
		t.Fatalf("card: got %q, want 4321", b.CardLast4)
	}
	if b.CashbackMinor == nil || *b.CashbackMinor != 34_000 {
		t.Fatalf("cashback: got %v, want 34000", b.CashbackMinor)
	}
	if b.FeeMinor != nil {
		t.Fatalf("zero fee must remain nil, got %v", *b.FeeMinor)
	}
	if b.Merchant != "CITY BUS TRANSIT (оплата в автобусах)" {
		t.Fatalf("merchant: got %q", b.Merchant)
	}
	if b.Reference != "11111111-2222-3333-4444-555555555555" {
		t.Fatalf("reference: got %q", b.Reference)
	}
	wantAt := at(2024, 9, 15, 14, 20, 5)
	if b.OccurredAt == nil || !b.OccurredAt.Equal(*wantAt) {
		t.Fatalf("occurredAt: got %v, want %v", b.OccurredAt, wantAt)
	}
}

func TestExtractPDFText_Errors(t *testing.T) {
	if _, err := ExtractPDFText([]byte("not a pdf")); !errors.Is(err, ErrPDFInvalid) {
		t.Fatalf("expected ErrPDFInvalid, got %v", err)
	}
	encPDF := buildTestPDF([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [] /Count 0 >>",
	}, 1, "/Encrypt 3 0 R")
	if _, err := ExtractPDFText(encPDF); !errors.Is(err, ErrPDFEncrypted) {
		t.Fatalf("expected ErrPDFEncrypted, got %v", err)
	}
	emptyPDF := buildTestPDF([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Contents 4 0 R >>",
		"<< /Length 4 >>\nstream\nq Q\n\nendstream",
	}, 1, "")
	if _, err := ExtractPDFText(emptyPDF); !errors.Is(err, ErrPDFEmpty) {
		t.Fatalf("expected ErrPDFEmpty, got %v", err)
	}
}
