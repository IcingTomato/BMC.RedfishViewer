package export

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"strings"
	"unicode/utf8"
)

// XLSXSheet describes a single worksheet in a generated OOXML .xlsx workbook.
type XLSXSheet struct {
	Name    string
	Headers []string
	Rows    [][]string
}

// BuildXLSX constructs a valid OOXML .xlsx workbook using only the Go standard library.
func BuildXLSX(sheets []XLSXSheet) ([]byte, error) {
	if len(sheets) == 0 {
		sheets = []XLSXSheet{{Name: "Sheet1", Headers: []string{"Info"}, Rows: [][]string{{"No data"}}}}
	}
	usedNames := make(map[string]int, len(sheets))
	names := make([]string, len(sheets))
	for i, s := range sheets {
		names[i] = uniqueSheetName(s.Name, usedNames)
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	if err := writeZipFile(zw, "[Content_Types].xml", buildContentTypesXML(len(sheets))); err != nil {
		return nil, err
	}
	if err := writeZipFile(zw, "_rels/.rels", rootRelsXML); err != nil {
		return nil, err
	}
	if err := writeZipFile(zw, "xl/workbook.xml", buildWorkbookXML(names)); err != nil {
		return nil, err
	}
	if err := writeZipFile(zw, "xl/_rels/workbook.xml.rels", buildWorkbookRelsXML(len(sheets))); err != nil {
		return nil, err
	}
	if err := writeZipFile(zw, "xl/styles.xml", stylesXML); err != nil {
		return nil, err
	}
	for i, s := range sheets {
		path := fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1)
		if err := writeZipFile(zw, path, buildWorksheetXML(s)); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeZipFile(zw *zip.Writer, name, content string) error {
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = w.Write([]byte(content))
	return err
}

const rootRelsXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>
</Relationships>`

const stylesXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <fonts count="2">
    <font><sz val="11"/><name val="Calibri"/></font>
    <font><b/><sz val="11"/><color rgb="FF1F2328"/><name val="Calibri"/></font>
  </fonts>
  <fills count="3">
    <fill><patternFill patternType="none"/></fill>
    <fill><patternFill patternType="gray125"/></fill>
    <fill><patternFill patternType="solid"><fgColor rgb="FFEBF3FD"/><bgColor indexed="64"/></patternFill></fill>
  </fills>
  <borders count="2">
    <border><left/><right/><top/><bottom/><diagonal/></border>
    <border>
      <left style="thin"><color rgb="FFD0D7DE"/></left>
      <right style="thin"><color rgb="FFD0D7DE"/></right>
      <top style="thin"><color rgb="FFD0D7DE"/></top>
      <bottom style="thin"><color rgb="FF8AB4F8"/></bottom>
      <diagonal/>
    </border>
  </borders>
  <cellStyleXfs count="1">
    <xf numFmtId="0" fontId="0" fillId="0" borderId="0"/>
  </cellStyleXfs>
  <cellXfs count="2">
    <xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>
    <xf numFmtId="0" fontId="1" fillId="2" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1"/>
  </cellXfs>
</styleSheet>`

func buildContentTypesXML(sheetCount int) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">`)
	b.WriteString(`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>`)
	b.WriteString(`<Default Extension="xml" ContentType="application/xml"/>`)
	b.WriteString(`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>`)
	b.WriteString(`<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>`)
	for i := 1; i <= sheetCount; i++ {
		fmt.Fprintf(&b, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, i)
	}
	b.WriteString(`</Types>`)
	return b.String()
}

func buildWorkbookXML(names []string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">`)
	b.WriteString(`<sheets>`)
	for i, name := range names {
		fmt.Fprintf(&b, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, xmlAttrEscape(name), i+1, i+1)
	}
	b.WriteString(`</sheets></workbook>`)
	return b.String()
}

func buildWorkbookRelsXML(sheetCount int) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	for i := 1; i <= sheetCount; i++ {
		fmt.Fprintf(&b, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>`, i, i)
	}
	fmt.Fprintf(&b, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>`, sheetCount+1)
	b.WriteString(`</Relationships>`)
	return b.String()
}

func buildWorksheetXML(s XLSXSheet) string {
	numCols := len(s.Headers)
	for _, r := range s.Rows {
		if len(r) > numCols {
			numCols = len(r)
		}
	}
	widths := make([]int, numCols)
	for c := 0; c < numCols; c++ {
		widths[c] = 10
	}
	for c, h := range s.Headers {
		if w := displayWidth(h) + 4; w > widths[c] {
			widths[c] = w
		}
	}
	for _, row := range s.Rows {
		for c, v := range row {
			if c >= numCols {
				break
			}
			if w := displayWidth(v) + 2; w > widths[c] {
				widths[c] = w
			}
		}
	}
	for c := range widths {
		if widths[c] > 60 {
			widths[c] = 60
		}
	}

	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	// Freeze header row
	b.WriteString(`<sheetViews><sheetView workbookViewId="0"><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews>`)
	if numCols > 0 {
		b.WriteString(`<cols>`)
		for c, w := range widths {
			fmt.Fprintf(&b, `<col min="%d" max="%d" width="%d" customWidth="1"/>`, c+1, c+1, w)
		}
		b.WriteString(`</cols>`)
	}
	b.WriteString(`<sheetData>`)
	if len(s.Headers) > 0 {
		b.WriteString(`<row r="1">`)
		for c, h := range s.Headers {
			writeInlineCell(&b, c, 1, h, true)
		}
		b.WriteString(`</row>`)
	}
	for rIdx, row := range s.Rows {
		rowNum := rIdx + 2
		fmt.Fprintf(&b, `<row r="%d">`, rowNum)
		for c, val := range row {
			writeInlineCell(&b, c, rowNum, val, false)
		}
		b.WriteString(`</row>`)
	}
	b.WriteString(`</sheetData>`)
	if len(s.Headers) > 0 {
		endCol := colLetters(len(s.Headers) - 1)
		endRow := len(s.Rows) + 1
		if endRow < 1 {
			endRow = 1
		}
		fmt.Fprintf(&b, `<autoFilter ref="A1:%s%d"/>`, endCol, endRow)
	}
	b.WriteString(`</worksheet>`)
	return b.String()
}

func writeInlineCell(b *strings.Builder, colIdx, rowNum int, raw string, header bool) {
	ref := colLetters(colIdx) + fmt.Sprintf("%d", rowNum)
	val := stripInvalidXMLChars(raw)
	styleAttr := ""
	if header {
		styleAttr = ` s="1"`
	}
	fmt.Fprintf(b, `<c r="%s"%s t="inlineStr"><is><t xml:space="preserve">`, ref, styleAttr)
	_ = xml.EscapeText(b, []byte(val))
	b.WriteString(`</t></is></c>`)
}

func colLetters(idx int) string {
	var buf [8]byte
	pos := len(buf)
	n := idx + 1
	for n > 0 {
		n--
		pos--
		buf[pos] = byte('A' + n%26)
		n /= 26
	}
	return string(buf[pos:])
}

func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		if r == '\n' || r == '\r' {
			break
		}
		if r > 0x7F {
			w += 2
		} else {
			w++
		}
	}
	return w
}

