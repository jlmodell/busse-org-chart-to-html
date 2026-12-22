# Busse org chart to HTML

`orgchart2html.exe` turns the Excel organizational chart into one self-contained HTML page. Job description links in the page open in a new tab.

The page redraws the sheet as it looks in Excel: boxes, tier bands, colors and the connector lines. It adds:

- a position list grouped by tier, with an **Open ↗** link for each job description
- search by title or job code (press `/`), which highlights matching boxes
- mouse wheel zooms in and out around the pointer, drag to pan; `+`, `-`, `0` (fit) and Home (starting view) work too
- clicking a position in the list jumps to its box

## Use

1. Download `orgchart2html.exe` from the [latest release](../../releases/latest).
2. Drag the org chart `.xlsx` onto `orgchart2html.exe` (add the employee list `.csv` to the drag for the Employees view).
3. The `.html` file is written next to the `.xlsx` and opens in your browser.

Windows SmartScreen may warn about an unsigned program the first time. Choose **More info → Run anyway**.

## Employees view

Drag the org chart `.xlsx` and the employee list `.csv` onto the .exe together, or use `-employees list.csv`. The page then gets a **Positions | Employees** switch.

- Employees are matched to positions by the **Title Code** column (column D if there is no such header).
- Further title code columns (`Title Code 2`, `Title Code 3`, … each followed by its title) put the person under those positions too, after the people who hold it as their main role, in *italics* marked **2nd**, **3rd** and so on. `N/A`, blanks and repeated codes are ignored. Hovering a name shows all of the person's roles.
- In the Employees view each position box has its people stacked under it, sorted by last name, in 175 px boxes that carry the tier's color, and every position box is at least 175 px wide. Everything below moves down to make room; where neighbouring columns are too close for 175 px stacks, the columns are spread apart. Reporting lines and tier bands stretch to match. The Positions view keeps the exact Excel layout.
- A position with nobody listed shows a dashed **Vacant** box.
- Employees whose code is not on the chart are listed under **Not on the chart** in the side list and reported in the console.
- Search finds employees by name in both views.

Without a .csv the page has only the chart, as before. The .csv is read as UTF-8 or Windows-1252, as Excel saves it.

## Links

Boxes whose text ends in a job code, such as `(QA16)`, link to `<base><CODE>.pdf`. The default base is `https://jd.bhd-ny.com/`, the Web Station site that serves the `CODE.pdf` copies of the controlled job descriptions.

When the server can be reached, each link is checked first. Positions without a PDF get no link, are marked "no JD" in the list, and are reported in the console. Off the network the check is skipped and every link is kept.

## Command line

```
orgchart2html [flags] chart.xlsx

  -sheet NAME     worksheet to convert (default: the first sheet)
  -o PATH         output file (default: chart.html next to the .xlsx)
  -base URL       job description URL base (default https://jd.bhd-ny.com/)
  -employees CSV  employee list; adds an Employees view (also: drag both files onto the .exe)
  -keep-links     use the hyperlinks stored in the workbook instead of -base
  -verify=false   don't check links against the server
  -no-open        don't open the result in the browser
  -no-pause       don't wait for Enter after an error
  -version        print the version
```

Example, office-network-only links by IP:

```
orgchart2html -base http://128.1.1.64:8090/ "Busse_Organizational_Chart_2027.xlsx" "Busse_Employee_List.csv"
```

## Layout rules the tool relies on

- Each position is one cell (or merged range) whose text ends in `(CODE)`.
- Rows whose label starts with `Tier` name the groups in the position list.
- Reporting lines are straight connector shapes drawn on the sheet.
- The page title is the first wide text cell without a job code, i.e. the merged title row.

## Releases

Push a tag such as `v1.0.1`, or run the **release** workflow by hand with a tag name. GitHub Actions builds the Windows executable and attaches it to the release.

```
git tag v1.0.1 && git push origin v1.0.1
```
