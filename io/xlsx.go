package io

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"maps"
	"math"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/meta"
	"github.com/caerbannogwhite/enchanter/series"

	"github.com/tealeg/xlsx"
)

// XlsxReader reads a sheet of an XLSX file. The types of the columns are found as
// described for CsvReader.
//
// The reader returns the values of the cells, not what a spreadsheet shows: 12.345 in
// a cell with the format 0.00 is 12.345. A date is a number in the file, and only the
// format of the cell says that it is a date. It is read as a time, exact to the
// millisecond. A time of day without a date and a number of hours, such as 36:30 in a
// cell with the format [h]:mm, are read as text: 36:30:00. Some programs write a date as a
// text such as 2020-01-31T10:20:30. It is read as a time, also with the format [h]:mm.
//
// The name of a column follows the format of its cell, such as 50% or Jan-20. It can differ from
// what a spreadsheet shows:
//   - The names of months and days are in English.
//   - A date in the short form of the computer is 01-31-20.
//   - A date with a format that is not known is 2020-01-31.
//   - The time 9:00 is 09:00, and seconds are not rounded.
//   - The number 1,234 is 1234.
//
// The table ends at the last row and at the last column that have a name or a value. A
// column with values and without a name in the header has an empty name.
type XlsxReader struct {
	path             string
	sheet            string
	header           int
	rows             int
	guessDataTypeLen int
	nullValues       bool
	schema           *meta.Schema
	ctx              *enchanter.Context
}

func NewXlsxReader(ctx *enchanter.Context) *XlsxReader {
	return &XlsxReader{
		path:             "",
		sheet:            "",
		header:           0,
		rows:             -1,
		guessDataTypeLen: enchanter.XLSX_READER_DEFAULT_GUESS_DATA_TYPE_LEN,
		nullValues:       false,
		schema:           nil,
		ctx:              ctx,
	}
}

func (r *XlsxReader) SetPath(path string) *XlsxReader {
	r.path = path
	return r
}

func (r *XlsxReader) SetSheet(sheet string) *XlsxReader {
	r.sheet = sheet
	return r
}

// SetHeader sets the row with the names of the columns. The first row is 0, which is
// the default. The rows above the header are not read.
func (r *XlsxReader) SetHeader(header int) *XlsxReader {
	r.header = header
	return r
}

func (r *XlsxReader) SetRows(rows int) *XlsxReader {
	r.rows = rows
	return r
}

// SetGuessDataTypeLen sets how many rows decide the types when there is no schema.
// The rules are those of CsvReader.
func (r *XlsxReader) SetGuessDataTypeLen(guessDataTypeLen int) *XlsxReader {
	r.guessDataTypeLen = guessDataTypeLen
	return r
}

// SetNullValues sets if bools, numbers and times can be null. The rules are those of
// CsvReader.
func (r *XlsxReader) SetNullValues(nullValues bool) *XlsxReader {
	r.nullValues = nullValues
	return r
}

// SetSchema sets the type of every column.
func (r *XlsxReader) SetSchema(schema *meta.Schema) *XlsxReader {
	r.schema = schema
	return r
}

func (r *XlsxReader) Read() *IoData {
	if r.ctx == nil {
		return &IoData{Error: fmt.Errorf("XlsxReader: no context specified")}
	}

	names, series, err := readXlsx(r.path, r.sheet, r.header, r.rows, r.nullValues, r.guessDataTypeLen, r.schema, r.ctx)

	if err != nil {
		return &IoData{Error: err}
	}

	iod := IoData{
		FileMeta: FileMeta{
			FileName: r.path,
			FilePath: r.path,
		},
		ctx: r.ctx,
	}

	for i, name := range names {
		iod.AddSeries(series[i], SeriesMeta{Name: name})
	}

	return &iod
}

// An xlsxTable has the values of a sheet from the header on. It gives the rows below the header
// to readRowData.
type xlsxTable struct {
	values  map[int][]string // by the index of the row
	columns int
	lastRow int // the index of the last row with a value
	row     int // the index of the next row
	allRows int // the number of rows in the sheet, up to the last one with a value
}

func (t *xlsxTable) Read() ([]string, error) {
	if t.row > t.lastRow {
		return nil, io.EOF
	}
	values := make([]string, t.columns)
	copy(values, t.values[t.row])
	t.row++
	return values, nil
}

// position gives the name that the cell has in a spreadsheet, such as B7.
func (t *xlsxTable) position(cell int) string {
	return "cell " + xlsx.GetCellIDStringFromCoords(cell, t.row-1)
}

