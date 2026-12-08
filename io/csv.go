package io

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"io"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/meta"
	"github.com/caerbannogwhite/enchanter/series"
)

// CsvReader reads a CSV file. Without a schema, the first rows decide the type of
// each column:
//
//   - Bool for true, false, t and f, in upper or lower case
//   - Int64 for whole numbers, and Float64 when there are also decimals
//   - Time for dates, with or without a time
//   - String for all other text, and when the cells have several types
//
// A date can be 2020-01-31, 01/31/2020 or 31/01/2020, with / or - between the numbers.
// It can also be 01/31/20 or 31/01/20. A date such as 19-05-21 is text, because the year
// can be the first or the last number. All dates of a column have the same order. When
// there is 31/01/2020 in the column, 03/04/2020 is April 3. When no date shows the order,
// the month comes first.
//
// Empty lines are skipped, so in a file with one column an empty cell must be "". A line
// break in a cell is read as \n, also when it is \r\n in the file.
type CsvReader struct {
	header           bool
	rows             int
	delimiter        rune
	guessDataTypeLen int
	path             string
	nullValues       bool
	reader           io.Reader
	schema           *meta.Schema
	ctx              *enchanter.Context
}

func NewCsvReader(ctx *enchanter.Context) *CsvReader {
	return &CsvReader{
		header:           enchanter.CSV_READER_DEFAULT_HEADER,
		rows:             -1,
		delimiter:        enchanter.CSV_READER_DEFAULT_DELIMITER,
		guessDataTypeLen: enchanter.CSV_READER_DEFAULT_GUESS_DATA_TYPE_LEN,
		path:             "",
		nullValues:       false,
		reader:           nil,
		schema:           nil,
		ctx:              ctx,
	}
}

func (r *CsvReader) SetHeader(header bool) *CsvReader {
	r.header = header
	return r
}

func (r *CsvReader) SetDelimiter(delimiter rune) *CsvReader {
	r.delimiter = delimiter
	return r
}

// SetGuessDataTypeLen sets how many rows decide the types when there is no schema.
// The default is 1000. A later cell that does not have the type of its column is an
// error, unless it is a null.
func (r *CsvReader) SetGuessDataTypeLen(guessDataTypeLen int) *CsvReader {
	r.guessDataTypeLen = guessDataTypeLen
	return r
}

func (r *CsvReader) SetRows(rows int) *CsvReader {
	r.rows = rows
	return r
}

func (r *CsvReader) SetPath(path string) *CsvReader {
	r.path = path
	return r
}

// SetNullValues sets if bools, numbers and times can be null. The default is false,
// and a column of numbers with an empty cell is read as text. With true, these cells
// are null:
//
//   - an empty cell, and a cell that has only signs such as - or ?
//   - NA, N/A, NaN, NaT, null, none, nil, missing, unknown, undefined, not available and
//     not applicable, in upper or lower case, also as in <NA> or (null)
//   - \N, which MySQL and PostgreSQL write
//   - the errors of a spreadsheet, such as #DIV/0!, also those of Excel in other languages
//   - the date 0000-00-00
//   - the text of Context.SetNaText, which CsvWriter writes for a null
//
// Any other text is data and does not become null. A text column has no nulls. In a
// column with decimals, NaN is a number.
func (r *CsvReader) SetNullValues(nullValues bool) *CsvReader {
	r.nullValues = nullValues
	return r
}

func (r *CsvReader) SetReader(reader io.Reader) *CsvReader {
	r.reader = reader
	return r
}

// SetSchema sets the type of every column. Durations such as 1h30m0s are only read
// with a schema.
func (r *CsvReader) SetSchema(schema *meta.Schema) *CsvReader {
	r.schema = schema
	return r
}

func (r *CsvReader) SetContext(ctx *enchanter.Context) *CsvReader {
	r.ctx = ctx
	return r
}

func (r *CsvReader) Read() *IoData {
	if r.path != "" {
		file, err := os.OpenFile(r.path, os.O_RDONLY, 0666)
		if err != nil {
			return &IoData{Error: err}
		}
		defer file.Close()
		r.reader = file
	}

	if r.reader == nil {
		return &IoData{Error: fmt.Errorf("CsvReader: no reader specified")}
	}

	if r.ctx == nil {
		return &IoData{Error: fmt.Errorf("CsvReader: no context specified")}
	}

	return r.readCsv()
}

