package main

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// ---------- generic XML helpers ----------

const relNS = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"

type relationships struct {
	Rels []struct {
		ID         string `xml:"Id,attr"`
		Type       string `xml:"Type,attr"`
		Target     string `xml:"Target,attr"`
		TargetMode string `xml:"TargetMode,attr"`
	} `xml:"Relationship"`
}

type book struct {
	files map[string]*zip.File
}

func openBook(r *zip.Reader) *book {
	b := &book{files: map[string]*zip.File{}}
	for _, f := range r.File {
		b.files[strings.TrimPrefix(f.Name, "/")] = f
	}
	return b
}

func (b *book) read(name string) ([]byte, error) {
	f, ok := b.files[name]
	if !ok {
		return nil, fmt.Errorf("missing part %s", name)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

func (b *book) has(name string) bool { _, ok := b.files[name]; return ok }

func (b *book) unmarshal(name string, v any) error {
	data, err := b.read(name)
	if err != nil {
		return err
	}
	return xml.Unmarshal(data, v)
}

// rels returns relationships of a part, keyed by Id, with targets resolved to package paths
// (external targets are left as-is).
func (b *book) rels(part string) map[string]relTarget {
	out := map[string]relTarget{}
	relPath := path.Join(path.Dir(part), "_rels", path.Base(part)+".rels")
	var r relationships
	if err := b.unmarshal(relPath, &r); err != nil {
		return out
	}
	for _, x := range r.Rels {
		t := x.Target
		external := strings.EqualFold(x.TargetMode, "External")
		if !external {
			if strings.HasPrefix(t, "/") {
				t = strings.TrimPrefix(t, "/")
			} else {
				t = path.Clean(path.Join(path.Dir(part), t))
			}
		}
		out[x.ID] = relTarget{Target: t, External: external, Type: x.Type}
	}
	return out
}

type relTarget struct {
	Target   string
	External bool
	Type     string
}

// ---------- workbook ----------

type workbookXML struct {
	Sheets []struct {
		Name  string `xml:"name,attr"`
		State string `xml:"state,attr"`
		RID   string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
	} `xml:"sheets>sheet"`
}

type sheetRef struct {
	Name string
	Part string
}

func (b *book) sheets() ([]sheetRef, error) {
	var wb workbookXML
	if err := b.unmarshal("xl/workbook.xml", &wb); err != nil {
		return nil, err
	}
	rels := b.rels("xl/workbook.xml")
	var out []sheetRef
	for _, s := range wb.Sheets {
		if t, ok := rels[s.RID]; ok {
			out = append(out, sheetRef{Name: s.Name, Part: t.Target})
		}
	}
	return out, nil
}

// ---------- shared strings ----------

type sstXML struct {
	SI []richText `xml:"si"`
}

type richText struct {
	T string `xml:"t"`
	R []struct {
		T string `xml:"t"`
	} `xml:"r"`
}

func (rt richText) text() string {
	if len(rt.R) == 0 {
		return rt.T
	}
	var sb strings.Builder
	sb.WriteString(rt.T)
	for _, r := range rt.R {
		sb.WriteString(r.T)
	}
	return sb.String()
}

func (b *book) sharedStrings() []string {
	var s sstXML
	if err := b.unmarshal("xl/sharedStrings.xml", &s); err != nil {
		return nil
	}
	out := make([]string, len(s.SI))
	for i, si := range s.SI {
		out[i] = si.text()
	}
	return out
}

// ---------- theme + colors ----------

type colorXML struct {
	RGB     string  `xml:"rgb,attr"`
	Theme   *int    `xml:"theme,attr"`
	Tint    float64 `xml:"tint,attr"`
	Indexed *int    `xml:"indexed,attr"`
	Auto    string  `xml:"auto,attr"`
}

type themeXML struct {
	Scheme struct {
		Items []struct {
			XMLName xml.Name
			Srgb    *struct {
				Val string `xml:"val,attr"`
			} `xml:"srgbClr"`
			Sys *struct {
				Last string `xml:"lastClr,attr"`
			} `xml:"sysClr"`
		} `xml:",any"`
	} `xml:"themeElements>clrScheme"`
}

type theme struct {
	byName map[string]string // dk1, lt1, accent1 ...
	list   []string          // in file order
}

func (b *book) theme() theme {
	t := theme{byName: map[string]string{}}
	var tx themeXML
	if err := b.unmarshal("xl/theme/theme1.xml", &tx); err != nil {
		return t
	}
	for _, it := range tx.Scheme.Items {
		v := ""
		if it.Srgb != nil {
			v = it.Srgb.Val
		} else if it.Sys != nil {
			v = it.Sys.Last
		}
		t.byName[it.XMLName.Local] = strings.ToUpper(v)
		t.list = append(t.list, strings.ToUpper(v))
	}
	return t
}

// Excel theme index -> scheme slot (0/1 and 2/3 are swapped relative to file order).
func (t theme) index(i int) string {
	order := []string{"lt1", "dk1", "lt2", "dk2", "accent1", "accent2", "accent3", "accent4", "accent5", "accent6", "hlink", "folHlink"}
	if i < 0 || i >= len(order) {
		return ""
	}
	return t.byName[order[i]]
}

var indexedPalette = []string{
	"000000", "FFFFFF", "FF0000", "00FF00", "0000FF", "FFFF00", "FF00FF", "00FFFF",
	"000000", "FFFFFF", "FF0000", "00FF00", "0000FF", "FFFF00", "FF00FF", "00FFFF",
	"800000", "008000", "000080", "808000", "800080", "008080", "C0C0C0", "808080",
	"9999FF", "993366", "FFFFCC", "CCFFFF", "660066", "FF8080", "0066CC", "CCCCFF",
	"000080", "FF00FF", "FFFF00", "00FFFF", "800080", "800000", "008080", "0000FF",
	"00CCFF", "CCFFFF", "CCFFCC", "FFFF99", "99CCFF", "FF99CC", "CC99FF", "FFCC99",
	"3366FF", "33CCCC", "99CC00", "FFCC00", "FF9900", "FF6600", "666699", "969696",
	"003366", "339966", "003300", "333300", "993300", "993366", "333399", "333333",
}

// resolve returns "#RRGGBB" or "" when the color is automatic / unknown.
func (t theme) resolve(c *colorXML) string {
	if c == nil {
		return ""
	}
	hex := ""
	switch {
	case c.RGB != "":
		hex = c.RGB
		if len(hex) == 8 {
			hex = hex[2:]
		}
	case c.Theme != nil:
		hex = t.index(*c.Theme)
	case c.Indexed != nil:
		if *c.Indexed < len(indexedPalette) {
			hex = indexedPalette[*c.Indexed]
		}
	}
	if len(hex) != 6 {
		return ""
	}
	if c.Tint != 0 {
		hex = applyTint(hex, c.Tint)
	}
	return "#" + strings.ToUpper(hex)
}

func applyTint(hex string, tint float64) string {
	r, _ := strconv.ParseUint(hex[0:2], 16, 8)
	g, _ := strconv.ParseUint(hex[2:4], 16, 8)
	bl, _ := strconv.ParseUint(hex[4:6], 16, 8)
	h, l, s := rgbToHLS(float64(r)/255, float64(g)/255, float64(bl)/255)
	if tint < 0 {
		l = l * (1 + tint)
	} else {
		l = l*(1-tint) + tint
	}
	rr, gg, bb := hlsToRGB(h, l, s)
	return fmt.Sprintf("%02X%02X%02X", int(math.Round(rr*255)), int(math.Round(gg*255)), int(math.Round(bb*255)))
}

func rgbToHLS(r, g, b float64) (h, l, s float64) {
	mx := math.Max(r, math.Max(g, b))
	mn := math.Min(r, math.Min(g, b))
	l = (mx + mn) / 2
	if mx == mn {
		return 0, l, 0
	}
	d := mx - mn
	if l > 0.5 {
		s = d / (2 - mx - mn)
	} else {
		s = d / (mx + mn)
	}
	switch mx {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h / 6, l, s
}

func hlsToRGB(h, l, s float64) (float64, float64, float64) {
	if s == 0 {
		return l, l, l
	}
	var q float64
	if l < 0.5 {
		q = l * (1 + s)
	} else {
		q = l + s - l*s
	}
	p := 2*l - q
	f := func(t float64) float64 {
		if t < 0 {
			t++
		}
		if t > 1 {
			t--
		}
		switch {
		case t < 1.0/6:
			return p + (q-p)*6*t
		case t < 0.5:
			return q
		case t < 2.0/3:
			return p + (q-p)*(2.0/3-t)*6
		}
		return p
	}
	return f(h + 1.0/3), f(h), f(h - 1.0/3)
}

// ---------- styles ----------

type stylesXML struct {
	Fonts []struct {
		B  *struct{} `xml:"b"`
		I  *struct{} `xml:"i"`
		U  *struct{} `xml:"u"`
		Sz *struct {
			Val float64 `xml:"val,attr"`
		} `xml:"sz"`
		Color *colorXML `xml:"color"`
		Name  *struct {
			Val string `xml:"val,attr"`
		} `xml:"name"`
	} `xml:"fonts>font"`
	Fills []struct {
		Pattern *struct {
			Type string    `xml:"patternType,attr"`
			Fg   *colorXML `xml:"fgColor"`
			Bg   *colorXML `xml:"bgColor"`
		} `xml:"patternFill"`
		Gradient *struct {
			Stops []struct {
				Color *colorXML `xml:"color"`
			} `xml:"stop"`
		} `xml:"gradientFill"`
	} `xml:"fills>fill"`
	Borders []struct {
		Left   borderSide `xml:"left"`
		Right  borderSide `xml:"right"`
		Top    borderSide `xml:"top"`
		Bottom borderSide `xml:"bottom"`
	} `xml:"borders>border"`
	CellXfs []struct {
		FontID   int `xml:"fontId,attr"`
		FillID   int `xml:"fillId,attr"`
		BorderID int `xml:"borderId,attr"`
		Align    *struct {
			H    string `xml:"horizontal,attr"`
			V    string `xml:"vertical,attr"`
			Wrap string `xml:"wrapText,attr"`
		} `xml:"alignment"`
	} `xml:"cellXfs>xf"`
}

type borderSide struct {
	Style string    `xml:"style,attr"`
	Color *colorXML `xml:"color"`
}

type cellStyle struct {
	Bold, Italic, Underline bool
	FontSize                float64 // pt
	FontColor               string
	FontName                string
	Fill                    string
	Borders                 [4]string // css for top,right,bottom,left ("" = none)
	HAlign, VAlign          string
	Wrap                    bool
}

func borderCSS(t theme, s borderSide) string {
	if s.Style == "" || s.Style == "none" {
		return ""
	}
	w, st := 1, "solid"
	switch s.Style {
	case "medium", "mediumDashed", "mediumDashDot", "mediumDashDotDot", "slantDashDot":
		w = 2
	case "thick":
		w = 3
	case "double":
		w, st = 3, "double"
	}
	if strings.Contains(strings.ToLower(s.Style), "dash") {
		st = "dashed"
	} else if s.Style == "dotted" || s.Style == "hair" {
		st = "dotted"
	}
	c := t.resolve(s.Color)
	if c == "" {
		c = "#000000"
	}
	return fmt.Sprintf("%dpx %s %s", w, st, c)
}

func (b *book) styles(t theme) []cellStyle {
	var sx stylesXML
	if err := b.unmarshal("xl/styles.xml", &sx); err != nil {
		return nil
	}
	out := make([]cellStyle, len(sx.CellXfs))
	for i, xf := range sx.CellXfs {
		cs := cellStyle{FontSize: 11}
		if xf.FontID < len(sx.Fonts) {
			f := sx.Fonts[xf.FontID]
			cs.Bold, cs.Italic, cs.Underline = f.B != nil, f.I != nil, f.U != nil
			if f.Sz != nil {
				cs.FontSize = f.Sz.Val
			}
			cs.FontColor = t.resolve(f.Color)
			if f.Name != nil {
				cs.FontName = f.Name.Val
			}
		}
		if xf.FillID < len(sx.Fills) {
			fl := sx.Fills[xf.FillID]
			if fl.Pattern != nil && fl.Pattern.Type != "" && fl.Pattern.Type != "none" {
				cs.Fill = t.resolve(fl.Pattern.Fg)
				if cs.Fill == "" && fl.Pattern.Type == "solid" {
					cs.Fill = t.resolve(fl.Pattern.Bg)
				}
			} else if fl.Gradient != nil && len(fl.Gradient.Stops) > 0 {
				cs.Fill = t.resolve(fl.Gradient.Stops[0].Color)
			}
		}
		if xf.BorderID < len(sx.Borders) {
			bd := sx.Borders[xf.BorderID]
			cs.Borders = [4]string{borderCSS(t, bd.Top), borderCSS(t, bd.Right), borderCSS(t, bd.Bottom), borderCSS(t, bd.Left)}
		}
		if xf.Align != nil {
			cs.HAlign, cs.VAlign = xf.Align.H, xf.Align.V
			cs.Wrap = xf.Align.Wrap == "1" || xf.Align.Wrap == "true"
		}
		out[i] = cs
	}
	return out
}

// ---------- worksheet ----------

type sheetXML struct {
	Format struct {
		DefaultColWidth float64 `xml:"defaultColWidth,attr"`
		BaseColWidth    float64 `xml:"baseColWidth,attr"`
		DefaultRowHt    float64 `xml:"defaultRowHeight,attr"`
	} `xml:"sheetFormatPr"`
	Cols []struct {
		Min    int     `xml:"min,attr"`
		Max    int     `xml:"max,attr"`
		Width  float64 `xml:"width,attr"`
		Hidden string  `xml:"hidden,attr"`
	} `xml:"cols>col"`
	Rows []struct {
		R      int     `xml:"r,attr"`
		Ht     float64 `xml:"ht,attr"`
		Hidden string  `xml:"hidden,attr"`
		Cells  []struct {
			R  string    `xml:"r,attr"`
			S  int       `xml:"s,attr"`
			T  string    `xml:"t,attr"`
			V  string    `xml:"v"`
			IS *richText `xml:"is"`
		} `xml:"c"`
	} `xml:"sheetData>row"`
	Merges []struct {
		Ref string `xml:"ref,attr"`
	} `xml:"mergeCells>mergeCell"`
	Hyperlinks []struct {
		Ref      string `xml:"ref,attr"`
		RID      string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		Location string `xml:"location,attr"`
	} `xml:"hyperlinks>hyperlink"`
	Drawing *struct {
		RID string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
	} `xml:"drawing"`
}

var cellRefRE = regexp.MustCompile(`^\$?([A-Za-z]+)\$?(\d+)$`)

// parseRef returns 0-based col,row.
func parseRef(ref string) (int, int, bool) {
	m := cellRefRE.FindStringSubmatch(strings.TrimSpace(ref))
	if m == nil {
		return 0, 0, false
	}
	col := 0
	for _, ch := range strings.ToUpper(m[1]) {
		col = col*26 + int(ch-'A'+1)
	}
	row, _ := strconv.Atoi(m[2])
	return col - 1, row - 1, true
}

func parseRange(ref string) (c1, r1, c2, r2 int, ok bool) {
	parts := strings.Split(ref, ":")
	c1, r1, ok = parseRef(parts[0])
	if !ok {
		return
	}
	c2, r2 = c1, r1
	if len(parts) == 2 {
		c2, r2, ok = parseRef(parts[1])
	}
	if c2 < c1 {
		c1, c2 = c2, c1
	}
	if r2 < r1 {
		r1, r2 = r2, r1
	}
	return
}

// ---------- drawing ----------

type anchorPos struct {
	Col    int   `xml:"col"`
	ColOff int64 `xml:"colOff"`
	Row    int   `xml:"row"`
	RowOff int64 `xml:"rowOff"`
}

type shapeProps struct {
	Xfrm *struct {
		FlipH string `xml:"flipH,attr"`
		FlipV string `xml:"flipV,attr"`
	} `xml:"xfrm"`
	Geom *struct {
		Prst string `xml:"prst,attr"`
	} `xml:"prstGeom"`
	Ln *struct {
		W      int64     `xml:"w,attr"`
		NoFill *struct{} `xml:"noFill"`
		Solid  *struct {
			Srgb *struct {
				Val string `xml:"val,attr"`
			} `xml:"srgbClr"`
			Scheme *struct {
				Val string `xml:"val,attr"`
			} `xml:"schemeClr"`
		} `xml:"solidFill"`
		Dash *struct {
			Val string `xml:"val,attr"`
		} `xml:"prstDash"`
		Head *struct {
			Type string `xml:"type,attr"`
		} `xml:"headEnd"`
		Tail *struct {
			Type string `xml:"type,attr"`
		} `xml:"tailEnd"`
	} `xml:"ln"`
}

type shapeStyle struct {
	LnRef *struct {
		Idx    int `xml:"idx,attr"`
		Scheme *struct {
			Val string `xml:"val,attr"`
		} `xml:"schemeClr"`
		Srgb *struct {
			Val string `xml:"val,attr"`
		} `xml:"srgbClr"`
	} `xml:"lnRef"`
}

type connector struct {
	SpPr  shapeProps  `xml:"spPr"`
	Style *shapeStyle `xml:"style"`
}

type drawingXML struct {
	Anchors []struct {
		From anchorPos  `xml:"from"`
		To   anchorPos  `xml:"to"`
		Cxn  *connector `xml:"cxnSp"`
		Sp   *connector `xml:"sp"`
	} `xml:"twoCellAnchor"`
}

type line struct {
	From, To   anchorPos
	FlipH      bool
	FlipV      bool
	Color      string
	WidthPx    float64
	Dashed     bool
	ArrowStart bool
	ArrowEnd   bool
}

func (b *book) lines(part string, t theme) []line {
	var d drawingXML
	if err := b.unmarshal(part, &d); err != nil {
		return nil
	}
	var out []line
	for _, a := range d.Anchors {
		c := a.Cxn
		if c == nil && a.Sp != nil && a.Sp.SpPr.Geom != nil && strings.Contains(a.Sp.SpPr.Geom.Prst, "line") {
			c = a.Sp
		}
		if c == nil {
			continue
		}
		ln := line{From: a.From, To: a.To, Color: t.byName["accent1"], WidthPx: 1.5}
		if ln.Color == "" {
			ln.Color = "4472C4"
		}
		if c.Style != nil && c.Style.LnRef != nil {
			if c.Style.LnRef.Scheme != nil {
				if v := schemeColor(t, c.Style.LnRef.Scheme.Val); v != "" {
					ln.Color = v
				}
			} else if c.Style.LnRef.Srgb != nil {
				ln.Color = c.Style.LnRef.Srgb.Val
			}
			switch c.Style.LnRef.Idx {
			case 1:
				ln.WidthPx = 1
			case 3:
				ln.WidthPx = 2.5
			}
		}
		if x := c.SpPr.Xfrm; x != nil {
			ln.FlipH = x.FlipH == "1" || x.FlipH == "true"
			ln.FlipV = x.FlipV == "1" || x.FlipV == "true"
		}
		if l := c.SpPr.Ln; l != nil {
			if l.NoFill != nil {
				continue
			}
			if l.W > 0 {
				ln.WidthPx = math.Max(1, float64(l.W)/9525)
			}
			if l.Solid != nil {
				if l.Solid.Srgb != nil {
					ln.Color = l.Solid.Srgb.Val
				} else if l.Solid.Scheme != nil {
					if v := schemeColor(t, l.Solid.Scheme.Val); v != "" {
						ln.Color = v
					}
				}
			}
			ln.Dashed = l.Dash != nil && l.Dash.Val != "" && l.Dash.Val != "solid"
			ln.ArrowStart = l.Head != nil && l.Head.Type != "" && l.Head.Type != "none"
			ln.ArrowEnd = l.Tail != nil && l.Tail.Type != "" && l.Tail.Type != "none"
		}
		ln.Color = "#" + strings.TrimPrefix(strings.ToUpper(ln.Color), "#")
		out = append(out, ln)
	}
	return out
}

func schemeColor(t theme, name string) string {
	switch name {
	case "tx1":
		name = "dk1"
	case "bg1":
		name = "lt1"
	case "tx2":
		name = "dk2"
	case "bg2":
		name = "lt2"
	}
	return t.byName[name]
}