// A numberKind says what the number in a cell stands for. This depends on the number
// format of the cell.
type numberKind int

const (
	plainNumber numberKind = iota
	dateNumber             // days since 1900 or 1904
	clockNumber            // a time of day as a part of a day, or a date of which only the time is shown
	hoursNumber            // days that are shown in hours, minutes or seconds
)

// What a number format shows as it is, and what is between brackets: a color, a condition or a
// language, but also hours.
const formatLiteral = `"[^"]*"?|[\\_*].?|\[[^\]]*\]?`

var (
	formatLiterals = regexp.MustCompile(formatLiteral)
	formatHours    = regexp.MustCompile(`^\[(h+|m+|s+)\]$`)
)

// kindOfNumber returns what a number with this format stands for.
func kindOfNumber(format string) numberKind {
	hours := false
	format = formatLiterals.ReplaceAllStringFunc(strings.ToLower(format), func(literal string) string {
		hours = hours || formatHours.MatchString(literal)
		return ""
	})
	// The formats for negative numbers, zero and text can follow.
	format, _, _ = strings.Cut(format, ";")

	switch {
	case strings.ContainsAny(format, "yd"):
		return dateNumber
	case hours:
		return hoursNumber
	case strings.ContainsAny(format, "hs"):
		return clockNumber
	case strings.Contains(format, "m"): // a month, because there are no hours or seconds
		return dateNumber
	}
	return plainNumber
}

var (
	xlsxFormatParts = regexp.MustCompile(`(?is)y+|m+|d+|h+|s+|\.0+|am/pm|` + formatLiteral + `|.`)

	// What the letters of a time format are in a layout of the package time.
	xlsxLayouts = map[string]string{
		"yyyy": "2006", "yy": "06", "mmmm": "January", "mmm": "Jan", "mm": "01", "m": "1",
		"dddd": "Monday", "ddd": "Mon", "dd": "02", "d": "2", "hh": "15", "h": "15", "ss": "05", "s": "5", "am/pm": "PM",
	}

	// The milliseconds of what [h], [m] and [s] count.
	xlsxUnits = map[byte]int64{'h': 3600_000, 'm': 60_000, 's': 1000}
)

// timeName returns a time in a number format. A format such as [h]:mm shows the milliseconds
// since the first day as hours, and the name is empty when they are negative. It is also empty
// when the format has letters that are not in xlsxLayouts, such as the year of an emperor.
func timeName(t time.Time, ms int64, format string) string {
	parts := xlsxFormatParts.FindAllString(format, -1)
	if end := slices.Index(parts, ";"); end >= 0 {
		parts = parts[:end] // the formats for negative numbers, zero and text follow
	}
	// closest returns the letter for a date or a time before a part, with the step -1, or after it.
	closest := func(i, step int) byte {
		for i += step; i >= 0 && i < len(parts); i += step {
			if letters := strings.ToLower(parts[i]); xlsxLayouts[letters] != "" {
				return letters[0]
			} else if formatHours.MatchString(letters) {
				return letters[1]
			}
		}
		return 0
	}
	has12Hours := slices.ContainsFunc(parts, func(part string) bool { return strings.EqualFold(part, "am/pm") })

	var name strings.Builder
	for i, part := range parts {
		letters := strings.ToLower(part)
		layout := xlsxLayouts[letters]
		switch {
		case letters == "hh" && has12Hours:
			layout = "03"
		case letters == "h" && has12Hours:
			layout = "3"
		case (letters == "mm" || letters == "m") && (closest(i, -1) == 'h' || closest(i, 1) == 's'):
			layout = strings.Replace(layout, "1", "4", 1) // a minute, not a month
		case strings.HasPrefix(part, ".0"):
			layout = part // a part of a second
		}

		switch {
		case layout != "":
			name.WriteString(t.Format(layout))
		case part[0] == '"':
			name.WriteString(strings.Trim(part, `"`))
		case part[0] == '\\':
			name.WriteString(part[1:])
		case strings.Contains(" -/:.,+()!^&'~{}<>=$\n", part):
			name.WriteString(part)
		case formatHours.MatchString(letters) && ms >= 0:
			digits := len(letters) - len("[]")
			if letters == "[h]" {
				digits = 2 // as for h
			}
			fmt.Fprintf(&name, "%0*d", digits, ms/xlsxUnits[letters[1]])
		case !strings.Contains("_*[", part[:1]) || formatHours.MatchString(letters):
			return ""
		}
	}
	return name.String()
}

const msPerDay = 24 * 60 * 60 * 1000

