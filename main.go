// orgchart2html converts an Excel org chart (boxes in cells, reporting lines drawn
// as connector shapes) into a single self-contained, navigable HTML page whose
// job-description links open in a new tab.
//
// Usage (drag an .xlsx onto the .exe, or):
//
//	orgchart2html [flags] chart.xlsx
package main

import (
	"archive/zip"
	"bufio"
	"flag"
	"fmt"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

var version = "dev"

const defaultBase = "https://jd.bhd-ny.com/"

func main() {
	sheetName := flag.String("sheet", "", "worksheet to convert (default: the first sheet)")
	out := flag.String("o", "", "output .html path (default: next to the .xlsx)")
	base := flag.String("base", defaultBase, "job description URL base; links become <base><CODE>.pdf for boxes ending in (CODE)")
	keep := flag.Bool("keep-links", false, "use the hyperlinks stored in the workbook instead of building them from -base")
	verify := flag.Bool("verify", true, "check each built link and leave out ones that do not exist (skipped if the server can't be reached)")
	noOpen := flag.Bool("no-open", false, "do not open the result in the browser")
	noPause := flag.Bool("no-pause", false, "do not wait for Enter before closing on errors")
	empCSV := flag.String("employees", "", "employee list .csv (adds an Employees view; matched on the Title Code column)")
	showVer := flag.Bool("version", false, "print version and exit")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "orgchart2html %s\n\nDrag an Excel org chart (and optionally the employee list .csv) onto this program, or run:\n  orgchart2html [flags] chart.xlsx [employees.csv]\n\nFlags:\n", version)
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVer {
		fmt.Println(version)
		return
	}

	in, csvPath := "", *empCSV
	for _, a := range flag.Args() {
		switch strings.ToLower(filepath.Ext(a)) {
		case ".csv", ".txt":
			csvPath = a
		default:
			in = a
		}
	}
	if in == "" {
		flag.Usage()
		fmt.Print("\nPath to the .xlsx file (or drag it here) and press Enter: ")
		rd := bufio.NewReader(os.Stdin)
		line, _ := rd.ReadString('\n')
		in = strings.Trim(strings.TrimSpace(line), `"'`)
		if in == "" {
			return
		}
		if csvPath == "" {
			fmt.Print("Employee list .csv (optional, press Enter to skip): ")
			line, _ = rd.ReadString('\n')
			csvPath = strings.Trim(strings.TrimSpace(line), `"'`)
		}
	}

	opts := options{Employees: csvPath, SheetName: *sheetName, Base: *base, KeepLinks: *keep, Verify: *verify}
	outPath, warnings, err := convert(in, *out, opts)
	for _, w := range warnings {
		fmt.Println("warning:", w)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		if !*noPause {
			fmt.Print("\nPress Enter to close...")
			bufio.NewReader(os.Stdin).ReadString('\n')
		}
		os.Exit(1)
	}
	fmt.Println("wrote", outPath)
	if !*noOpen {
		openInBrowser(outPath)
	}
}

type options struct {
	Employees string
	SheetName string
	Base      string
	KeepLinks bool
	Verify    bool
}

// ---------- model ----------

type box struct {
	X, Y, W, H float64
	Text       string
	Style      cellStyle
	Borders    [4]string
	Link       string
	Code       string
	IsPos      bool
	Tier       string
	Row, Col   int
	ID         string
}

type chart struct {
	Title       string
	Sheet       string
	Source      string
	Width       float64
	Height      float64
	Fills       []box // styled empty cells (bands, backgrounds)
	Boxes       []box // cells with text
	Lines       []renderedLine
	Built       string
	Version     string
	Warnings    []string
	Views       []view
	Unplaced    []employee
	ByCode      map[string][]employee
	EmpCount    int
	SecondCount int
}

type renderedLine struct {
	X1, Y1, X2, Y2 float64
	Color          string
	Width          float64
	Dashed         bool
	ArrowStart     bool
	ArrowEnd       bool
}

var codeRE = regexp.MustCompile(`\(\s*([A-Za-z]+\d+)\s*\)\s*$`)
var posRE = regexp.MustCompile(`\(\s*[A-Za-z]+\d*\s*\)\s*$`)
var tierRE = regexp.MustCompile(`(?i)^\s*tier\b`)

func colPx(w float64) float64 {
	if w <= 0 {
		return 0
	}
	const mdw = 7.0 // max digit width of the default 11pt font, in px
	return math.Floor(((256*w + math.Floor(128/mdw)) / 256) * mdw)
}

