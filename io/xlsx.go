package io

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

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
// cell with the format [h]:mm, are read as text: 36:30:00.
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

type xlsxRowReader struct {
	rows     []*xlsx.Row
	row      int // the next row
	cols     int
	date1904 bool                  // the days of a date count from 1904, not from 1900
	kinds    map[string]numberKind // by number format
}

func (r *xlsxRowReader) Read() ([]string, error) {
	if r.row >= len(r.rows) {
		return nil, io.EOF
	}

	cells := r.rows[r.row].Cells
	r.row++

	values := make([]string, r.cols)
	for i, cell := range cells[:min(len(cells), r.cols)] {
		values[i] = r.text(cell)
	}
	return values, nil
}

// isEmptyXlsxCell reports whether the cell has no value. XlsxWriter makes a text cell
// without a text for a null, and this is a value. Cells that are not in the file have no
// number format.
func isEmptyXlsxCell(cell *xlsx.Cell) bool {
	return cell.Value == "" && (cell.Type() != xlsx.CellTypeString || cell.NumFmt == "")
}

// position gives the name that the cell has in a spreadsheet, such as B7.
func (r *xlsxRowReader) position(cell int) string {
	return "cell " + xlsx.GetCellIDStringFromCoords(cell, r.row-1)
}

// text returns the value of a cell in a form that the type guesser can read.
func (r *xlsxRowReader) text(cell *xlsx.Cell) string {
	switch cell.Type() {
	case xlsx.CellTypeBool:
		return cell.String() // TRUE or FALSE
	case xlsx.CellTypeNumeric:
		kind, ok := r.kinds[cell.NumFmt]
		if !ok {
			kind = kindOfNumber(cell.NumFmt)
			r.kinds[cell.NumFmt] = kind
		}
		if text := timeText(cell.Value, kind, r.date1904); text != "" {
			return text
		}
		// A float64 does not keep all digits of a whole number.
		if _, err := strconv.ParseInt(cell.Value, 10, 64); err != nil {
			text, _ := cell.GeneralNumeric()
			return text
		}
	}
	return unescapeXlsx(cell.Value)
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

var (
	// What a number format shows as it is, and what is between brackets: a color, a
	// condition or a language, but also hours.
	formatLiterals = regexp.MustCompile(`"[^"]*("|$)|[\\_*].?|\[[^\]]*(\]|$)`)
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

// timeText returns the date or the time that a number stands for. It returns an empty
// text for a plain number, and for a number that is no date.
func timeText(number string, kind numberKind, date1904 bool) string {
	days, err := strconv.ParseFloat(number, 64)
	if err != nil || kind == plainNumber || math.IsNaN(days) || math.Abs(days) > 1e7 {
		return ""
	}
	const msPerDay = 24 * 60 * 60 * 1000

	if kind == hoursNumber || kind == clockNumber && days < 1 {
		sign := ""
		if days < 0 {
			sign, days = "-", -days
		}
		ms := int64(math.Round(days * msPerDay))
		text := fmt.Sprintf("%s%02d:%02d:%02d.%03d", sign, ms/3600_000, ms/60_000%60, ms/1000%60, ms%1000)
		return strings.TrimRight(strings.TrimRight(text, "0"), ".")
	}

	first := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	if date1904 {
		first = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
	} else if days >= 1 && days < 60 {
		days++ // a spreadsheet counts a February 29 in 1900, which did not exist
	}
	t := time.UnixMilli(first.UnixMilli() + int64(math.Round(days*msPerDay))).UTC()
	if t.Year() < 0 || t.Year() > 9999 {
		return ""
	}
	if t.Equal(t.Truncate(24 * time.Hour)) {
		return t.Format("2006-01-02")
	}
	return t.Format("2006-01-02 15:04:05.999")
}

// openXlsx opens the file. The library drops the cells that are outside of the size that the
// file gives for a sheet and for a row. The size is optional, and some programs write a wrong
// one. So the library gets another size here.
func openXlsx(path string) (*xlsx.File, error) {
	in, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer in.Close()

	var content bytes.Buffer
	out := zip.NewWriter(&content)
	for _, file := range in.File {
		if strings.HasPrefix(file.Name, "xl/worksheets/") {
			err = copyXlsxSheet(out, file)
		} else {
			err = out.Copy(file)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file.Name, err)
		}
	}
	if err := out.Close(); err != nil {
		return nil, err
	}
	return xlsx.OpenBinary(content.Bytes())
}

func copyXlsxSheet(out *zip.Writer, file *zip.File) error {
	in, err := file.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	sheet, err := io.ReadAll(in)
	if err != nil {
		return err
	}
	part, err := out.CreateHeader(&zip.FileHeader{Name: file.Name, Method: zip.Store})
	if err != nil {
		return err
	}
	_, err = part.Write(withXlsxSize(sheet))
	return err
}

var (
	xlsxSheetData = regexp.MustCompile(`<(\w+:)?sheetData\b`)
	xlsxRowNumber = regexp.MustCompile(`\sr\s*=\s*["'](\d+)`)
	xlsxRowSpans  = regexp.MustCompile(`\sspans\s*=\s*("[^"]*"|'[^']*')`)
)

// withXlsxSize returns the XML of a sheet without the sizes of the rows, and with a second
// dimension that has all rows. The library uses the last dimension, and only for the number
// of rows.
func withXlsxSize(sheet []byte) []byte {
	start := xlsxSheetData.FindIndex(sheet)
	if start == nil {
		return sheet
	}
	// The names of all elements can have the same prefix.
	rowTag := bytes.Replace(sheet[start[0]:start[1]], []byte("sheetData"), []byte("row"), 1)

	var rows bytes.Buffer
	count := 0
	for rest := sheet[start[0]:]; ; {
		before, after, found := bytes.Cut(rest, rowTag)
		rows.Write(before)
		if !found {
			break
		}
		var attributes []byte
		attributes, rest, _ = bytes.Cut(after, []byte(">"))

		count++ // a row does not need to have a number
		if number := xlsxRowNumber.FindSubmatch(attributes); number != nil {
			n, _ := strconv.Atoi(string(number[1]))
			count = max(count, n)
		}

		rows.Write(rowTag)
		rows.Write(xlsxRowSpans.ReplaceAll(attributes, nil))
		rows.WriteByte('>')
	}
	return slices.Concat(sheet[:start[0]], fmt.Appendf(nil, `<dimension ref="A1:A%d"/>`, count), rows.Bytes())
}

func readXlsx(
	path string, sheet string, header, rows int, nullValues bool,
	guessDataTypeLen int, schema *meta.Schema, ctx *enchanter.Context,
) ([]string, []series.Series, error) {
	wb, err := openXlsx(path)
	if err != nil {
		return nil, nil, err
	}

	sh, ok := wb.Sheet[sheet]
	if !ok {
		return nil, nil, fmt.Errorf("Sheet %s not found", sheet)
	}

	if header < 0 || header > 0 && header >= len(sh.Rows) {
		return nil, nil, fmt.Errorf("readXlsx: SetHeader(%d): the sheet has %d rows, and the first one is 0", header, len(sh.Rows))
	}

	// The sheet can have more cells than the table, because they have a format.
	lastRow, cols := header, 0
	for i := header; i < len(sh.Rows) && (rows < 0 || i-header <= rows); i++ {
		for j, cell := range sh.Rows[i].Cells {
			if !isEmptyXlsxCell(cell) {
				lastRow, cols = i, max(cols, j+1)
			}
		}
	}

	names := make([]string, cols)
	if cols > 0 {
		for j, cell := range sh.Rows[header].Cells[:min(len(sh.Rows[header].Cells), cols)] {
			names[j] = unescapeXlsx(cell.String())
		}
	}

	xlsxRowReader := &xlsxRowReader{
		rows:     sh.Rows[:min(len(sh.Rows), lastRow+1)],
		row:      header + 1,
		cols:     cols,
		date1904: wb.Date1904,
		kinds:    map[string]numberKind{},
	}

	series, err := readRowData(xlsxRowReader, nullValues, guessDataTypeLen, rows, schema, ctx)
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
