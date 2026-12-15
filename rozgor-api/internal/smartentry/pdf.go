package smartentry

import (
	"bytes"
	"compress/zlib"
	"errors"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	// MaxPDFBytes bounds the accepted raw PDF file size (2 MiB).
	MaxPDFBytes = 2 << 20
	// MaxPDFPages bounds the number of pages traversed in a PDF document.
	MaxPDFPages = 20
	// MaxPDFDecompressed bounds a single decompressed PDF stream (4 MiB).
	MaxPDFDecompressed = 4 << 20
	// maxPDFTotalDecompressed caps cumulative decompressed bytes across all streams.
	maxPDFTotalDecompressed = 16 << 20
	// MaxPDFTextRunes bounds extracted text passed from a PDF into receipt parsing.
	MaxPDFTextRunes = 8000
)

var (
	ErrPDFInvalid   = errors.New("smartentry: invalid pdf")
	ErrPDFEncrypted = errors.New("smartentry: encrypted pdf")
	ErrPDFEmpty     = errors.New("smartentry: pdf has no extractable text")
)

type pdfObj struct {
	dict   map[string]pdfVal
	rawVal string
	stream []byte
}

type pdfVal struct {
	raw  string
	dict map[string]pdfVal
	arr  []pdfVal
}

type cmapRange struct {
	minCode uint32
	maxCode uint32
	bytes   int
}

type fontCMap struct {
	codespace []cmapRange
	entries   map[uint32]map[int]string // code value -> byte length -> decoded UTF-8
}

type pdfSpan struct {
	page int
	x    float64
	y    float64
	text string
}

type mat [6]float64 // [a b c d e f] representing [a b 0; c d 0; e f 1]

func identMat() mat { return mat{1, 0, 0, 1, 0, 0} }

// mulMat returns a * b in PDF row-vector convention ([x y 1] * a * b).
func mulMat(a, b mat) mat {
	return mat{
		a[0]*b[0] + a[1]*b[2],
		a[0]*b[1] + a[1]*b[3],
		a[2]*b[0] + a[3]*b[2],
		a[2]*b[1] + a[3]*b[3],
		a[4]*b[0] + a[5]*b[2] + b[4],
		a[4]*b[1] + a[5]*b[3] + b[5],
	}
}

func applyMat(m mat, x, y float64) (float64, float64) {
	return m[0]*x + m[2]*y + m[4], m[1]*x + m[3]*y + m[5]
}