func convert(in, outPath string, opts options) (string, []string, error) {
	zr, err := zip.OpenReader(in)
	if err != nil {
		return "", nil, fmt.Errorf("cannot open %s as an .xlsx file: %w", in, err)
	}
	defer zr.Close()
	b := openBook(&zr.Reader)

	sheets, err := b.sheets()
	if err != nil || len(sheets) == 0 {
		return "", nil, fmt.Errorf("no worksheets found: %v", err)
	}
	ref := sheets[0]
	if opts.SheetName != "" {
		found := false
		for _, s := range sheets {
			if strings.EqualFold(s.Name, opts.SheetName) {
				ref, found = s, true
				break
			}
		}
		if !found {
			var names []string
			for _, s := range sheets {
				names = append(names, s.Name)
			}
			return "", nil, fmt.Errorf("sheet %q not found; sheets are: %s", opts.SheetName, strings.Join(names, ", "))
		}
	}

	var sx sheetXML
	if err := b.unmarshal(ref.Part, &sx); err != nil {
		return "", nil, fmt.Errorf("reading sheet %s: %w", ref.Name, err)
	}
	th := b.theme()
	styles := b.styles(th)
	sst := b.sharedStrings()
	srels := b.rels(ref.Part)

	// --- cells
	type cell struct {
		text  string
		style int
	}
	cells := map[[2]int]cell{}
	maxC, maxR := 0, 0
	rowHt := map[int]float64{}
	rowHidden := map[int]bool{}
	for _, r := range sx.Rows {
		if r.Ht > 0 {
			rowHt[r.R-1] = r.Ht
		}
		if r.Hidden == "1" || r.Hidden == "true" {
			rowHidden[r.R-1] = true
		}
		for _, c := range r.Cells {
			col, row, ok := parseRef(c.R)
			if !ok {
				continue
			}
			txt := ""
			switch c.T {
			case "s":
				var i int
				fmt.Sscan(c.V, &i)
				if i >= 0 && i < len(sst) {
					txt = sst[i]
				}
			case "inlineStr":
				if c.IS != nil {
					txt = c.IS.text()
				}
			case "b":
				if c.V == "1" {
					txt = "TRUE"
				} else {
					txt = "FALSE"
				}
			default:
				txt = c.V
			}
			cells[[2]int{col, row}] = cell{text: txt, style: c.S}
			maxC, maxR = max(maxC, col), max(maxR, row)
		}
	}

	// --- merges
	type merge struct{ c1, r1, c2, r2 int }
	mergeAt := map[[2]int]merge{}
	covered := map[[2]int]bool{}
	for _, m := range sx.Merges {
		c1, r1, c2, r2, ok := parseRange(m.Ref)
		if !ok {
			continue
		}
		mergeAt[[2]int{c1, r1}] = merge{c1, r1, c2, r2}
		for c := c1; c <= c2; c++ {
			for r := r1; r <= r2; r++ {
				if c != c1 || r != r1 {
					covered[[2]int{c, r}] = true
				}
			}
		}
		maxC, maxR = max(maxC, c2), max(maxR, r2)
	}

	// --- hyperlinks
	links := map[[2]int]string{}
	for _, h := range sx.Hyperlinks {
		c1, r1, c2, r2, ok := parseRange(h.Ref)
		if !ok {
			continue
		}
		target := ""
		if t, ok := srels[h.RID]; ok && t.External {
			target = t.Target
		}
		if target == "" {
			continue
		}
		for c := c1; c <= c2; c++ {
			for r := r1; r <= r2; r++ {
				links[[2]int{c, r}] = target
			}
		}
	}

	// --- lines
	var lns []line
	if sx.Drawing != nil {
		if t, ok := srels[sx.Drawing.RID]; ok && !t.External {
			lns = b.lines(t.Target, th)
		}
	}
	for _, l := range lns {
		maxC, maxR = max(maxC, l.To.Col), max(maxR, l.To.Row)
	}

	// --- grid geometry (px)
	defW := sx.Format.DefaultColWidth
	if defW == 0 {
		bw := sx.Format.BaseColWidth
		if bw == 0 {
			bw = 8
		}
		defW = bw + 0.7109375
	}
	colW := make([]float64, maxC+2)
	for i := range colW {
		colW[i] = colPx(defW)
	}
	for _, c := range sx.Cols {
		for i := c.Min - 1; i <= c.Max-1 && i < len(colW); i++ {
			if i < 0 {
				continue
			}
			if c.Hidden == "1" || c.Hidden == "true" {
				colW[i] = 0
			} else if c.Width > 0 {
				colW[i] = colPx(c.Width)
			}
		}
	}
	defH := sx.Format.DefaultRowHt
	if defH == 0 {
		defH = 15
	}
	rowH := make([]float64, maxR+2)
	for i := range rowH {
		h := defH
		if v, ok := rowHt[i]; ok {
			h = v
		}
		if rowHidden[i] {
			h = 0
		}
		rowH[i] = math.Round(h * 96 / 72)
	}
	colX := make([]float64, len(colW)+1)
	for i, w := range colW {
		colX[i+1] = colX[i] + w
	}
	rowY := make([]float64, len(rowH)+1)
	for i, h := range rowH {
		rowY[i+1] = rowY[i] + h
	}

	ch := &chart{
		Sheet:   ref.Name,
		Source:  filepath.Base(in),
		Width:   colX[len(colX)-1],
		Height:  rowY[len(rowY)-1],
		Built:   time.Now().Format("Jan 2, 2006 3:04 PM"),
		Version: version,
	}

	styleOf := func(c, r int) cellStyle {
		if v, ok := cells[[2]int{c, r}]; ok && v.style < len(styles) {
			return styles[v.style]
		}
		return cellStyle{FontSize: 11}
	}

	// tier labels by row
	type tierLabel struct {
		row  int
		text string
	}
	var tiers []tierLabel
	for k, v := range cells {
		if tierRE.MatchString(v.text) {
			tiers = append(tiers, tierLabel{k[1], oneLine(v.text)})
		}
	}
	sort.Slice(tiers, func(i, j int) bool { return tiers[i].row < tiers[j].row })
	tierFor := func(row int) string {
		t := ""
		for _, tl := range tiers {
			if tl.row <= row {
				t = tl.text
			}
		}
		return t
	}

	keys := make([][2]int, 0, len(cells))
	for k := range cells {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i][1] != keys[j][1] {
			return keys[i][1] < keys[j][1]
		}
		return keys[i][0] < keys[j][0]
	})

	titleSet := false
	n := 0
	for _, k := range keys {
		if covered[k] {
			continue
		}
		c, r := k[0], k[1]
		v := cells[k]
		st := styleOf(c, r)
		c2, r2 := c, r
		if m, ok := mergeAt[k]; ok {
			c2, r2 = m.c2, m.r2
		}
		x, y := colX[c], rowY[r]
		w, h := colX[c2+1]-x, rowY[r2+1]-y
		if w <= 0 || h <= 0 {
			continue
		}
		bx := box{X: x, Y: y, W: w, H: h, Style: st, Row: r, Col: c}
		bx.Borders = [4]string{
			styleOf(c, r).Borders[0],
			styleOf(c2, r).Borders[1],
			styleOf(c, r2).Borders[2],
			styleOf(c, r).Borders[3],
		}
		text := strings.TrimSpace(v.text)
		if text == "" {
			if st.Fill != "" || bx.Borders != [4]string{} {
				ch.Fills = append(ch.Fills, bx)
			}
			continue
		}
		bx.Text = text
		if m := codeRE.FindStringSubmatch(text); m != nil {
			bx.Code = strings.ToUpper(m[1])
		}
		bx.IsPos = bx.Code != "" || posRE.MatchString(text)
		if !opts.KeepLinks && opts.Base != "" && bx.Code != "" {
			bx.Link = strings.TrimRight(opts.Base, "/") + "/" + bx.Code + ".pdf"
		} else if l, ok := links[k]; ok {
			bx.Link = l
		}
		if !titleSet && bx.Code == "" && !tierRE.MatchString(text) && w > ch.Width/3 {
			ch.Title = oneLine(text)
			titleSet = true
		}
		bx.Tier = tierFor(r)
		n++
		bx.ID = fmt.Sprintf("b%d", n)
		ch.Boxes = append(ch.Boxes, bx)
	}
	if ch.Title == "" {
		ch.Title = strings.TrimSuffix(ch.Source, filepath.Ext(ch.Source))
	}

	for _, l := range lns {
		x1 := colX[min(l.From.Col, len(colX)-1)] + float64(l.From.ColOff)/9525
		y1 := rowY[min(l.From.Row, len(rowY)-1)] + float64(l.From.RowOff)/9525
		x2 := colX[min(l.To.Col, len(colX)-1)] + float64(l.To.ColOff)/9525
		y2 := rowY[min(l.To.Row, len(rowY)-1)] + float64(l.To.RowOff)/9525
		if l.FlipH {
			x1, x2 = x2, x1
		}
		if l.FlipV {
			y1, y2 = y2, y1
		}
		ch.Lines = append(ch.Lines, renderedLine{x1, y1, x2, y2, l.Color, l.WidthPx, l.Dashed, l.ArrowStart, l.ArrowEnd})
	}

	var warnings []string
	if !opts.KeepLinks && opts.Base != "" && opts.Verify {
		warnings = append(warnings, verifyLinks(ch.Boxes)...)
	}
	for _, b := range ch.Boxes {
		if b.Code == "" && strings.HasSuffix(strings.TrimSpace(b.Text), ")") && b.Link == "" {
			warnings = append(warnings, fmt.Sprintf("no link for %q (no job code with a number)", oneLine(b.Text)))
		}
	}
	ch.Views = []view{{Key: "chart", Label: "Positions", Width: ch.Width, Height: ch.Height, Fills: ch.Fills, Boxes: ch.Boxes, Lines: ch.Lines}}
	if opts.Employees != "" {
		emps, err := readEmployees(opts.Employees)
		if err != nil {
			return "", warnings, err
		}
		ev, unplaced, byCode := employeeView(ch, emps)
		ch.Views = append(ch.Views, ev)
		ch.Unplaced, ch.ByCode, ch.EmpCount = unplaced, byCode, len(emps)
		for _, e := range emps {
			if len(e.Extra) > 0 {
				ch.SecondCount++
			}
		}
		for _, e := range unplaced {
			which := "title code"
			if e.Rank > 1 {
				which = ordinal(e.Rank) + " title code"
			}
			warnings = append(warnings, fmt.Sprintf("employee %s has %s %q, which is not on the chart", e.Name(), which, e.Code))
		}
	}
	ch.Warnings = warnings

	if outPath == "" {
		outPath = strings.TrimSuffix(in, filepath.Ext(in)) + ".html"
	}
	f, err := os.Create(outPath)
	if err != nil {
		return "", warnings, err
	}
	defer f.Close()
	if err := renderHTML(f, ch); err != nil {
		return "", warnings, err
	}
	return outPath, warnings, nil
}

