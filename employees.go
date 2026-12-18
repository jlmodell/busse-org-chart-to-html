package main

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"os"
	"sort"
	"strings"
	"unicode/utf8"
)

type employee struct {
	ID, First, Last, Code, Title, Dept string
	// a second position the person also holds ("title code 2"); for an entry
	// placed under that second position, Code/Title and Code2/Title2 are swapped
	Code2, Title2 string
	Secondary     bool
}

func (e employee) Label() string {
	if e.Secondary {
		return e.Name() + " (2nd)"
	}
	return e.Name()
}

func validCode(c string) bool {
	c = strings.ToUpper(strings.TrimSpace(c))
	return c != "" && c != "N/A" && c != "NA" && c != "NONE" && c != "-"
}

func (e employee) Name() string {
	return strings.TrimSpace(oneLine(e.First) + " " + oneLine(e.Last))
}

// cp1252 bytes 0x80-0x9F; the rest of the high range matches Latin-1.
var cp1252 = [32]rune{
	'€', '\u0081', '‚', 'ƒ', '„', '…', '†', '‡', 'ˆ', '‰', 'Š', '‹', 'Œ', '\u008d', 'Ž', '\u008f',
	'\u0090', '‘', '’', '“', '”', '•', '–', '—', '˜', '™', 'š', '›', 'œ', '\u009d', 'ž', 'Ÿ',
}

func toUTF8(b []byte) string {
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	if utf8.Valid(b) {
		return string(b)
	}
	var sb strings.Builder
	for _, c := range b {
		switch {
		case c < 0x80:
			sb.WriteByte(c)
		case c < 0xA0:
			sb.WriteRune(cp1252[c-0x80])
		default:
			sb.WriteRune(rune(c))
		}
	}
	return sb.String()
}

