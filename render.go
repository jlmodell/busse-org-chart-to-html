package main

import (
	_ "embed"
	"fmt"
	"html/template"
	"io"
	"strings"
)

//go:embed template.html
var pageTemplate string

type listItem struct {
	box
	People []employee
	Q      string
}

type tierGroup struct {
	Name  string
	Items []listItem
}

func renderHTML(w io.Writer, ch *chart) error {
	funcs := template.FuncMap{
		"boxCSS":  boxCSS,
		"fillCSS": fillCSS,
		"oneLine": oneLine,
		"px":      func(f float64) string { return fmt.Sprintf("%.1f", f) },
		"lower":   strings.ToLower,
		"empCSS": func(e empBox) template.CSS {
			s := fmt.Sprintf("left:%.1fpx;top:%.1fpx;width:%.1fpx;height:%.1fpx;", e.X, e.Y, e.W, e.H)
			if e.Accent != "" {
				s += "border-left-color:" + e.Accent + ";"
			}
			return template.CSS(s)
		},
		"title": func(v any) string {
			var b box
			switch x := v.(type) {
			case box:
				b = x
			case listItem:
				b = x.box
			}
			t := b.Text
			if b.IsPos {
				t = posRE.ReplaceAllString(t, "")
			}
			return oneLine(t)
		},
	}
	t, err := template.New("page").Funcs(funcs).Parse(pageTemplate)
	if err != nil {
		return err
	}

	// sidebar groups: positions (boxes with a job code or link), grouped by tier, in reading order
	var groups []tierGroup
	idx := map[string]int{}
	for _, b := range ch.Boxes {
		if !b.IsPos && b.Link == "" {
			continue
		}
		name := b.Tier
		if name == "" {
			name = "Positions"
		}
		i, ok := idx[name]
		if !ok {
			i = len(groups)
			idx[name] = i
			groups = append(groups, tierGroup{Name: name})
		}
		it := listItem{box: b, Q: strings.ToLower(oneLine(b.Text))}
		if b.Code != "" && ch.ByCode != nil {
			it.People = ch.ByCode[b.Code]
			for _, e := range it.People {
				it.Q += " " + strings.ToLower(e.Name())
			}
		}
		groups[i].Items = append(groups[i].Items, it)
	}
	linked := 0
	for _, b := range ch.Boxes {
		if b.Link != "" {
			linked++
		}
	}

	return t.Execute(w, map[string]any{
		"C":      ch,
		"Groups": groups,
		"HasEmp": len(ch.Views) > 1,
		"Linked": linked,
	})
}

func align(h, v string) (string, string, string) {
	jc, ai, ta := "flex-start", "flex-end", "left" // Excel default: bottom-left
	switch h {
	case "center", "centerContinuous", "distributed", "justify":
		jc, ta = "center", "center"
	case "right":
		jc, ta = "flex-end", "right"
	}
	switch v {
	case "top":
		ai = "flex-start"
	case "center", "distributed", "justify":
		ai = "center"
	}
	return jc, ai, ta
}

func borderDecl(b [4]string) string {
	var sb strings.Builder
	names := []string{"top", "right", "bottom", "left"}
	for i, v := range b {
		if v != "" {
			fmt.Fprintf(&sb, "border-%s:%s;", names[i], v)
		}
	}
	return sb.String()
}

func geom(b box) string {
	return fmt.Sprintf("left:%.1fpx;top:%.1fpx;width:%.1fpx;height:%.1fpx;", b.X, b.Y, b.W, b.H)
}

func fillCSS(b box) template.CSS {
	s := geom(b) + borderDecl(b.Borders)
	if b.Style.Fill != "" {
		s += "background:" + b.Style.Fill + ";"
	}
	return template.CSS(s)
}

func boxCSS(b box) template.CSS {
	st := b.Style
	jc, ai, ta := align(st.HAlign, st.VAlign)
	s := geom(b) + borderDecl(b.Borders)
	if st.Fill != "" {
		s += "background:" + st.Fill + ";"
	}
	s += fmt.Sprintf("justify-content:%s;align-items:%s;text-align:%s;font-size:%.1fpx;", jc, ai, ta, st.FontSize*96/72)
	if st.Bold {
		s += "font-weight:700;"
	}
	if st.Italic {
		s += "font-style:italic;"
	}
	if st.FontColor != "" {
		s += "color:" + st.FontColor + ";"
	}
	if !st.Wrap {
		s += "white-space:pre;overflow:visible;"
	}
	return template.CSS(s)
}