// timeAt returns the time that a spreadsheet shows for the milliseconds since the first day.
func (w *xlsxWorkbook) timeAt(ms int64) time.Time {
	t := time.UnixMilli(w.firstDay.UnixMilli() + ms).UTC()
	if w.firstDay.Year() == 1899 && ms >= msPerDay && ms < 60*msPerDay {
		t = t.AddDate(0, 0, 1) // a spreadsheet counts a February 29 in 1900, which did not exist
	}
	return t
}

// numberToTime returns the date or the time that a number stands for. It returns an empty text
// for a number that is no date.
func (w *xlsxWorkbook) numberToTime(number string, format xlsxFormat, isName bool) string {
	days, err := strconv.ParseFloat(number, 64)
	if err != nil || math.IsNaN(days) || math.Abs(days) > 1e7 {
		return ""
	}
	ms := int64(math.Round(days * msPerDay))
	return timeText(w.timeAt(ms), ms, format, isName)
}

// isoToTime returns the date or the time that a text in the form of ISO 8601 stands for, such as
// 2020-01-31T10:20:30Z.
func (w *xlsxWorkbook) isoToTime(text string, format xlsxFormat, isName bool) string {
	value := strings.TrimSuffix(text, "Z")
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.Parse(layout, value); err == nil {
			ms := t.UnixMilli() - w.firstDay.UnixMilli()
			if format.kind != clockNumber || ms < 0 {
				// This is no time of day. The hours for a format such as [h]:mm are not known:
				// 1900-01-01T12:30 is 36:30 in some files. In others it is 60:30, because their
				// programs do not count a February 29 in 1900.
				format.kind, ms = dateNumber, -1
			}
			return timeText(t, ms, format, isName)
		}
	}
	if hours, err := isoHours(value); err == nil {
		format.kind = hoursNumber
		return timeText(w.timeAt(hours.Milliseconds()), hours.Milliseconds(), format, isName)
	}
	return text
}

// isoHours returns the duration in a text such as 10:20:30 or PT36H30M0S.
func isoHours(text string) (time.Duration, error) {
	if duration, ok := strings.CutPrefix(text, "PT"); ok {
		return time.ParseDuration(strings.ToLower(duration))
	}
	t, err := time.Parse("15:04:05", text)
	return t.Sub(t.Truncate(24 * time.Hour)), err
}

// timeText returns a time as text. Some formats show the milliseconds since the first day as
// hours. The text is empty for a year that a spreadsheet does not have.
func timeText(t time.Time, ms int64, format xlsxFormat, isName bool) string {
	name, isDate := "", t.Year() >= 0 && t.Year() <= 9999
	if isName && isDate {
		name = timeName(t, ms, format.code)
	}
	switch {
	case name != "":
		return name
	case format.kind == hoursNumber || format.kind == clockNumber && ms < msPerDay:
		sign := ""
		if ms < 0 {
			sign, ms = "-", -ms
		}
		text := fmt.Sprintf("%s%02d:%02d:%02d.%03d", sign, ms/3600_000, ms/60_000%60, ms/1000%60, ms%1000)
		return strings.TrimRight(strings.TrimRight(text, "0"), ".")
	case !isDate:
		return ""
	case t.Equal(t.Truncate(24 * time.Hour)):
		return t.Format("2006-01-02")
	}
	return t.Format("2006-01-02 15:04:05.999999999")
}

// An xlsxWorkbook reads the parts of an XLSX file, which is a ZIP archive with XML files.
//
// The library of the writer can read files as well. But it drops the cells that are outside of
// the size that the file gives for a sheet. The size is optional, and some programs write a
// wrong one.
type xlsxWorkbook struct {
	parts    map[string]*zip.File // by the name in lower case
	sheets   map[string]string    // the part of each sheet
	firstDay time.Time            // the date with the number 0
	texts    []string             // a cell can have the index of its text
	formats  []xlsxFormat         // and the index of its number format
}

type xlsxFormat struct {
	code string
	kind numberKind
}

// text returns a text. For the name of a column, the format can add something, as @" (kg)" does.
func (f xlsxFormat) text(text string, isName bool) string {
	if !isName || text == "" || !strings.Contains(f.code, "@") {
		return text
	}
	cell := xlsx.Cell{NumFmt: f.code}
	cell.SetString(text)
	return cell.String()
}