// csvRows reads the rows of a CSV file. A row with more or fewer fields than the
// first one is an error: there is no way to tell which of its fields belong to
// which column.
type csvRows struct{ *csv.Reader }

func (r csvRows) Read() ([]string, error) {
	record, err := r.Reader.Read()
	if errors.Is(err, csv.ErrFieldCount) {
		line, _ := r.FieldPos(0)
		err = fmt.Errorf("line %d: %w: expected %d, got %d", line, csv.ErrFieldCount, r.FieldsPerRecord, len(record))
	}
	return record, err
}

func (r csvRows) position(cell int) string {
	line, _ := r.FieldPos(cell)
	return fmt.Sprintf("line %d, column %d", line, cell+1)
}

// readCsv reads a CSV file and returns a IoData.
func (r *CsvReader) readCsv() *IoData {

	// TODO: Optimize null masks (use bit vectors)?
	// TODO: Try to optimize this function by using goroutines: read the rows (like 1000)
	//		and guess the data types in parallel

	if r.ctx == nil {
		return &IoData{Error: fmt.Errorf("readCsv: no context specified")}
	}

	var fileMeta FileMeta

	if r.path != "" {
		fileInfo, err := os.Stat(r.path)
		if err != nil {
			return &IoData{Error: fmt.Errorf("readCsv: %w", err)}
		}

		fileMeta.FileSize = fileInfo.Size()
		fileMeta.FileName = filepath.Base(r.path)
		fileMeta.FilePath = filepath.Dir(r.path)
		fileMeta.FileExt = filepath.Ext(r.path)
		fileMeta.FileFormat = FILE_FORMAT_CSV
	} else {
		fileMeta.FileSize = 0
		fileMeta.FileName = "Unknown"
		fileMeta.FilePath = "Unknown"
		fileMeta.FileExt = ".csv"
		fileMeta.FileFormat = FILE_FORMAT_CSV
	}

	// Excel and other programs start a UTF-8 file with a byte order mark.
	const byteOrderMark = "\ufeff"
	content := bufio.NewReader(r.reader)
	start, err := content.Peek(len(byteOrderMark))
	if err != nil && err != io.EOF {
		return &IoData{Error: fmt.Errorf("readCsv: %w", err)}
	}
	if string(start) == byteOrderMark {
		content.Discard(len(byteOrderMark))
	}

	// Initialize CSV reader
	csvReader := csvRows{csv.NewReader(content)}
	csvReader.Comma = r.delimiter

	// Read header if present
	var seriesMeta []SeriesMeta
	if r.header {
		names, err := csvReader.Read()
		if err != nil {
			return &IoData{Error: err}
		}
		for _, name := range names {
			seriesMeta = append(seriesMeta, SeriesMeta{
				Name: name,
			})
		}
	}

	series, err := readRowData(csvReader, r.nullValues, r.guessDataTypeLen, r.rows, r.schema, r.ctx)
	if err == nil && r.header {
		series, err = matchHeader(series, len(seriesMeta), r.ctx)
	}
	if err != nil {
		return &IoData{Error: fmt.Errorf("readCsv: %w", err)}
	}

	// Generate names if not present
	if !r.header {
		for i := 0; i < len(series); i++ {
			seriesMeta = append(seriesMeta, SeriesMeta{
				Name: fmt.Sprintf("Column %d", i+1),
			})
		}
	}

	for i, s := range series {
		seriesMeta[i].Type = s.Type()
	}

	return &IoData{
		FileMeta:   fileMeta,
		SeriesMeta: seriesMeta,
		Series:     series,
		ctx:        r.ctx,
	}
}

// CsvQuotingType says which cells the CSV writer puts between quotes. Text with
// a delimiter, a quote or a line break in it, and a column name with one of
// these, gets quotes in every mode except CsvQuotingNone.
type CsvQuotingType int