// ExtractPDFText extracts reading-order text lines from a PDF byte slice using
// pure Go stdlib (FlateDecode, Object Streams, ToUnicode CMaps, Form XObjects,
// and WinAnsi/UTF-16BE fallback). Input bytes are processed purely in memory.
func ExtractPDFText(raw []byte) (string, error) {
	if len(raw) == 0 || len(raw) > MaxPDFBytes {
		return "", ErrPDFInvalid
	}
	headLen := min(len(raw), 1024)
	if !bytes.Contains(raw[:headLen], []byte("%PDF-")) {
		return "", ErrPDFInvalid
	}

	objs, rootRef, encrypted := parsePDFObjects(raw)
	if encrypted {
		return "", ErrPDFEncrypted
	}
	if len(objs) == 0 {
		return "", ErrPDFInvalid
	}

	totalDecompressed := 0
	decodeBudget := func(obj *pdfObj) ([]byte, error) {
		return decodeStream(obj, &totalDecompressed)
	}

	// Unpack PDF 1.5+ compressed object streams (/Type /ObjStm).
	unpackObjectStreams(objs, decodeBudget)

	cmaps := map[int]*fontCMap{}
	var getCMap func(fontID int) *fontCMap
	getCMap = func(fontID int) *fontCMap {
		if cm, ok := cmaps[fontID]; ok {
			return cm
		}
		cmaps[fontID] = nil
		fObj := objs[fontID]
		if fObj == nil {
			return nil
		}
		if tuVal, ok := fObj.dict["ToUnicode"]; ok {
			if ref, ok := parseRef(tuVal.raw); ok {
				if tuObj := objs[ref]; tuObj != nil {
					if data, err := decodeBudget(tuObj); err == nil {
						cm := parseToUnicodeCMap(data)
						cmaps[fontID] = cm
						return cm
					}
				}
			}
		}
		if dfVal, ok := fObj.dict["DescendantFonts"]; ok {
			for _, item := range dfVal.arr {
				if dRef, ok := parseRef(item.raw); ok {
					if dObj := objs[dRef]; dObj != nil {
						if tuVal, ok := dObj.dict["ToUnicode"]; ok {
							if ref, ok := parseRef(tuVal.raw); ok {
								if tuObj := objs[ref]; tuObj != nil {
									if data, err := decodeBudget(tuObj); err == nil {
										cm := parseToUnicodeCMap(data)
										cmaps[fontID] = cm
										return cm
									}
								}
							}
						}
					}
				}
			}
		}
		return nil
	}

	var resolveFonts func(resVal pdfVal, inherited map[string]int) map[string]int
	resolveFonts = func(resVal pdfVal, inherited map[string]int) map[string]int {
		out := map[string]int{}
		for k, v := range inherited {
			out[k] = v
		}
		resDict := derefDict(objs, resVal)
		if resDict == nil {
			return out
		}
		if fVal, ok := resDict["Font"]; ok {
			fDict := derefDict(objs, fVal)
			for k, v := range fDict {
				if ref, ok := parseRef(v.raw); ok {
					out[k] = ref
				}
			}
		}
		return out
	}

	resolveXObjects := func(resVal pdfVal) map[string]int {
		out := map[string]int{}
		resDict := derefDict(objs, resVal)
		if resDict == nil {
			return out
		}
		if xVal, ok := resDict["XObject"]; ok {
			xDict := derefDict(objs, xVal)
			for k, v := range xDict {
				if ref, ok := parseRef(v.raw); ok {
					out[k] = ref
				}
			}
		}
		return out
	}

	pageIDs := collectPages(objs, rootRef)
	if len(pageIDs) == 0 {
		// Fallback: collect all /Type /Page objects in ID order.
		var ids []int
		for id, o := range objs {
			if nameValue(o.dict["Type"].raw) == "Page" {
				ids = append(ids, id)
			}
		}
		sort.Ints(ids)
		if len(ids) > MaxPDFPages {
			ids = ids[:MaxPDFPages]
		}
		pageIDs = ids
	}

	var spans []pdfSpan
	for pageIdx, pid := range pageIDs {
		pObj := objs[pid]
		if pObj == nil {
			continue
		}
		fonts := collectInheritedFonts(objs, pid, resolveFonts)
		resVal := findInheritedResource(objs, pid)
		xobjs := resolveXObjects(resVal)
		contentRefs := extractRefList(pObj.dict["Contents"])
		var merged []byte
		for _, cid := range contentRefs {
			cObj := objs[cid]
			if cObj == nil {
				continue
			}
			data, err := decodeBudget(cObj)
			if err != nil {
				continue
			}
			merged = append(merged, data...)
			merged = append(merged, '\n')
			if len(merged) > MaxPDFDecompressed {
				merged = merged[:MaxPDFDecompressed]
				break
			}
		}
		if len(merged) == 0 {
			continue
		}
		extractSpansFromStream(
			merged, pageIdx, identMat(),
			fonts, xobjs, objs, decodeBudget, getCMap,
			resolveFonts, resolveXObjects, &spans, 0,
		)
	}

	if len(spans) == 0 && len(pageIDs) == 0 {
		// Last-resort fallback for synthetic/minimal streams without /Page tree.
		var ids []int
		for id, o := range objs {
			if len(o.stream) == 0 {
				continue
			}
			tp := nameValue(o.dict["Type"].raw)
			sub := nameValue(o.dict["Subtype"].raw)
			if tp == "ObjStm" || tp == "XRef" || sub == "Image" || sub == "CIDFontType0C" {
				continue
			}
			if _, isLF := o.dict["Length1"]; isLF {
				continue
			}
			ids = append(ids, id)
		}
		sort.Ints(ids)
		for _, id := range ids {
			data, err := decodeBudget(objs[id])
			if err != nil || bytes.Contains(data, []byte("begincmap")) {
				continue
			}
			extractSpansFromStream(data, 0, identMat(), nil, nil, objs, decodeBudget, getCMap, resolveFonts, resolveXObjects, &spans, 0)
		}
	}

	text := assembleLines(spans)
	if !strings.ContainsFunc(text, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		return "", ErrPDFEmpty
	}
	if utf8.RuneCountInString(text) > MaxPDFTextRunes {
		rs := []rune(text)[:MaxPDFTextRunes]
		text = strings.TrimSpace(string(rs))
	}
	return text, nil
}

func collectPages(objs map[int]*pdfObj, rootRef int) []int {
	if rootRef <= 0 || objs[rootRef] == nil {
		return nil
	}
	pagesRef, ok := parseRef(objs[rootRef].dict["Pages"].raw)
	if !ok {
		return nil
	}
	var pages []int
	visited := map[int]bool{}
	var walk func(id int)
	walk = func(id int) {
		if visited[id] || len(pages) >= MaxPDFPages {
			return
		}
		visited[id] = true
		o := objs[id]
		if o == nil {
			return
		}
		tp := nameValue(o.dict["Type"].raw)
		if tp == "Page" || (tp == "" && o.dict["Kids"].raw == "") {
			if _, hasContents := o.dict["Contents"]; hasContents || tp == "Page" {
				pages = append(pages, id)
				return
			}
		}
		for _, kid := range extractRefList(o.dict["Kids"]) {
			walk(kid)
		}
	}
	walk(pagesRef)
	return pages
}

func findInheritedResource(objs map[int]*pdfObj, nodeID int) pdfVal {
	seen := map[int]bool{}
	cur := nodeID
	for cur > 0 && !seen[cur] {
		seen[cur] = true
		o := objs[cur]
		if o == nil {
			break
		}
		if r, ok := o.dict["Resources"]; ok && r.raw != "" {
			return r
		}
		p, ok := parseRef(o.dict["Parent"].raw)
		if !ok {
			break
		}
		cur = p
	}
	return pdfVal{}
}

func collectInheritedFonts(objs map[int]*pdfObj, pageID int, resolveFonts func(pdfVal, map[string]int) map[string]int) map[string]int {
	var chain []int
	seen := map[int]bool{}
	cur := pageID
	for cur > 0 && !seen[cur] {
		seen[cur] = true
		chain = append(chain, cur)
		o := objs[cur]
		if o == nil {
			break
		}
		p, ok := parseRef(o.dict["Parent"].raw)
		if !ok {
			break
		}
		cur = p
	}
	fonts := map[string]int{}
	for i := len(chain) - 1; i >= 0; i-- {
		if o := objs[chain[i]]; o != nil {
			if r, ok := o.dict["Resources"]; ok {
				fonts = resolveFonts(r, fonts)
			}
		}
	}
	return fonts
}