// xlsxFormats has the number formats that a file does not need to define.
var xlsxFormats = map[int]string{
	1: "0", 2: "0.00", 3: "#,##0", 4: "#,##0.00", 9: "0%", 10: "0.00%", 11: "0.00e+00", 12: "# ?/?", 13: "# ??/??",
	14: "mm-dd-yy", 15: "d-mmm-yy", 16: "d-mmm", 17: "mmm-yy", 22: "m/d/yy h:mm",
	18: "h:mm AM/PM", 19: "h:mm:ss AM/PM", 20: "h:mm", 21: "h:mm:ss", 45: "mm:ss", 46: "[h]:mm:ss", 47: "mm:ss.0",
	37: "#,##0 ;(#,##0)", 38: "#,##0 ;[red](#,##0)", 39: "#,##0.00;(#,##0.00)", 40: "#,##0.00;[red](#,##0.00)",
	41: `_(* #,##0_);_(* \(#,##0\);_(* "-"_);_(@_)`, 42: `_("$"* #,##0_);_("$"* \(#,##0\);_("$"* "-"_);_(@_)`,
	43: `_(* #,##0.00_);_(* \(#,##0.00\);_(* "-"??_);_(@_)`, 44: `_("$"* #,##0.00_);_("$"* \(#,##0.00\);_("$"* "-"??_);_(@_)`,
	48: "##0.0e+0", 49: "@",
}

// xlsxKinds has the formats that are dates and times in Chinese, Japanese, Korean and Thai. What
// they show depends on the language of the spreadsheet, which is not in the file. A format can be
// a time in one language and a date in another one. A time that has days is read as a date.
var xlsxKinds = map[numberKind][]int{
	dateNumber:  {27, 28, 29, 30, 31, 36, 50, 51, 54, 57, 58, 71, 72, 73, 74, 77, 81},
	clockNumber: {32, 33, 34, 35, 52, 53, 55, 56, 75, 76, 78, 80},
	hoursNumber: {79},
}

// An xlsxText is a text, or the parts of a text that have a format.
type xlsxText struct {
	Text  string   `xml:"t"`
	Parts []string `xml:"r>t"`
}

func (t xlsxText) String() string {
	return unescapeXlsx(t.Text + strings.Join(t.Parts, ""))
}

// An xlsxCell is a cell as it is in the file.
type xlsxCell struct {
	Position string   `xml:"r,attr"`
	Type     string   `xml:"t,attr"`
	Format   int      `xml:"s,attr"`
	Value    *string  `xml:"v"`
	Inline   xlsxText `xml:"is"`
}