// readEmployees reads the employee list. Columns are found by header name;
// the title code falls back to column D.
func readEmployees(path string) ([]employee, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	r := csv.NewReader(strings.NewReader(toUTF8(raw)))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	r.TrimLeadingSpace = true
	rows, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	if len(rows) < 2 {
		return nil, fmt.Errorf("%s has no employee rows", path)
	}
	col := map[string]int{"id": -1, "last": -1, "first": -1, "code": -1, "code2": -1, "title": -1, "title2": -1, "dept": -1}
	set := func(k, k2 string, i int) {
		if col[k] < 0 {
			col[k] = i
		} else if k2 != "" && col[k2] < 0 {
			col[k2] = i
		}
	}
	for i, h := range rows[0] {
		h = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(h, "_", " ")))
		switch {
		case strings.Contains(h, "code"):
			set("code", "code2", i)
		case strings.Contains(h, "title"):
			set("title", "title2", i)
		case h == "id" || strings.HasPrefix(h, "id") || strings.HasSuffix(h, " id") || strings.Contains(h, "id#"):
			set("id", "", i)
		case strings.Contains(h, "last"):
			set("last", "", i)
		case strings.Contains(h, "first"):
			set("first", "", i)
		case strings.HasPrefix(h, "dep"):
			set("dept", "", i)
		}
	}
	if col["code"] < 0 {
		col["code"] = 3 // column D
	}
	get := func(row []string, k string) string {
		i := col[k]
		if i < 0 || i >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[i])
	}
	var out []employee
	for _, row := range rows[1:] {
		e := employee{
			ID: get(row, "id"), First: get(row, "first"), Last: get(row, "last"),
			Code:  strings.ToUpper(strings.ReplaceAll(get(row, "code"), " ", "")),
			Title: oneLine(get(row, "title")), Dept: get(row, "dept"),
		}
		if c2 := strings.ToUpper(strings.ReplaceAll(get(row, "code2"), " ", "")); validCode(c2) && c2 != e.Code {
			e.Code2 = c2
			if t2 := oneLine(get(row, "title2")); validCode(t2) {
				e.Title2 = t2
			}
		}
		if e.Name() == "" {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}

// ---------- employee view geometry ----------

const (
	empH   = 20.0
	empGap = 3.0
	empTop = 10.0  // space between a position box and its first employee
	empPad = 14.0  // space after the last employee, before whatever is below
	empW   = 175.0 // width of every employee box
)

type empBox struct {
	X, Y, W, H float64
	Name       string
	Tip        string
	Accent     string
	Vacant     bool
	Second     bool
	ID         string
	Q          string
}

type view struct {
	Key, Label string
	Width      float64
	Height     float64
	Fills      []box
	Boxes      []box
	Lines      []renderedLine
	Emps       []empBox
	EmpWidth   float64
}

// employeeView builds a copy of the chart with each position's employees
// stacked under its box. Space is inserted under each row of boxes and
// everything below (boxes, bands, lines) moves down to make room.
func employeeView(ch *chart, emps []employee) (view, []employee, map[string][]employee) {
	byCode := map[string][]employee{}
	for _, e := range emps {
		byCode[e.Code] = append(byCode[e.Code], e)
		if e.Code2 != "" {
			s := e
			s.Secondary = true
			s.Code, s.Title, s.Code2, s.Title2 = e.Code2, e.Title2, e.Code, e.Title
			byCode[s.Code] = append(byCode[s.Code], s)
		}
	}
	for _, list := range byCode {
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].Secondary != list[j].Secondary {
				return !list[i].Secondary // people holding it as their main role first
			}
			if list[i].Last != list[j].Last {
				return strings.ToLower(list[i].Last) < strings.ToLower(list[j].Last)
			}
			return strings.ToLower(list[i].First) < strings.ToLower(list[j].First)
		})
	}

	// employees go under the first box with their code
	owner := map[string]int{}
	for i, b := range ch.Boxes {
		if b.Code != "" {
			if _, ok := owner[b.Code]; !ok {
				owner[b.Code] = i
			}
		}
	}
	var unplaced []employee
	for code, list := range byCode {
		if _, ok := owner[code]; !ok {
			unplaced = append(unplaced, list...)
		}
	}
	sort.Slice(unplaced, func(i, j int) bool {
		if unplaced[i].Code != unplaced[j].Code {
			return unplaced[i].Code < unplaced[j].Code
		}
		return unplaced[i].Last < unplaced[j].Last
	})

	// how much room each row of boxes needs (keyed by the boxes' bottom edge)
	count := func(i int) int {
		b := ch.Boxes[i]
		if b.Code == "" || owner[b.Code] != i {
			if b.IsPos && b.Code == "" {
				return 1 // "vacant" marker for a position with no usable code
			}
			return 0
		}
		return max(1, len(byCode[b.Code])) // 1 = vacant marker
	}
	extra := map[float64]float64{}
	for i, b := range ch.Boxes {
		if n := count(i); n > 0 {
			bottom := round1(b.Y + b.H)
			need := empTop + float64(n)*(empH+empGap) + empPad
			extra[bottom] = max(extra[bottom], need)
		}
	}
	var cuts []float64
	for c := range extra {
		cuts = append(cuts, c)
	}
	sort.Float64s(cuts)
	// shift(y, incl): room inserted above y. With incl, space inserted exactly at y
	// counts too, so a box starting right under another box moves down whole.
	shiftAt := func(y float64, incl bool) float64 {
		s := 0.0
		for _, c := range cuts {
			if c < y-0.01 || (incl && c < y+0.01) {
				s += extra[c]
			}
		}
		return s
	}
	shift := func(y float64) float64 { return shiftAt(y, false) }
	moveRect := func(b box) box {
		top, bottom := b.Y+shiftAt(b.Y, true), b.Y+b.H+shiftAt(b.Y+b.H, false)
		b.Y, b.H = top, bottom-top
		return b
	}

	v := view{Key: "emp", Label: "Employees", Width: ch.Width}
	for _, f := range ch.Fills {
		v.Fills = append(v.Fills, moveRect(f))
	}
	for _, l := range ch.Lines {
		// the upper end stays on the box it leaves (lines run behind the employee
		// boxes); the lower end moves with the box it reaches
		if l.Y1 <= l.Y2 {
			l.Y1, l.Y2 = l.Y1+shift(l.Y1), l.Y2+shiftAt(l.Y2, true)
		} else {
			l.Y1, l.Y2 = l.Y1+shiftAt(l.Y1, true), l.Y2+shift(l.Y2)
		}
		v.Lines = append(v.Lines, l)
	}
	moved := make([]box, len(ch.Boxes))
	for i, b := range ch.Boxes {
		moved[i] = moveRect(b)
	}
	// Every employee box is empW wide, centred under its position. Where that
	// would make neighbouring stacks (or a stack and a box) collide, the
	// Employees view is widened: space is inserted between the two columns and
	// everything to the right moves over, like the rows above.
	type stack struct {
		i           int
		top, bottom float64
	}
	var stacks []stack
	for i := range ch.Boxes {
		if c := count(i); c > 0 {
			top := moved[i].Y + moved[i].H
			stacks = append(stacks, stack{i, top, top + empTop + float64(c)*(empH+empGap)})
		}
	}
	// Everything that needs horizontal room: every box (position boxes at
	// least empW wide) and every employee stack (empW wide).
	type elem struct{ cx, hw, top, bottom, left, right float64 } // left/right: the underlying box's original edges
	var elems []elem
	for _, o := range moved {
		w := o.W
		if o.IsPos {
			w = max(w, empW)
		}
		elems = append(elems, elem{o.X + o.W/2, w / 2, o.Y, o.Y + o.H, o.X, o.X + o.W})
	}
	for _, st := range stacks {
		o := moved[st.i]
		elems = append(elems, elem{o.X + o.W/2, empW / 2, st.top, st.bottom, o.X, o.X + o.W})
	}
	type need struct{ a, b, cut, dist float64 } // x b must end up >= dist right of x a; space goes in at cut
	var needs []need
	for _, ea := range elems {
		for _, eb := range elems {
			if eb.top >= ea.bottom || eb.bottom <= ea.top || eb.left < ea.right-0.5 {
				continue // not side by side, or eb is not to the right of ea
			}
			needs = append(needs, need{ea.cx, eb.cx, (ea.right + eb.left) / 2, ea.hw + eb.hw + 6})
		}
	}
	hextra := map[float64]float64{}
	hshift := func(x float64, incl bool) float64 {
		s := 0.0
		for c, e := range hextra {
			if c < x-0.01 || (incl && c < x+0.01) {
				s += e
			}
		}
		return s
	}
	sort.Slice(needs, func(i, j int) bool { return needs[i].a < needs[j].a })
	for _, nd := range needs {
		have := (nd.b + hshift(nd.b, true)) - (nd.a + hshift(nd.a, false))
		if have < nd.dist {
			hextra[round1(nd.cut)] += nd.dist - have
		}
	}
	hRect := func(r box) box {
		l, rt := r.X+hshift(r.X, true), r.X+r.W+hshift(r.X+r.W, false)
		r.X, r.W = l, rt-l
		return r
	}
	// background cells stretch across inserted space instead of leaving a gap
	for k, r := range v.Fills {
		l, rt := r.X+hshift(r.X, false), r.X+r.W+hshift(r.X+r.W, true)
		r.X, r.W = l, rt-l
		v.Fills[k] = r
	}
	for k, l := range v.Lines {
		if l.X1 <= l.X2 {
			l.X1, l.X2 = l.X1+hshift(l.X1, false), l.X2+hshift(l.X2, true)
		} else {
			l.X1, l.X2 = l.X1+hshift(l.X1, true), l.X2+hshift(l.X2, false)
		}
		v.Lines[k] = l
	}
	for k := range moved {
		r := hRect(moved[k])
		if r.IsPos && r.W < empW { // position boxes are at least empW wide
			r.X -= (empW - r.W) / 2
			r.W = empW
		}
		moved[k] = r
	}
	v.Width = ch.Width + hshift(ch.Width+1, true)
	n := 0
	for i, b := range ch.Boxes {
		nb := moved[i]
		nb.ID = "e" + b.ID
		v.Boxes = append(v.Boxes, nb)
		cnt := count(i)
		if cnt == 0 {
			continue
		}
		w := empW
		x := nb.X + (nb.W-w)/2
		y := nb.Y + nb.H + empTop
		accent := b.Style.Fill
		list := byCode[b.Code]
		if b.Code == "" || owner[b.Code] != i {
			list = nil
		}
		if len(list) == 0 {
			n++
			v.Emps = append(v.Emps, empBox{X: x, Y: y, W: w, H: empH, Name: "Vacant", Tip: "No employee listed for " + oneLine(b.Text), Accent: accent, Vacant: true, ID: fmt.Sprintf("m%d", n)})
			continue
		}
		for _, e := range list {
			n++
			tip := e.Name() + " — " + e.Code
			if e.Title != "" {
				tip += " " + e.Title
			}
			if e.Code2 != "" {
				if e.Secondary {
					tip += " (second role; main role " + e.Code2
				} else {
					tip += " (also " + e.Code2
				}
				if e.Title2 != "" {
					tip += " " + e.Title2
				}
				tip += ")"
			}
			if e.Dept != "" {
				tip += " · Dept " + e.Dept
			}
			v.Emps = append(v.Emps, empBox{X: x, Y: y, W: w, H: empH, Name: e.Name(), Tip: tip, Accent: accent, Second: e.Secondary, ID: fmt.Sprintf("m%d", n), Q: strings.ToLower(e.Name() + " " + e.Code)})
			y += empH + empGap
		}
	}
	v.Height = ch.Height + shift(ch.Height+1)
	v.EmpWidth = empW
	return v, unplaced, byCode
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

func round1(f float64) float64 { return float64(int(f*10+0.5)) / 10 }