func derefDict(objs map[int]*pdfObj, v pdfVal) map[string]pdfVal {
	if len(v.dict) > 0 {
		return v.dict
	}
	if ref, ok := parseRef(v.raw); ok && objs[ref] != nil {
		return objs[ref].dict
	}
	return nil
}

func extractRefList(v pdfVal) []int {
	if ref, ok := parseRef(v.raw); ok {
		return []int{ref}
	}
	var out []int
	for _, item := range v.arr {
		if ref, ok := parseRef(item.raw); ok {
			out = append(out, ref)
		}
	}
	return out
}

func parsePDFObjects(raw []byte) (objs map[int]*pdfObj, rootRef int, encrypted bool) {
	objs = map[int]*pdfObj{}
	n := len(raw)

	// Scan trailer sections for /Root and /Encrypt.
	idx := 0
	for idx < n {
		pos := bytes.Index(raw[idx:], []byte("trailer"))
		if pos < 0 {
			break
		}
		p := idx + pos + len("trailer")
		p = skipWS(raw, p)
		if p+1 < n && raw[p] == '<' && raw[p+1] == '<' {
			d, endPos := parseDict(raw, p)
			if _, ok := d["Encrypt"]; ok {
				return nil, 0, true
			}
			if r, ok := parseRef(d["Root"].raw); ok {
				rootRef = r
			}
			idx = endPos
		} else {
			idx = p
		}
	}

	i := 0
	for i < n {
		// Find next `<int> <int> obj` header at delimiter boundary.
		if i > 0 && !isPDFWSOrDelim(raw[i-1]) {
			i++
			continue
		}
		if raw[i] < '0' || raw[i] > '9' {
			i++
			continue
		}
		numStart := i
		numEnd := numStart
		for numEnd < n && raw[numEnd] >= '0' && raw[numEnd] <= '9' {
			numEnd++
		}
		if numEnd == numStart || numEnd-numStart > 9 || numEnd >= n || !isPDFWS(raw[numEnd]) {
			i = numEnd + 1
			continue
		}
		genStart := skipWS(raw, numEnd)
		genEnd := genStart
		for genEnd < n && raw[genEnd] >= '0' && raw[genEnd] <= '9' {
			genEnd++
		}
		if genEnd == genStart || genEnd-genStart > 5 || genEnd >= n || !isPDFWS(raw[genEnd]) {
			i = numEnd + 1
			continue
		}
		objTok := skipWS(raw, genEnd)
		if objTok+3 > n || !bytes.Equal(raw[objTok:objTok+3], []byte("obj")) ||
			(objTok+3 < n && !isPDFWSOrDelim(raw[objTok+3])) {
			i = numEnd + 1
			continue
		}

		objNum, err := strconv.Atoi(string(raw[numStart:numEnd]))
		if err != nil {
			i = objTok + 3
			continue
		}
		bodyStart := skipWS(raw, objTok+3)
		o := &pdfObj{}
		cursor := bodyStart
		if cursor+1 < n && raw[cursor] == '<' && raw[cursor+1] == '<' {
			var dictEnd int
			o.dict, dictEnd = parseDict(raw, cursor)
			if _, ok := o.dict["Encrypt"]; ok {
				return nil, 0, true
			}
			if nameValue(o.dict["Type"].raw) == "XRef" {
				if r, ok := parseRef(o.dict["Root"].raw); ok && rootRef == 0 {
					rootRef = r
				}
			}
			cursor = skipWS(raw, dictEnd)
			if cursor+6 <= n && bytes.Equal(raw[cursor:cursor+6], []byte("stream")) &&
				(cursor+6 == n || raw[cursor+6] == '\r' || raw[cursor+6] == '\n') {
				sStart := cursor + 6
				if sStart < n && raw[sStart] == '\r' {
					sStart++
				}
				if sStart < n && raw[sStart] == '\n' {
					sStart++
				}
				sEnd := locateStreamEnd(raw, sStart, o.dict["Length"].raw)
				if sEnd >= sStart {
					o.stream = raw[sStart:sEnd]
					cursor = sEnd
				}
			}
		} else {
			val, valEnd := parseValue(raw, cursor)
			o.rawVal = val.raw
			o.dict = val.dict
			cursor = valEnd
		}

		endObjPos := bytes.Index(raw[cursor:], []byte("endobj"))
		if endObjPos >= 0 {
			i = cursor + endObjPos + len("endobj")
		} else {
			i = cursor
		}
		objs[objNum] = o
	}
	return objs, rootRef, false
}

func locateStreamEnd(raw []byte, start int, lengthRaw string) int {
	n := len(raw)
	if length, err := strconv.Atoi(strings.TrimSpace(lengthRaw)); err == nil && length >= 0 && start+length <= n {
		after := start + length
		// Verify endstream follows (allowing CR/LF/space).
		p := skipWS(raw, after)
		if p+9 <= n && bytes.Equal(raw[p:p+9], []byte("endstream")) {
			return after
		}
	}
	pos := bytes.Index(raw[start:], []byte("endstream"))
	if pos < 0 {
		return -1
	}
	end := start + pos
	if end > start && raw[end-1] == '\n' {
		end--
		if end > start && raw[end-1] == '\r' {
			end--
		}
	} else if end > start && raw[end-1] == '\r' {
		end--
	}
	return end
}

