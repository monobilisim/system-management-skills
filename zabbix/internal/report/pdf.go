// Package report writes the PDF reports of report_generate: A4 pages, the standard Helvetica
// fonts, text, filled shapes and tables with page breaks. No dependencies.
package report

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"math"
	"strings"
)

// A4 in points.
const (
	PageWidth  = 595.0
	PageHeight = 842.0
	Margin     = 40.0
)

// Doc is a PDF being written. Coordinates are points from the top left corner.
type Doc struct {
	pages []*bytes.Buffer
	cur   *bytes.Buffer
	// Y is where the next block starts, from the top.
	Y float64
	// Footer is drawn on every page with "Page i of n" when the document is finished.
	Footer string
}

// New starts a document with one empty page.
func New() *Doc {
	d := &Doc{}
	d.AddPage()
	return d
}

// AddPage starts a new page and puts Y at the top margin.
func (d *Doc) AddPage() {
	d.cur = &bytes.Buffer{}
	d.pages = append(d.pages, d.cur)
	d.Y = Margin
}

// Pages is the number of pages so far.
func (d *Doc) Pages() int { return len(d.pages) }

// Need starts a new page when less than h points are left above the bottom margin.
func (d *Doc) Need(h float64) bool {
	if d.Y+h > PageHeight-Margin-20 {
		d.AddPage()
		return true
	}
	return false
}

// Color is RGB, each 0 to 1.
type Color struct{ R, G, B float64 }

var (
	Black = Color{0, 0, 0}
	Grey  = Color{0.45, 0.45, 0.45}
	Light = Color{0.93, 0.94, 0.96}
	Head  = Color{0.16, 0.24, 0.38}
	Green = Color{0.18, 0.6, 0.33}
	Amber = Color{0.9, 0.6, 0.1}
	Red   = Color{0.8, 0.2, 0.2}
	White = Color{1, 1, 1}
)

func (d *Doc) fill(c Color) { fmt.Fprintf(d.cur, "%.3f %.3f %.3f rg\n", c.R, c.G, c.B) }

// Text writes s with its baseline at (x, y from the top).
func (d *Doc) Text(x, y, size float64, bold bool, c Color, s string) {
	font := "F1"
	if bold {
		font = "F2"
	}
	d.fill(c)
	fmt.Fprintf(d.cur, "BT /%s %.1f Tf %.2f %.2f Td (%s) Tj ET\n", font, size, x, PageHeight-y, escape(s))
}

// Rect fills a rectangle whose top left corner is (x, y from the top).
func (d *Doc) Rect(x, y, w, h float64, c Color) {
	d.fill(c)
	fmt.Fprintf(d.cur, "%.2f %.2f %.2f %.2f re f\n", x, PageHeight-y-h, w, h)
}

// Gauge draws a half-circle gauge centred at (cx, cy from the top), filled to share (0 to 1),
// with label under it.
func (d *Doc) Gauge(cx, cy, r, share float64, c Color, label string) {
	share = math.Max(0, math.Min(1, share))
	d.arc(cx, cy, r, r*0.62, 0, 1, Light)
	d.arc(cx, cy, r, r*0.62, 0, share, c)
	w := TextWidth(label, 16)
	d.Text(cx-w/2, cy-4, 16, true, Black, label)
}

// arc fills the ring between radius r and ri from fraction a to b of a half circle (left to right).
func (d *Doc) arc(cx, cy, r, ri, a, b float64, c Color) {
	if b <= a {
		return
	}
	const steps = 60
	y0 := PageHeight - cy
	pt := func(rad, f float64) (float64, float64) {
		ang := math.Pi * (1 - f)
		return cx + rad*math.Cos(ang), y0 + rad*math.Sin(ang)
	}
	d.fill(c)
	x, y := pt(r, a)
	fmt.Fprintf(d.cur, "%.2f %.2f m\n", x, y)
	for i := 1; i <= steps; i++ {
		x, y = pt(r, a+(b-a)*float64(i)/steps)
		fmt.Fprintf(d.cur, "%.2f %.2f l\n", x, y)
	}
	for i := steps; i >= 0; i-- {
		x, y = pt(ri, a+(b-a)*float64(i)/steps)
		fmt.Fprintf(d.cur, "%.2f %.2f l\n", x, y)
	}
	d.cur.WriteString("h f\n")
}

// Paragraph writes text wrapped to width, starting at Y, and moves Y below it.
func (d *Doc) Paragraph(x, width, size float64, c Color, text string) {
	line := ""
	flush := func() {
		d.Need(size * 1.4)
		d.Text(x, d.Y+size, size, false, c, line)
		d.Y += size * 1.4
		line = ""
	}
	for _, word := range strings.Fields(text) {
		next := strings.TrimSpace(line + " " + word)
		if line != "" && TextWidth(next, size) > width {
			flush()
			next = word
		}
		line = next
	}
	if line != "" {
		flush()
	}
}

// Column of a table: title, width in points, right-aligned or not.
type Column struct {
	Title string
	Width float64
	Right bool
}