const (
	// CsvQuotingNone never adds quotes. Text with a delimiter, a quote or a line
	// break in it gives a file that cannot be read back.
	CsvQuotingNone CsvQuotingType = iota
	// CsvQuotingAll puts every cell between quotes, except the nulls.
	CsvQuotingAll
	// CsvQuotingNeeded adds quotes only where they are needed. This is the
	// default.
	CsvQuotingNeeded
	// CsvQuotingNonNumeric puts the cells of all columns that are not numeric
	// between quotes, except the nulls.
	CsvQuotingNonNumeric
)

type CsvWriter struct {
	delimiter              rune
	header                 bool
	format                 bool // TODO: Implement this
	useParamNaText         bool
	useParamDateTimeFormat bool
	useParamEol            bool
	useParamQuote          bool
	path                   string
	naText                 string
	dateTimeFormat         string
	eol                    string
	quote                  string
	quoting                CsvQuotingType
	writer                 io.Writer
	ioData                 *IoData
}

func NewCsvWriter() *CsvWriter {
	return &CsvWriter{
		delimiter:              enchanter.CSV_READER_DEFAULT_DELIMITER,
		header:                 enchanter.CSV_READER_DEFAULT_HEADER,
		format:                 true,
		useParamNaText:         false,
		useParamDateTimeFormat: false,
		useParamEol:            false,
		useParamQuote:          false,
		path:                   "",
		naText:                 enchanter.NA_TEXT,
		dateTimeFormat:         enchanter.DATE_TIME_FORMAT,
		eol:                    enchanter.EOL,
		quote:                  enchanter.QUOTE,
		quoting:                CsvQuotingNeeded,
		writer:                 nil,
		ioData:                 nil,
	}
}

func (w *CsvWriter) SetDelimiter(delimiter rune) *CsvWriter {
	w.delimiter = delimiter
	return w
}

func (w *CsvWriter) SetHeader(header bool) *CsvWriter {
	w.header = header
	return w
}

func (w *CsvWriter) SetFormat(format bool) *CsvWriter {
	w.format = format
	return w
}

func (w *CsvWriter) SetPath(path string) *CsvWriter {
	w.path = path
	return w
}

func (w *CsvWriter) SetNaText(naText string) *CsvWriter {
	w.useParamNaText = true
	w.naText = naText
	return w
}

// SetDateTimeFormat sets the format of all times. Without it, a column uses its own format
// (Times.SetTimeFormat) or the one of the context. When these are the default format, the
// times are written in UTC and with their fraction of a second, so that no part of the
// value is lost.
func (w *CsvWriter) SetDateTimeFormat(dateTimeFormat string) *CsvWriter {
	w.useParamDateTimeFormat = true
	w.dateTimeFormat = dateTimeFormat
	return w
}

func (w *CsvWriter) SetEol(eol string) *CsvWriter {
	w.useParamEol = true
	w.eol = eol
	return w
}

// SetQuote sets the text around a cell that needs quotes. With an empty text no cell gets
// quotes, as with CsvQuotingNone.
func (w *CsvWriter) SetQuote(quote string) *CsvWriter {
	w.useParamQuote = true
	w.quote = quote
	return w
}

func (w *CsvWriter) SetQuoting(quoting CsvQuotingType) *CsvWriter {
	w.quoting = quoting
	return w
}

func (w *CsvWriter) SetWriter(writer io.Writer) *CsvWriter {
	w.writer = writer
	return w
}

func (w *CsvWriter) SetIoData(ioData *IoData) *CsvWriter {
	w.ioData = ioData
	return w
}

func (w *CsvWriter) Write() error {
	if w.ioData == nil {
		return fmt.Errorf("CsvWriter: no ioData specified")
	}

	if w.ioData.Error != nil {
		return w.ioData.Error
	}

	if !w.useParamEol {
		w.eol = w.ioData.ctx.GetEol()
	}

	if !w.useParamNaText {
		w.naText = w.ioData.ctx.GetNaText()
	}

	if !w.useParamDateTimeFormat {
		w.dateTimeFormat = w.ioData.ctx.GetDateTimeFormat()
	}

	if !w.useParamQuote {
		w.quote = w.ioData.ctx.GetQuote()
	}

	// Reject an unusable quoting mode before the destination is opened. The
	// file is truncated at open, so a configuration error caught halfway
	// through writing would destroy the previous contents on behalf of a
	// write that was never going to succeed.
	switch w.quoting {
	case CsvQuotingNone, CsvQuotingAll, CsvQuotingNeeded, CsvQuotingNonNumeric:
	default:
		return fmt.Errorf("CsvWriter: invalid quoting type")
	}

	return writeOutput("CsvWriter", w.path, w.writer, w.writeCsv)
}