// verifyLinks HEAD-checks each built link. Links that answer 404 are removed.
// If the server can't be reached at all, links are kept and a warning is returned.
func verifyLinks(boxes []box) []string {
	client := &http.Client{Timeout: 4 * time.Second}
	type res struct {
		i      int
		status int
		err    error
	}
	// probe once so an unreachable server costs one timeout, not one per link
	for _, b := range boxes {
		if strings.HasPrefix(b.Link, "http") {
			resp, err := client.Head(b.Link)
			if err != nil {
				return []string{"could not reach the job description server to check links; all links were kept"}
			}
			resp.Body.Close()
			break
		}
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	results := make(chan res, len(boxes))
	for i, b := range boxes {
		if b.Link == "" || !strings.HasPrefix(b.Link, "http") {
			continue
		}
		wg.Add(1)
		go func(i int, url string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			resp, err := client.Head(url)
			if err != nil {
				results <- res{i, 0, err}
				return
			}
			resp.Body.Close()
			results <- res{i, resp.StatusCode, nil}
		}(i, b.Link)
	}
	wg.Wait()
	close(results)
	var all []res
	reached := false
	for r := range results {
		all = append(all, r)
		if r.err == nil {
			reached = true
		}
	}
	if len(all) == 0 {
		return nil
	}
	if !reached {
		return []string{"could not reach the job description server to check links; all links were kept"}
	}
	var w []string
	sort.Slice(all, func(a, b int) bool { return all[a].i < all[b].i })
	for _, r := range all {
		if r.err == nil && r.status == http.StatusNotFound {
			w = append(w, fmt.Sprintf("no PDF for %s (%s), link left out", boxes[r.i].Code, oneLine(boxes[r.i].Text)))
			boxes[r.i].Link = ""
		} else if r.err != nil {
			w = append(w, fmt.Sprintf("could not check %s: %v", boxes[r.i].Code, r.err))
		}
	}
	return w
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func openInBrowser(p string) {
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = p
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", abs)
	case "darwin":
		cmd = exec.Command("open", abs)
	default:
		cmd = exec.Command("xdg-open", abs)
	}
	_ = cmd.Start()
}