func unpackObjectStreams(objs map[int]*pdfObj, decodeBudget func(*pdfObj) ([]byte, error)) {
	var stmIDs []int
	for id, o := range objs {
		if nameValue(o.dict["Type"].raw) == "ObjStm" && len(o.stream) > 0 {
			stmIDs = append(stmIDs, id)
		}
	}
	sort.Ints(stmIDs)
	for _, id := range stmIDs {
		o := objs[id]
		nCount, err1 := strconv.Atoi(strings.TrimSpace(o.dict["N"].raw))
		firstOff, err2 := strconv.Atoi(strings.TrimSpace(o.dict["First"].raw))
		if err1 != nil || err2 != nil || nCount <= 0 || nCount > 5000 || firstOff <= 0 {
			continue
		}
		data, err := decodeBudget(o)
		if err != nil || firstOff > len(data) {
			continue
		}
		hdrFields := strings.Fields(string(data[:firstOff]))
		if len(hdrFields) < nCount*2 {
			continue
		}
		type item struct {
			id  int
			off int
		}
		items := make([]item, 0, nCount)
		for k := 0; k < nCount; k++ {
			oid, errA := strconv.Atoi(hdrFields[k*2])
			off, errB := strconv.Atoi(hdrFields[k*2+1])
			if errA != nil || errB != nil || firstOff+off > len(data) {
				continue
			}
			items = append(items, item{id: oid, off: off})
		}
		for idx, it := range items {
			start := firstOff + it.off
			end := len(data)
			if idx+1 < len(items) && firstOff+items[idx+1].off > start {
				end = firstOff + items[idx+1].off
			}
			sub := data[start:end]
			p := skipWS(sub, 0)
			if p < len(sub) {
				val, _ := parseValue(sub, p)
				if objs[it.id] == nil {
					objs[it.id] = &pdfObj{dict: val.dict, rawVal: val.raw}
				}
			}
		}
	}
}

func decodeStream(o *pdfObj, total *int) ([]byte, error) {
	if len(o.stream) == 0 {
		return nil, nil
	}
	flate := false
	hasOther := false
	if fVal, ok := o.dict["Filter"]; ok {
		var names []string
		if len(fVal.arr) > 0 {
			for _, it := range fVal.arr {
				names = append(names, nameValue(it.raw))
			}
		} else {
			names = append(names, nameValue(fVal.raw))
		}
		for _, fn := range names {
			switch fn {
			case "":
			case "FlateDecode", "Fl":
				flate = true
			default:
				hasOther = true
			}
		}
	}
	if hasOther {
		return nil, ErrPDFInvalid
	}
	if !flate {
		if len(o.stream) > MaxPDFDecompressed || *total+len(o.stream) > maxPDFTotalDecompressed {
			return nil, ErrPDFInvalid
		}
		*total += len(o.stream)
		return o.stream, nil
	}
	zr, err := zlib.NewReader(bytes.NewReader(o.stream))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	remain := min(MaxPDFDecompressed, maxPDFTotalDecompressed-*total)
	if remain <= 0 {
		return nil, ErrPDFInvalid
	}
	dec, err := io.ReadAll(io.LimitReader(zr, int64(remain)+1))
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	if len(dec) > remain {
		return nil, ErrPDFInvalid
	}
	*total += len(dec)
	return dec, nil
}

// ── PDF Object / Value Parser ───────────────────────────────────────────────

func isPDFWS(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n' || b == '\f' || b == 0
}