// csvWriteBuf buffers CSV output and remembers the first write error.
//
// The writer used to emit every field with fmt.Fprintf and discard the
// returned error, so a write that never reached the disk was reported as a
// successful Write(). Recording the first failure and returning it turns
// silent data loss into an error the caller can act on; buffering also
// replaces roughly two write syscalls per cell with one per block.
type csvWriteBuf struct {
	w   *bufio.Writer
	err error
}

func newCsvWriteBuf(w io.Writer) *csvWriteBuf {
	return &csvWriteBuf{w: bufio.NewWriter(w)}
}

// writeString writes s unless a previous write already failed.
func (b *csvWriteBuf) writeString(s string) {
	if b.err != nil {
		return
	}
	_, b.err = b.w.WriteString(s)
}

// writeRune writes r unless a previous write already failed.
func (b *csvWriteBuf) writeRune(r rune) {
	if b.err != nil {
		return
	}
	_, b.err = b.w.WriteRune(r)
}

// flush returns the first write error, or the error from flushing the buffer.
func (b *csvWriteBuf) flush() error {
	if b.err != nil {
		return b.err
	}
	return b.w.Flush()
}

// timeText returns the function that gives the text of a time in the column.
func (w *CsvWriter) timeText(s series.Times) func(i int) string {
	format := s.GetTimeFormat()
	if w.useParamDateTimeFormat || format == enchanter.DATE_TIME_FORMAT {
		format = w.dateTimeFormat // without the setting it is the one of the context
	}

	times := s.Times()
	if format == enchanter.DATE_TIME_FORMAT && !w.useParamDateTimeFormat {
		return func(i int) string { return times[i].UTC().Format(enchanter.DATE_TIME_FORMAT + ".999999999") }
	}
	return func(i int) string { return times[i].Format(format) }
}

func (w *CsvWriter) writeCsv(out io.Writer) error {
	buf := newCsvWriteBuf(out)

	// Text with one of these bytes in it cannot be read without quotes.
	var special [256]bool
	for _, b := range []byte(string(w.delimiter) + w.quote + w.eol + "\r\n") {
		special[b] = true
	}
	needsQuotes := func(text string) bool {
		for i := 0; i < len(text); i++ {
			if special[text[i]] {
				return true
			}
		}
		// A row with a single empty cell would be an empty line, which readers
		// skip.
		return text == "" && len(w.ioData.Series) == 1
	}

	field := func(text string, quoted bool) {
		if w.quoting != CsvQuotingNone && (quoted || needsQuotes(text)) {
			text = w.quote + strings.ReplaceAll(text, w.quote, w.quote+w.quote) + w.quote
		}
		buf.writeString(text)
	}

	if w.header {
		for i := range w.ioData.Series {
			if i > 0 {
				buf.writeRune(w.delimiter)
			}
			field(w.ioData.nameAt(i), false)
		}

		buf.writeString(w.eol)
	}

	// The columns whose cells get quotes even when they do not need them.
	quoted := make([]bool, len(w.ioData.Series))
	texts := make([]func(i int) string, len(w.ioData.Series))
	for j, s := range w.ioData.Series {
		texts[j] = s.GetAsString
		if times, ok := s.(series.Times); ok {
			texts[j] = w.timeText(times)
		}

		switch w.quoting {
		case CsvQuotingAll:
			quoted[j] = true
		case CsvQuotingNonNumeric:
			quoted[j] = s.Type() != meta.Float64Type && s.Type() != meta.Int64Type && s.Type() != meta.IntType
		}
	}

	for i := 0; i < w.ioData.NRows(); i++ {
		for j, s := range w.ioData.Series {
			if j > 0 {
				buf.writeRune(w.delimiter)
			}

			if s.IsNull(i) {
				field(w.naText, false)
			} else {
				field(texts[j](i), quoted[j])
			}
		}

		buf.writeString(w.eol)
	}

	return buf.flush()
}