// stripInvalidXMLChars removes control characters illegal in XML 1.0 (keeping \t, \n, \r).
func stripInvalidXMLChars(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == 0x9 || r == 0xA || r == 0xD:
			b.WriteRune(r)
		case r >= 0x20 && r <= 0xD7FF:
			b.WriteRune(r)
		case r >= 0xE000 && r <= 0xFFFD:
			b.WriteRune(r)
		case r >= 0x10000 && r <= 0x10FFFF:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func xmlAttrEscape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(stripInvalidXMLChars(s)))
	return b.String()
}

func uniqueSheetName(raw string, used map[string]int) string {
	cleaned := strings.TrimSpace(stripInvalidXMLChars(raw))
	replacer := strings.NewReplacer(":", "-", "\\", "-", "/", "-", "?", "", "*", "", "[", "(", "]", ")")
	cleaned = replacer.Replace(cleaned)
	if cleaned == "" {
		cleaned = "Sheet"
	}
	base := truncateRunes(cleaned, 31)
	if _, exists := used[strings.ToLower(base)]; !exists {
		used[strings.ToLower(base)] = 1
		return base
	}
	for n := 2; ; n++ {
		suffix := fmt.Sprintf(" (%d)", n)
		cand := truncateRunes(cleaned, 31-utf8.RuneCountInString(suffix)) + suffix
		if _, exists := used[strings.ToLower(cand)]; !exists {
			used[strings.ToLower(cand)] = 1
			return cand
		}
	}
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes])
}