func isPDFDelim(b byte) bool {
	switch b {
	case '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	}
	return false
}

func isPDFWSOrDelim(b byte) bool { return isPDFWS(b) || isPDFDelim(b) }

func skipWS(raw []byte, i int) int {
	n := len(raw)
	for i < n {
		if isPDFWS(raw[i]) {
			i++
			continue
		}
		if raw[i] == '%' {
			for i < n && raw[i] != '\n' && raw[i] != '\r' {
				i++
			}
			continue
		}
		break
	}
	return i
}

func parseValue(raw []byte, i int) (pdfVal, int) {
	n := len(raw)
	i = skipWS(raw, i)
	if i >= n {
		return pdfVal{}, i
	}
	if i+1 < n && raw[i] == '<' && raw[i+1] == '<' {
		d, end := parseDict(raw, i)
		return pdfVal{raw: string(raw[i:end]), dict: d}, end
	}
	if raw[i] == '[' {
		arr, end := parseArray(raw, i)
		return pdfVal{raw: string(raw[i:end]), arr: arr}, end
	}
	if raw[i] == '(' {
		end := scanLiteralEnd(raw, i)
		return pdfVal{raw: string(raw[i:end])}, end
	}
	if raw[i] == '<' {
		end := bytes.IndexByte(raw[i:], '>')
		if end < 0 {
			return pdfVal{raw: string(raw[i:])}, n
		}
		return pdfVal{raw: string(raw[i : i+end+1])}, i + end + 1
	}
	if raw[i] == '/' {
		j := i + 1
		for j < n && !isPDFWSOrDelim(raw[j]) {
			j++
		}
		return pdfVal{raw: string(raw[i:j])}, j
	}
	// Check for indirect ref "N G R".
	start := i
	tok1End := scanSimpleTokenEnd(raw, start)
	if isDigits(raw[start:tok1End]) {
		p2 := skipWS(raw, tok1End)
		tok2End := scanSimpleTokenEnd(raw, p2)
		if p2 > tok1End && tok2End > p2 && isDigits(raw[p2:tok2End]) {
			p3 := skipWS(raw, tok2End)
			if p3 > tok2End && p3 < n && raw[p3] == 'R' && (p3+1 == n || isPDFWSOrDelim(raw[p3+1])) {
				return pdfVal{raw: string(raw[start:tok1End]) + " " + string(raw[p2:tok2End]) + " R"}, p3 + 1
			}
		}
	}
	return pdfVal{raw: string(raw[start:tok1End])}, tok1End
}

func scanSimpleTokenEnd(raw []byte, i int) int {
	n := len(raw)
	for i < n && !isPDFWSOrDelim(raw[i]) {
		i++
	}
	return i
}

func isDigits(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	for _, c := range b {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func parseDict(raw []byte, i int) (map[string]pdfVal, int) {
	out := map[string]pdfVal{}
	n := len(raw)
	if i+1 >= n || raw[i] != '<' || raw[i+1] != '<' {
		return out, i
	}
	i += 2
	for i < n {
		i = skipWS(raw, i)
		if i+1 < n && raw[i] == '>' && raw[i+1] == '>' {
			return out, i + 2
		}
		if i >= n {
			break
		}
		if raw[i] != '/' {
			_, next := parseValue(raw, i)
			if next <= i {
				i++
			} else {
				i = next
			}
			continue
		}
		kStart := i + 1
		kEnd := kStart
		for kEnd < n && !isPDFWSOrDelim(raw[kEnd]) {
			kEnd++
		}
		key := string(raw[kStart:kEnd])
		val, vEnd := parseValue(raw, kEnd)
		out[key] = val
		if vEnd <= kEnd {
			i = kEnd + 1
		} else {
			i = vEnd
		}
	}
	return out, n
}

func parseArray(raw []byte, i int) ([]pdfVal, int) {
	var arr []pdfVal
	n := len(raw)
	i++ // skip '['
	for i < n {
		i = skipWS(raw, i)
		if i >= n {
			break
		}
		if raw[i] == ']' {
			return arr, i + 1
		}
		v, end := parseValue(raw, i)
		arr = append(arr, v)
		if end <= i {
			i++
		} else {
			i = end
		}
	}
	return arr, n
}

func scanLiteralEnd(raw []byte, i int) int {
	n := len(raw)
	depth := 0
	for i < n {
		switch raw[i] {
		case '\\':
			i += 2
			continue
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i + 1
			}
		}
		i++
	}
	return n
}

func parseRef(s string) (int, bool) {
	fields := strings.Fields(s)
	if len(fields) != 3 || fields[2] != "R" {
		return 0, false
	}
	id, err := strconv.Atoi(fields[0])
	return id, err == nil && id > 0
}

func nameValue(s string) string {
	s = strings.TrimSpace(s)
	return strings.TrimPrefix(s, "/")
}

// ── ToUnicode CMap Parser ───────────────────────────────────────────────────

func parseToUnicodeCMap(data []byte) *fontCMap {
	cm := &fontCMap{entries: map[uint32]map[int]string{}}
	tokens := tokenizeCMap(data)
	for i := 0; i < len(tokens); i++ {
		switch tokens[i] {
		case "begincodespacerange":
			i++
			for i+1 < len(tokens) && tokens[i] != "endcodespacerange" {
				lo, ok1 := decodeHexBytes(tokens[i])
				hi, ok2 := decodeHexBytes(tokens[i+1])
				if ok1 && ok2 && len(lo) == len(hi) && len(lo) >= 1 && len(lo) <= 4 {
					cm.codespace = append(cm.codespace, cmapRange{
						minCode: bytesToUint(lo),
						maxCode: bytesToUint(hi),
						bytes:   len(lo),
					})
				}
				i += 2
			}
		case "beginbfchar":
			i++
			for i+1 < len(tokens) && tokens[i] != "endbfchar" {
				src, ok1 := decodeHexBytes(tokens[i])
				dst, ok2 := decodeHexBytes(tokens[i+1])
				if ok1 && ok2 && len(src) >= 1 && len(src) <= 4 {
					cm.put(bytesToUint(src), len(src), decodeUTF16BE(dst))
				}
				i += 2
			}
		case "beginbfrange":
			i++
			for i+2 < len(tokens) && tokens[i] != "endbfrange" {
				lo, ok1 := decodeHexBytes(tokens[i])
				hi, ok2 := decodeHexBytes(tokens[i+1])
				if !ok1 || !ok2 || len(lo) != len(hi) || len(lo) < 1 || len(lo) > 4 {
					i++
					continue
				}
				loV, hiV := bytesToUint(lo), bytesToUint(hi)
				if hiV < loV || hiV-loV > 65536 {
					i += 3
					continue
				}
				if tokens[i+2] == "[" {
					i += 3
					cur := loV
					for i < len(tokens) && tokens[i] != "]" {
						if cur <= hiV {
							if dst, ok := decodeHexBytes(tokens[i]); ok {
								cm.put(cur, len(lo), decodeUTF16BE(dst))
							}
							cur++
						}
						i++
					}
					if i < len(tokens) && tokens[i] == "]" {
						i++
					}
				} else {
					dst, ok3 := decodeHexBytes(tokens[i+2])
					if ok3 && len(dst) >= 2 {
						base := uint32(dst[len(dst)-2])<<8 | uint32(dst[len(dst)-1])
						prefix := dst[:len(dst)-2]
						for k := uint32(0); k <= hiV-loV; k++ {
							v := base + k
							buf := make([]byte, len(prefix)+2)
							copy(buf, prefix)
							buf[len(prefix)] = byte(v >> 8)
							buf[len(prefix)+1] = byte(v)
							cm.put(loV+k, len(lo), decodeUTF16BE(buf))
						}
					}
					i += 3
				}
			}
		}
	}
	return cm
}

func (cm *fontCMap) put(code uint32, byteLen int, s string) {
	if s == "" {
		return
	}
	byLen := cm.entries[code]
	if byLen == nil {
		byLen = map[int]string{}
		cm.entries[code] = byLen
	}
	byLen[byteLen] = s
}

func (cm *fontCMap) decode(raw []byte) string {
	var b strings.Builder
	lens := cm.byteLengths()
	for i := 0; i < len(raw); {
		matched := false
		for _, bl := range lens {
			if i+bl > len(raw) {
				continue
			}
			code := bytesToUint(raw[i : i+bl])
			if cm.inCodespace(code, bl) {
				if s, ok := cm.entries[code][bl]; ok {
					b.WriteString(s)
					i += bl
					matched = true
					break
				}
			}
			if s, ok := cm.entries[code][bl]; ok {
				b.WriteString(s)
				i += bl
				matched = true
				break
			}
		}
		if !matched {
			if len(cm.codespace) > 0 && i+cm.codespace[0].bytes <= len(raw) {
				i += cm.codespace[0].bytes
			} else {
				i++
			}
		}
	}
	return b.String()
}

func (cm *fontCMap) byteLengths() []int {
	if len(cm.codespace) > 0 {
		seen := map[int]bool{}
		var out []int
		for _, r := range cm.codespace {
			if !seen[r.bytes] {
				seen[r.bytes] = true
				out = append(out, r.bytes)
			}
		}
		sort.Ints(out)
		return out
	}
	return []int{2, 1}
}

func (cm *fontCMap) inCodespace(code uint32, bl int) bool {
	if len(cm.codespace) == 0 {
		return true
	}
	for _, r := range cm.codespace {
		if r.bytes == bl && code >= r.minCode && code <= r.maxCode {
			return true
		}
	}
	return false
}

func tokenizeCMap(data []byte) []string {
	var out []string
	n := len(data)
	for i := 0; i < n; {
		if isPDFWS(data[i]) {
			i++
			continue
		}
		if data[i] == '%' {
			for i < n && data[i] != '\n' && data[i] != '\r' {
				i++
			}
			continue
		}
		if data[i] == '[' || data[i] == ']' {
			out = append(out, string(data[i:i+1]))
			i++
			continue
		}
		if data[i] == '<' {
			end := bytes.IndexByte(data[i:], '>')
			if end < 0 {
				break
			}
			out = append(out, string(data[i:i+end+1]))
			i += end + 1
			continue
		}
		j := i
		for j < n && !isPDFWSOrDelim(data[j]) {
			j++
		}
		if j == i {
			i++
		} else {
			out = append(out, string(data[i:j]))
			i = j
		}
	}
	return out
}

func decodeHexBytes(tok string) ([]byte, bool) {
	if len(tok) < 2 || tok[0] != '<' || tok[len(tok)-1] != '>' {
		return nil, false
	}
	var hexDigits strings.Builder
	for i := 1; i < len(tok)-1; i++ {
		if !isPDFWS(tok[i]) {
			hexDigits.WriteByte(tok[i])
		}
	}
	s := hexDigits.String()
	if len(s)%2 == 1 {
		s += "0"
	}
	out := make([]byte, len(s)/2)
	for i := 0; i < len(s); i += 2 {
		v, err := strconv.ParseUint(s[i:i+2], 16, 8)
		if err != nil {
			return nil, false
		}
		out[i/2] = byte(v)
	}
	return out, true
}

func bytesToUint(b []byte) uint32 {
	var v uint32
	for _, x := range b {
		v = (v << 8) | uint32(x)
	}
	return v
}

func decodeUTF16BE(b []byte) string {
	if len(b)%2 == 1 || len(b) == 0 {
		return string(b)
	}
	u := make([]uint16, len(b)/2)
	for i := 0; i < len(u); i++ {
		u[i] = uint16(b[2*i])<<8 | uint16(b[2*i+1])
	}
	return string(utf16.Decode(u))
}

// ── Content Stream Interpreter ──────────────────────────────────────────────

type csTokenKind uint8

const (
	csOther csTokenKind = iota
	csString
	csHex
	csArray
)

type csToken struct {
	kind csTokenKind
	text string
	raw  []byte
	arr  []csToken
}

func extractSpansFromStream(
	stream []byte,
	page int,
	initCTM mat,
	fonts map[string]int,
	xobjs map[string]int,
	objs map[int]*pdfObj,
	decodeBudget func(*pdfObj) ([]byte, error),
	getCMap func(int) *fontCMap,
	resolveFonts func(pdfVal, map[string]int) map[string]int,
	resolveXObjects func(pdfVal) map[string]int,
	spans *[]pdfSpan,
	depth int,
) {
	if depth > 8 || len(stream) == 0 {
		return
	}
	type gState struct {
		ctm      mat
		fontName string
	}
	ctm := initCTM
	var stack []gState
	tm, tlm := identMat(), identMat()
	tl := 0.0
	fontName := ""
	inText := false

	decodeBytes := func(raw []byte) string {
		if fid := fonts[fontName]; fid > 0 {
			if cm := getCMap(fid); cm != nil {
				return cm.decode(raw)
			}
		}
		return decodeFallbackBytes(raw)
	}

	emit := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		px, py := applyMat(mulMat(tm, ctm), 0, 0)
		*spans = append(*spans, pdfSpan{page: page, x: px, y: py, text: s})
	}

	var args []csToken
	pos := 0
	for {
		tok, next, ok := nextCSToken(stream, pos)
		if !ok {
			break
		}
		pos = next
		if tok.kind == csString || tok.kind == csHex || tok.kind == csArray ||
			strings.HasPrefix(tok.text, "/") || isCSNumber(tok.text) {
			if len(args) < 32 {
				args = append(args, tok)
			}
			continue
		}

		op := tok.text
		switch op {
		case "q":
			if len(stack) < 64 {
				stack = append(stack, gState{ctm: ctm, fontName: fontName})
			}
		case "Q":
			if n := len(stack); n > 0 {
				ctm = stack[n-1].ctm
				fontName = stack[n-1].fontName
				stack = stack[:n-1]
			}
		case "cm":
			if len(args) >= 6 {
				if m, ok := parseMatArgs(args[len(args)-6:]); ok {
					ctm = mulMat(m, ctm)
				}
			}
		case "BT":
			inText = true
			tm, tlm = identMat(), identMat()
		case "ET":
			inText = false
		case "Tf":
			if len(args) >= 2 {
				fontName = nameValue(args[len(args)-2].text)
			}
		case "TL":
			if len(args) >= 1 {
				if v, err := strconv.ParseFloat(args[len(args)-1].text, 64); err == nil {
					tl = v
				}
			}
		case "Td":
			if inText && len(args) >= 2 {
				if tx, ok1 := parseNum(args[len(args)-2].text); ok1 {
					if ty, ok2 := parseNum(args[len(args)-1].text); ok2 {
						tlm = mulMat(mat{1, 0, 0, 1, tx, ty}, tlm)
						tm = tlm
					}
				}
			}
		case "TD":
			if inText && len(args) >= 2 {
				if tx, ok1 := parseNum(args[len(args)-2].text); ok1 {
					if ty, ok2 := parseNum(args[len(args)-1].text); ok2 {
						tl = -ty
						tlm = mulMat(mat{1, 0, 0, 1, tx, ty}, tlm)
						tm = tlm
					}
				}
			}
		case "Tm":
			if inText && len(args) >= 6 {
				if m, ok := parseMatArgs(args[len(args)-6:]); ok {
					tm = m
					tlm = m
				}
			}
		case "T*":
			if inText {
				tlm = mulMat(mat{1, 0, 0, 1, 0, -tl}, tlm)
				tm = tlm
			}
		case "Tj":
			if inText && len(args) >= 1 {
				a := args[len(args)-1]
				if a.kind == csString || a.kind == csHex {
					emit(decodeBytes(a.raw))
				}
			}
		case "'":
			if inText && len(args) >= 1 {
				tlm = mulMat(mat{1, 0, 0, 1, 0, -tl}, tlm)
				tm = tlm
				a := args[len(args)-1]
				if a.kind == csString || a.kind == csHex {
					emit(decodeBytes(a.raw))
				}
			}
		case "\"":
			if inText && len(args) >= 3 {
				tlm = mulMat(mat{1, 0, 0, 1, 0, -tl}, tlm)
				tm = tlm
				a := args[len(args)-1]
				if a.kind == csString || a.kind == csHex {
					emit(decodeBytes(a.raw))
				}
			}
		case "TJ":
			if inText && len(args) >= 1 && args[len(args)-1].kind == csArray {
				var b strings.Builder
				for _, item := range args[len(args)-1].arr {
					if item.kind == csString || item.kind == csHex {
						b.WriteString(decodeBytes(item.raw))
					} else if v, err := strconv.ParseFloat(item.text, 64); err == nil && v <= -180 {
						cur := b.String()
						if cur != "" && !strings.HasSuffix(cur, " ") {
							b.WriteByte(' ')
						}
					}
				}
				emit(b.String())
			}
		case "Do":
			if len(args) >= 1 {
				xName := nameValue(args[len(args)-1].text)
				if xid := xobjs[xName]; xid > 0 {
					if xo := objs[xid]; xo != nil && nameValue(xo.dict["Subtype"].raw) == "Form" {
						if subStream, err := decodeBudget(xo); err == nil {
							subCTM := ctm
							if mv, ok := xo.dict["Matrix"]; ok && len(mv.arr) >= 6 {
								if fm, ok := parsePDFValMat(mv.arr[:6]); ok {
									subCTM = mulMat(fm, subCTM)
								}
							}
							subFonts := fonts
							subXObjs := xobjs
							if rv, ok := xo.dict["Resources"]; ok {
								subFonts = resolveFonts(rv, fonts)
								subXObjs = resolveXObjects(rv)
							}
							extractSpansFromStream(
								subStream, page, subCTM,
								subFonts, subXObjs, objs, decodeBudget, getCMap,
								resolveFonts, resolveXObjects, spans, depth+1,
							)
						}
					}
				}
			}
		}
		args = args[:0]
	}
}

func nextCSToken(b []byte, i int) (csToken, int, bool) {
	n := len(b)
	i = skipWS(b, i)
	if i >= n {
		return csToken{}, i, false
	}
	switch b[i] {
	case '(':
		end := scanLiteralEnd(b, i)
		return csToken{kind: csString, raw: unescapeLiteral(b[i:end])}, end, true
	case '<':
		if i+1 < n && b[i+1] == '<' {
			// Skip inline dictionary token if any.
			_, end := parseDict(b, i)
			return csToken{text: "<<>>"}, end, true
		}
		end := bytes.IndexByte(b[i:], '>')
		if end < 0 {
			return csToken{kind: csHex}, n, true
		}
		raw, _ := decodeHexBytes(string(b[i : i+end+1]))
		return csToken{kind: csHex, raw: raw}, i + end + 1, true
	case '[':
		i++
		var arr []csToken
		for i < n {
			i = skipWS(b, i)
			if i >= n {
				break
			}
			if b[i] == ']' {
				i++
				break
			}
			t, next, ok := nextCSToken(b, i)
			if !ok {
				break
			}
			arr = append(arr, t)
			i = next
		}
		return csToken{kind: csArray, arr: arr}, i, true
	case '/':
		j := i + 1
		for j < n && !isPDFWSOrDelim(b[j]) {
			j++
		}
		return csToken{text: string(b[i:j])}, j, true
	default:
		j := scanSimpleTokenEnd(b, i)
		if j == i {
			j++
		}
		return csToken{text: string(b[i:j])}, j, true
	}
}

func unescapeLiteral(tok []byte) []byte {
	if len(tok) < 2 {
		return nil
	}
	b := tok[1 : len(tok)-1]
	var out []byte
	for i := 0; i < len(b); i++ {
		if b[i] != '\\' {
			out = append(out, b[i])
			continue
		}
		i++
		if i >= len(b) {
			break
		}
		switch b[i] {
		case 'n':
			out = append(out, '\n')
		case 'r':
			out = append(out, '\r')
		case 't':
			out = append(out, '\t')
		case 'b':
			out = append(out, '\b')
		case 'f':
			out = append(out, '\f')
		case '\r':
			if i+1 < len(b) && b[i+1] == '\n' {
				i++
			}
		case '\n':
			// Line continuation: ignored.
		default:
			if b[i] >= '0' && b[i] <= '7' {
				val := int(b[i] - '0')
				for k := 0; k < 2 && i+1 < len(b) && b[i+1] >= '0' && b[i+1] <= '7'; k++ {
					i++
					val = val*8 + int(b[i]-'0')
				}
				out = append(out, byte(val))
			} else {
				out = append(out, b[i])
			}
		}
	}
	return out
}

var winAnsiExtra = map[byte]rune{
	0x80: '€', 0x82: '‚', 0x83: 'ƒ', 0x84: '„', 0x85: '…', 0x86: '†', 0x87: '‡',
	0x88: 'ˆ', 0x89: '‰', 0x8A: 'Š', 0x8B: '‹', 0x8C: 'Œ', 0x8E: 'Ž',
	0x91: '‘', 0x92: '’', 0x93: '“', 0x94: '”', 0x95: '•', 0x96: '–', 0x97: '—',
	0x98: '˜', 0x99: '™', 0x9A: 'š', 0x9B: '›', 0x9C: 'œ', 0x9E: 'ž', 0x9F: 'Ÿ',
}

func decodeFallbackBytes(b []byte) string {
	if len(b) >= 2 && b[0] == 0xFE && b[1] == 0xFF {
		return decodeUTF16BE(b[2:])
	}
	var sb strings.Builder
	for _, x := range b {
		switch {
		case x == '\n' || x == '\r' || x == '\t' || (x >= 0x20 && x <= 0x7E):
			sb.WriteByte(x)
		case x >= 0x80 && x <= 0x9F:
			if r, ok := winAnsiExtra[x]; ok {
				sb.WriteRune(r)
			}
		case x >= 0xA0:
			sb.WriteRune(rune(x))
		}
	}
	return sb.String()
}

func isCSNumber(s string) bool {
	if s == "" {
		return false
	}
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

func parseNum(s string) (float64, bool) {
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil && !math.IsNaN(v) && !math.IsInf(v, 0)
}

func parseMatArgs(args []csToken) (mat, bool) {
	var m mat
	for i := 0; i < 6; i++ {
		v, ok := parseNum(args[i].text)
		if !ok {
			return m, false
		}
		m[i] = v
	}
	return m, true
}

func parsePDFValMat(args []pdfVal) (mat, bool) {
	var m mat
	for i := 0; i < 6; i++ {
		v, ok := parseNum(strings.TrimSpace(args[i].raw))
		if !ok {
			return m, false
		}
		m[i] = v
	}
	return m, true
}

func assembleLines(spans []pdfSpan) string {
	if len(spans) == 0 {
		return ""
	}
	// Group per page: higher Y comes first (standard PDF bottom-up coords).
	sort.SliceStable(spans, func(i, j int) bool {
		if spans[i].page != spans[j].page {
			return spans[i].page < spans[j].page
		}
		if math.Abs(spans[i].y-spans[j].y) > 3.0 {
			return spans[i].y > spans[j].y
		}
		return spans[i].x < spans[j].x
	})

	type line struct {
		page  int
		y     float64
		parts []pdfSpan
	}
	var lines []line
	for _, sp := range spans {
		if len(lines) > 0 && lines[len(lines)-1].page == sp.page && math.Abs(lines[len(lines)-1].y-sp.y) <= 3.0 {
			lines[len(lines)-1].parts = append(lines[len(lines)-1].parts, sp)
		} else {
			lines = append(lines, line{page: sp.page, y: sp.y, parts: []pdfSpan{sp}})
		}
	}

	var out []string
	for _, l := range lines {
		sort.SliceStable(l.parts, func(i, j int) bool { return l.parts[i].x < l.parts[j].x })
		var sb strings.Builder
		for _, p := range l.parts {
			if p.text == "" {
				continue
			}
			if sb.Len() > 0 {
				sb.WriteByte(' ')
			}
			sb.WriteString(p.text)
		}
		if s := strings.TrimSpace(sb.String()); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, "\n")
}