func openXlsx(archive *zip.Reader) (*xlsxWorkbook, error) {
	w := &xlsxWorkbook{parts: map[string]*zip.File{}, sheets: map[string]string{}}
	for _, part := range archive.File {
		w.parts[strings.ToLower(part.Name)] = part
	}

	// The names of the elements make sure that a part has the right content.
	var workbook struct {
		XMLName    xml.Name `xml:"workbook"`
		Properties struct {
			Date1904 bool `xml:"date1904,attr"`
		} `xml:"workbookPr"`
		Sheets []struct {
			Name     string `xml:"name,attr"`
			Relation string `xml:"id,attr"`
		} `xml:"sheets>sheet"`
	}
	var relations struct {
		XMLName   xml.Name `xml:"Relationships"`
		Relations []struct {
			ID     string `xml:"Id,attr"`
			Type   string `xml:"Type,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	var texts struct {
		XMLName xml.Name   `xml:"sst"`
		Texts   []xlsxText `xml:"si"`
	}
	var styles struct {
		XMLName xml.Name `xml:"styleSheet"`
		Formats []struct {
			Number int    `xml:"numFmtId,attr"`
			Code   string `xml:"formatCode,attr"`
		} `xml:"numFmts>numFmt"`
		Cells []struct {
			Format int `xml:"numFmtId,attr"`
		} `xml:"cellXfs>xf"`
	}
	decode := func(part string, v any) error {
		return w.read(part, func(d *xml.Decoder) error { return d.Decode(v) })
	}

	if err := decode("xl/workbook.xml", &workbook); err != nil {
		return nil, err
	}
	if err := decode("xl/_rels/workbook.xml.rels", &relations); err != nil {
		return nil, err
	}
	// These are the usual names. Some files do not have the relations of these parts, and a file
	// does not need to have the parts.
	textsPart, stylesPart := "xl/sharedStrings.xml", "xl/styles.xml"
	for _, relation := range relations.Relations {
		// The target is relative to the folder xl, or it starts with a slash. Some programs
		// write a name that starts at the root of the file without the slash.
		part := path.Join("xl", relation.Target)
		if strings.HasPrefix(relation.Target, "/") || !w.has(part) {
			part = strings.TrimPrefix(relation.Target, "/")
		}
		if !w.has(part) {
			continue
		}
		switch path.Base(relation.Type) {
		case "worksheet":
			for _, sheet := range workbook.Sheets {
				if sheet.Relation == relation.ID {
					w.sheets[sheet.Name] = part
				}
			}
		case "sharedStrings":
			textsPart = part
		case "styles":
			stylesPart = part
		}
	}
	if w.has(textsPart) {
		if err := decode(textsPart, &texts); err != nil {
			return nil, err
		}
	}
	if w.has(stylesPart) {
		if err := decode(stylesPart, &styles); err != nil {
			return nil, err
		}
	}

	w.firstDay = time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	if workbook.Properties.Date1904 {
		w.firstDay = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	for _, text := range texts.Texts {
		w.texts = append(w.texts, text.String())
	}
	formats := map[int]xlsxFormat{}
	for kind, numbers := range xlsxKinds {
		for _, number := range numbers {
			formats[number] = xlsxFormat{kind: kind}
		}
	}
	for number, code := range xlsxFormats {
		formats[number] = xlsxFormat{code, kindOfNumber(code)}
	}
	for _, format := range styles.Formats {
		kind := kindOfNumber(format.Code)
		if kind == plainNumber && (format.Number == 41 || format.Number == 43) {
			continue // the library cannot read the definition of some countries, such as _€
		}
		if utf8.RuneCountInString(format.Code) > xlsxMaxFormat {
			format.Code = "" // the library would need quadratic time for a name
		}
		formats[format.Number] = xlsxFormat{format.Code, kind}
	}
	for _, cell := range styles.Cells {
		w.formats = append(w.formats, formats[cell.Format])
	}
	return w, nil
}

func (w *xlsxWorkbook) has(part string) bool {
	return w.parts[strings.ToLower(part)] != nil
}

// read calls a function with the XML of a part.
func (w *xlsxWorkbook) read(part string, f func(d *xml.Decoder) error) error {
	if !w.has(part) {
		return fmt.Errorf("the file has no part %s", part)
	}
	content, err := w.parts[strings.ToLower(part)].Open()
	if err == nil {
		defer content.Close()
		err = f(xml.NewDecoder(content))
	}
	if err == nil {
		_, err = io.Copy(io.Discard, content) // the checksum is at the end
	}
	if err != nil {
		return fmt.Errorf("%s: %w", part, err)
	}
	return nil
}

// Former versions of this package could write more rows and columns than Excel allows, so they
// are read. A position that is far outside of a sheet is an error, because the table would have
// all the rows and columns before it.
const (
	xlsxReadRows    = 16 * xlsxMaxRows
	xlsxReadColumns = 16 * xlsxMaxColumns
)

// eachCell calls f for the cells of a sheet, with the index of the row and of the column.
func (w *xlsxWorkbook) eachCell(part string, f func(row, column int, cell *xlsxCell) error) error {
	return w.read(part, func(d *xml.Decoder) error {
		number := 0 // of the row, the first one is 1
		for {
			token, err := d.Token()
			if err == io.EOF {
				return fmt.Errorf("this is no sheet, the element sheetData is missing")
			} else if err != nil {
				return err
			}
			if end, ok := token.(xml.EndElement); ok && end.Name.Local == "sheetData" {
				return nil
			}
			start, ok := token.(xml.StartElement)
			if !ok || start.Name.Local != "row" {
				continue
			}
			var row struct {
				Number *int       `xml:"r,attr"`
				Cells  []xlsxCell `xml:"c"`
			}
			if err := d.DecodeElement(&row, &start); err != nil {
				return err
			}

			// The number of a row and the position of a cell are optional.
			number++
			if row.Number != nil {
				number = *row.Number
			}
			if number < 1 || number > xlsxReadRows {
				return fmt.Errorf("a sheet has no row %d", number)
			}
			column := -1
			for i := range row.Cells {
				cell := &row.Cells[i]
				column++
				if cell.Position != "" {
					column = xlsxColumn(cell.Position)
				}
				if column < 0 || column >= xlsxReadColumns {
					return fmt.Errorf("row %d: a sheet has no cell %q", number, cell.Position)
				}
				if err := f(number-1, column, cell); err != nil {
					return fmt.Errorf("cell %s: %w", xlsx.GetCellIDStringFromCoords(column, number-1), err)
				}
			}
		}
	})
}

// xlsxColumn returns the index of the column in the position of a cell, such as 1 for B7. When
// the position is not valid, the index is not in a sheet.
func xlsxColumn(position string) int {
	column := 0
	for _, c := range strings.ToUpper(position) {
		if c < 'A' || c > 'Z' || column > xlsxReadColumns {
			break
		}
		column = 26*column + int(c-'A') + 1
	}
	return column - 1
}

// readTable reads the values of a sheet. The table has the header and the rows below it, or only
// the first of them when rows is not negative.
func (w *xlsxWorkbook) readTable(part string, header, rows int) (*xlsxTable, error) {
	t := &xlsxTable{values: map[int][]string{}, row: header + 1}
	err := w.eachCell(part, func(row, column int, cell *xlsxCell) error {
		text, err := w.text(cell, row == header)
		// XlsxWriter makes a text cell without a value for a null, which belongs to the table.
		// Other cells without a value are only in the file because they have a format.
		if err != nil || text == "" && (cell.Type != "s" || cell.Value != nil) {
			return err
		}

		t.allRows = max(t.allRows, row+1)
		if row < header || rows >= 0 && row-header > rows {
			return nil
		}
		t.lastRow, t.columns = max(t.lastRow, row), max(t.columns, column+1)
		values := t.values[row]
		if values == nil {
			values = make([]string, 0, t.columns)
		}
		for len(values) <= column {
			values = append(values, "")
		}
		if values[column] != "" {
			return fmt.Errorf("the sheet has two values for it")
		}
		values[column] = text
		t.values[row] = values
		return nil
	})
	return t, err
}

// text returns the value of a cell in a form that the type guesser can read. For the name of a
// column, a number has its format.
func (w *xlsxWorkbook) text(cell *xlsxCell, isName bool) (string, error) {
	value := ""
	if cell.Value != nil {
		value = *cell.Value
	}
	var format xlsxFormat
	if cell.Format >= 0 && cell.Format < len(w.formats) {
		format = w.formats[cell.Format]
	}
	switch cell.Type {
	case "inlineStr":
		return format.text(cell.Inline.String(), isName), nil
	case "str": // the text of a formula
		return format.text(unescapeXlsx(value), isName), nil
	case "e": // the error of a formula
		return unescapeXlsx(value), nil
	}

	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	switch cell.Type {
	case "s":
		i, err := strconv.Atoi(value)
		if err != nil || i < 0 || i >= len(w.texts) {
			return "", fmt.Errorf("the file has no text %s", value)
		}
		return format.text(w.texts[i], isName), nil
	case "b":
		switch value {
		case "0":
			return "FALSE", nil
		case "1":
			return "TRUE", nil
		}
		return value, nil
	case "d":
		return w.isoToTime(value, format, isName), nil
	case "n", "":
		return w.numberText(value, format, isName), nil
	}
	return "", fmt.Errorf("the type %s is not known", cell.Type)
}

func (w *xlsxWorkbook) numberText(value string, format xlsxFormat, isName bool) string {
	cell := xlsx.Cell{Value: value}
	if format.kind != plainNumber {
		if text := w.numberToTime(value, format, isName); text != "" {
			return text
		}
	} else if isName {
		if number, err := cell.Float(); err == nil {
			cell.SetFloatWithFormat(number, format.code)
			cell.Value = value // a float64 does not keep all digits
			return cell.String()
		}
	}
	// A float64 does not keep all digits of a whole number.
	if _, err := strconv.ParseInt(value, 10, 64); err != nil {
		value, _ = cell.GeneralNumeric()
	}
	return value
}

func readXlsx(
	path string, sheet string, header, rows int, nullValues bool,
	guessDataTypeLen int, schema *meta.Schema, ctx *enchanter.Context,
) ([]string, []series.Series, error) {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return nil, nil, err
	}
	defer archive.Close()

	workbook, err := openXlsx(&archive.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("readXlsx: %w", err)
	}
	part, ok := workbook.sheets[sheet]
	if !ok {
		return nil, nil, fmt.Errorf("Sheet %s not found", sheet)
	}
	table, err := workbook.readTable(part, header, rows)
	if err != nil {
		return nil, nil, fmt.Errorf("readXlsx: %w", err)
	}
	if header < 0 || header > 0 && header >= table.allRows {
		return nil, nil, fmt.Errorf("readXlsx: SetHeader(%d): the sheet has %d rows, and the first one is 0", header, table.allRows)
	}

	names := make([]string, table.columns)
	copy(names, table.values[header])

	series, err := readRowData(table, nullValues, guessDataTypeLen, rows, schema, ctx)
	if err == nil {
		series, err = matchHeader(series, len(names), ctx)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("readXlsx: %w", err)
	}

	return names, series, nil
}

// XlsxWriter writes the data to a new XLSX file with one sheet.
//
// A time is written as a date of a spreadsheet, in UTC and with milliseconds. Excel has
// no dates before 1900, so an earlier time is written as text: 1850-06-15 10:20:30. A
// duration is written as its number of nanoseconds. A NaN is written like a null, as
// the text of SetNaText. Without that text the cell is empty.
//
// The file has all digits of a whole number, but Excel only keeps the first 15. Cast a
// column with longer numbers to text, when people will use the file in Excel.
//
// Write returns an error for data that the file cannot hold: infinity, years after
// 9999, and text that is not valid UTF-8. It also returns an error when Excel could not
// read all data. A sheet has 1048576 rows, with the header, and 16384 columns. A cell
// has 32767 characters.
type XlsxWriter struct {
	path   string
	sheet  string
	naText string
	writer io.Writer
	ioData *IoData
}

func NewXlsxWriter() *XlsxWriter {
	return &XlsxWriter{
		path:   "",
		sheet:  "Sheet1",
		writer: nil,
		ioData: nil,
	}
}

func (w *XlsxWriter) SetPath(path string) *XlsxWriter {
	w.path = path
	return w
}

func (w *XlsxWriter) SetSheet(sheet string) *XlsxWriter {
	w.sheet = sheet
	return w
}

func (w *XlsxWriter) SetNaText(naText string) *XlsxWriter {
	w.naText = naText
	return w
}

func (w *XlsxWriter) SetWriter(writer io.Writer) *XlsxWriter {
	w.writer = writer
	return w
}

func (w *XlsxWriter) SetIoData(ioData *IoData) *XlsxWriter {
	w.ioData = ioData
	return w
}

func (w *XlsxWriter) Write() error {
	if w.ioData == nil {
		return fmt.Errorf("XlsxWriter: no ioData specified")
	}

	if w.ioData.Error != nil {
		return w.ioData.Error
	}

	var content bytes.Buffer
	if err := writeXlsx(w.ioData, &content, w.sheet, w.naText); err != nil {
		return fmt.Errorf("XlsxWriter: %w", err)
	}

	return writeOutput("XlsxWriter", w.path, w.writer, func(out io.Writer) error {
		_, err := content.WriteTo(out)
		return err
	})
}

func writeXlsx(ioData *IoData, writer io.Writer, sheetName string, naText string) error {
	if rows := ioData.NRows() + 1; rows > xlsxMaxRows {
		return fmt.Errorf("there are %d rows with the header, and a sheet can have %d", rows, xlsxMaxRows)
	}
	if columns := len(ioData.Series); columns > xlsxMaxColumns {
		return fmt.Errorf("there are %d columns, and a sheet can have %d", columns, xlsxMaxColumns)
	}
	if err := ioData.checkUtf8(); err != nil {
		return err
	}
	if err := ioData.checkTexts(fitsInXlsxCell, fmt.Sprintf("has more than %d characters, which is the limit of a cell", xlsxMaxCharacters)); err != nil {
		return err
	}
	naText = escapeXlsx(naText)

	columns := make([]func(cell *xlsx.Cell, i int), len(ioData.Series))
	for j, s := range ioData.Series {
		var err error
		if columns[j], err = xlsxCells(s, naText); err != nil {
			return fmt.Errorf("column '%s': %w", ioData.nameAt(j), err)
		}
	}

	file := xlsx.NewFile()

	sheet, err := file.AddSheet(sheetName)
	if err != nil {
		return err
	}

	// write header
	row := sheet.AddRow()
	for j := range columns {
		row.AddCell().Value = escapeXlsx(ioData.nameAt(j))
	}

	// write data
	for i := 0; i < ioData.NRows(); i++ {
		row := sheet.AddRow()
		for j, setCell := range columns {
			cell := row.AddCell()
			if ioData.Series[j].IsNull(i) {
				cell.Value = naText
			} else {
				setCell(cell, i)
			}
		}
	}

	parts, err := file.MarshallParts()
	if err != nil {
		return err
	}

	// Excel removes the spaces at the ends of a text without this attribute.
	const texts = "xl/sharedStrings.xml"
	parts[texts] = strings.ReplaceAll(parts[texts], "<t>", `<t xml:space="preserve">`)

	archive := zip.NewWriter(writer)
	for _, name := range slices.Sorted(maps.Keys(parts)) {
		part, err := archive.Create(name)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(part, parts[name]); err != nil {
			return err
		}
	}
	return archive.Close()
}

// The limits of Excel.
const (
	xlsxMaxRows       = 1 << 20
	xlsxMaxColumns    = 1 << 14
	xlsxMaxCharacters = 1<<15 - 1
	xlsxMaxFormat     = 255
)

// fitsInXlsxCell reports whether the text is short enough for a cell. Excel uses UTF-16,
// where some characters count twice.
func fitsInXlsxCell(text string) bool {
	if len(text) <= xlsxMaxCharacters {
		return true
	}
	count := 0
	for _, r := range text {
		count += max(1, utf16.RuneLen(r))
	}
	return count <= xlsxMaxCharacters
}

// XML does not have most control characters. An XLSX file has their number in UTF-16
// instead: _x001F_. A text that looks like this has _x005F_ for its first underscore.
var (
	xlsxEscaped      = regexp.MustCompile(`(_x[0-9A-Fa-f]{4}_)+`)
	xlsxLooksEscaped = regexp.MustCompile(`^_x[0-9A-Fa-f]{4}[_\x00-\x08\x0B\x0C\x0E-\x1F\x{FFFE}\x{FFFF}]`)
)

// escapeXlsx returns the text as it is in the file.
func escapeXlsx(text string) string {
	// Excel writes _x000D_ for a carriage return, but openpyxl and pandas would show this.
	isEscaped := func(r rune) bool {
		return r < ' ' && r != '\t' && r != '\n' && r != '\r' || r == 0xFFFE || r == 0xFFFF
	}
	if !strings.Contains(text, "_x") && strings.IndexFunc(text, isEscaped) < 0 {
		return text
	}

	var escaped strings.Builder
	for i, r := range text {
		if isEscaped(r) || r == '_' && xlsxLooksEscaped.MatchString(text[i:]) {
			fmt.Fprintf(&escaped, "_x%04X_", r)
		} else {
			escaped.WriteRune(r)
		}
	}
	return escaped.String()
}

// unescapeXlsx is the inverse of escapeXlsx.
func unescapeXlsx(text string) string {
	if !strings.Contains(text, "_x") {
		return text
	}
	return xlsxEscaped.ReplaceAllStringFunc(text, func(escaped string) string {
		const length = len("_x0000_")
		units := make([]uint16, len(escaped)/length)
		for i := range units {
			unit, _ := strconv.ParseUint(escaped[i*length+2:i*length+6], 16, 16)
			units[i] = uint16(unit)
		}
		return string(utf16.Decode(units))
	})
}

// xlsxCells returns a function that writes an element of the series to a cell. The
// element must not be null. The error is for an element that the file cannot hold.
func xlsxCells(s series.Series, naText string) (func(cell *xlsx.Cell, i int), error) {
	switch s := s.(type) {
	case series.Bools:
		return func(cell *xlsx.Cell, i int) { cell.SetBool(s.Get(i).(bool)) }, nil

	case series.Ints:
		data := s.Ints()
		return func(cell *xlsx.Cell, i int) { cell.SetInt(data[i]) }, nil

	case series.Int64s:
		data := s.Int64s()
		return func(cell *xlsx.Cell, i int) { cell.SetInt64(data[i]) }, nil

	case series.Float64s:
		if err := checkFinite(s); err != nil {
			return nil, err
		}
		data := s.Float64s()
		return func(cell *xlsx.Cell, i int) {
			if math.IsNaN(data[i]) {
				cell.Value = naText
			} else {
				cell.SetFloat(data[i])
			}
		}, nil

	case series.Strings:
		data := s.Interned()
		return func(cell *xlsx.Cell, i int) { cell.Value = escapeXlsx(*data[i]) }, nil

	case series.Times:
		if err := checkYears(s, time.Time.UTC, 0, 9999); err != nil {
			return nil, err
		}
		data := s.Times()
		return func(cell *xlsx.Cell, i int) { setXlsxTime(cell, data[i]) }, nil

	case series.Durations:
		data := s.Durations()
		return func(cell *xlsx.Cell, i int) { cell.SetInt64(int64(data[i])) }, nil

	case series.NAs:
		return func(*xlsx.Cell, int) {}, nil // every element is null

	default:
		return nil, fmt.Errorf("the type %s is not supported", s.Type())
	}
}

// setXlsxTime writes the time as a date, or as text when it is before 1900.
func setXlsxTime(cell *xlsx.Cell, t time.Time) {
	t = t.UTC()
	if t.Year() < 1900 {
		if t.Equal(t.Truncate(24 * time.Hour)) {
			cell.Value = t.Format("2006-01-02")
		} else {
			cell.Value = t.Format("2006-01-02 15:04:05.999999999")
		}
		return
	}

	days := xlsx.TimeToExcelTime(t.Truncate(time.Millisecond), false)
	if days < 61 {
		days-- // a spreadsheet counts a February 29 in 1900, which did not exist
	}
	cell.SetDateTimeWithFormat(days, xlsx.DefaultDateTimeFormat)
}