// Table writes rows under a header, starting at Y, with page breaks that repeat the header.
// colors, when given, colours the cell text per row and column (nil keeps black).
func (d *Doc) Table(cols []Column, rows [][]string, colors func(row, col int) *Color) {
	const size, rowH = 8.5, 15.0
	header := func() {
		x := Margin
		d.Rect(Margin, d.Y, PageWidth-2*Margin, rowH, Head)
		for _, c := range cols {
			d.cell(x, d.Y, c, c.Title, size, true, White)
			x += c.Width
		}
		d.Y += rowH
	}
	d.Need(rowH * 3)
	header()
	for i, row := range rows {
		if d.Need(rowH) {
			header()
		}
		if i%2 == 1 {
			d.Rect(Margin, d.Y, PageWidth-2*Margin, rowH, Light)
		}
		x := Margin
		for j, c := range cols {
			color := Black
			if colors != nil {
				if cc := colors(i, j); cc != nil {
					color = *cc
				}
			}
			value := ""
			if j < len(row) {
				value = row[j]
			}
			d.cell(x, d.Y, c, value, size, false, color)
			x += c.Width
		}
		d.Y += rowH
	}
	d.Y += 8
}

func (d *Doc) cell(x, y float64, c Column, s string, size float64, bold bool, color Color) {
	const pad = 4
	measure := size
	if bold {
		measure *= 1.1 // Helvetica-Bold is wider than the estimate
	}
	s = Fit(s, c.Width-2*pad, measure)
	tx := x + pad
	if c.Right {
		tx = x + c.Width - pad - TextWidth(s, measure)
	}
	d.Text(tx, y+size+3, size, bold, color, s)
}

// Fit cuts s with "..." so it is at most width points wide.
func Fit(s string, width, size float64) string {
	if TextWidth(s, size) <= width {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && TextWidth(string(r)+"...", size) > width {
		r = r[:len(r)-1]
	}
	return string(r) + "..."
}

// TextWidth estimates the width of s in Helvetica: average glyph widths, narrow and wide
// letters apart. Close enough to fit table cells.
func TextWidth(s string, size float64) float64 {
	w := 0.0
	for _, r := range s {
		switch {
		case strings.ContainsRune("iljtfI.,:;'|!() ", r):
			w += 0.28
		case strings.ContainsRune("mwMW@%", r):
			w += 0.83
		case r >= 'A' && r <= 'Z':
			w += 0.67
		default:
			w += 0.55
		}
	}
	return w * size
}

// Bytes finishes the document: footers, then the PDF file.
func (d *Doc) Bytes() []byte {
	n := len(d.pages)
	for i, p := range d.pages {
		d.cur = p
		footer := fmt.Sprintf("Page %d of %d", i+1, n)
		if d.Footer != "" {
			d.Text(Margin, PageHeight-Margin+10, 7.5, false, Grey, d.Footer)
		}
		d.Text(PageWidth-Margin-TextWidth(footer, 7.5), PageHeight-Margin+10, 7.5, false, Grey, footer)
	}
	var out bytes.Buffer
	var offsets []int
	obj := func(body string) {
		offsets = append(offsets, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	out.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	// 1 catalog, 2 pages, 3 and 4 fonts, then per page: page object, content stream.
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	kids := make([]string, n)
	for i := range d.pages {
		kids[i] = fmt.Sprintf("%d 0 R", 5+2*i)
	}
	obj(fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", n, strings.Join(kids, " ")))
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>")
	for i, p := range d.pages {
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.0f %.0f] /Resources << /Font << /F1 3 0 R /F2 4 0 R >> >> /Contents %d 0 R >>",
			PageWidth, PageHeight, 6+2*i))
		var z bytes.Buffer
		zw := zlib.NewWriter(&z)
		_, _ = zw.Write(p.Bytes())
		_ = zw.Close()
		obj(fmt.Sprintf("<< /Length %d /Filter /FlateDecode >>\nstream\n%s\nendstream", z.Len(), z.Bytes()))
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return out.Bytes()
}

// turkish maps the letters WinAnsiEncoding lacks to their nearest Latin letter.
var turkish = map[rune]byte{'ğ': 'g', 'Ğ': 'G', 'ş': 's', 'Ş': 'S', 'ı': 'i', 'İ': 'I'}

// escape encodes s in WinAnsiEncoding for a PDF string. Letters it lacks become their nearest
// Latin letter or "?".
func escape(s string) string {
	var b strings.Builder
	for _, r := range s {
		var c byte
		switch {
		case r == '(' || r == ')' || r == '\\':
			b.WriteByte('\\')
			c = byte(r)
		case r == '\n' || r == '\r' || r == '\t':
			c = ' '
		case r >= 0x20 && r < 0x7f, r >= 0xa0 && r <= 0xff:
			c = byte(r)
		case turkish[r] != 0:
			c = turkish[r]
		default:
			c = '?'
		}
		if c >= 0x80 {
			fmt.Fprintf(&b, "\\%03o", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}
