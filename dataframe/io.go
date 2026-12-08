package dataframe

import (
	"encoding/binary"
	"io"

	"github.com/caerbannogwhite/enchanter"
	encio "github.com/caerbannogwhite/enchanter/io"
	"github.com/caerbannogwhite/enchanter/meta"
)

func FromIoData(iod *encio.IoData) DataFrame {
	df := NewDataFrame(iod.Context())

	if iod.Error != nil {
		df.err = iod.Error
	}

	for i, s := range iod.Series {
		df = df.AddSeries(iod.SeriesMeta[i].Name, s)
	}

	return df
}

func (df DataFrame) ToIoData() *encio.IoData {
	iod := encio.NewIoData(df.ctx)

	iod.Error = df.Err()

	for i, s := range df.series {
		iod.AddSeries(s, encio.SeriesMeta{
			Name: df.names[i],
		})
	}

	return iod
}

////////////////////////			CSV READER

// CsvReader reads CSV data into a DataFrame. Create one with ReadCsv,
// configure it with the Set methods, then call Read.
//
// Without a schema, the first rows decide the type of each column: Bool, Int64,
// Float64, Time or String. A date can be 2020-01-31, 01/31/2020, 31/01/2020, 01/31/20
// or 31/01/20, also with a time. All dates of a column have the same order. When no
// date shows which one, the month comes before the day.
type CsvReader struct {
	reader *encio.CsvReader
}

// ReadCsv creates a CSV reader with the given context.
func ReadCsv(ctx *enchanter.Context) *CsvReader {
	return &CsvReader{
		reader: encio.NewCsvReader(ctx),
	}
}

func (r *CsvReader) SetHeader(header bool) *CsvReader {
	r.reader = r.reader.SetHeader(header)
	return r
}

func (r *CsvReader) SetDelimiter(delimiter rune) *CsvReader {
	r.reader = r.reader.SetDelimiter(delimiter)
	return r
}

// SetGuessDataTypeLen sets how many rows decide the types of the columns when there
// is no schema. The default is 1000. A later cell that does not have the type of its
// column is an error, unless it is a null.
func (r *CsvReader) SetGuessDataTypeLen(guessDataTypeLen int) *CsvReader {
	r.reader = r.reader.SetGuessDataTypeLen(guessDataTypeLen)
	return r
}

func (r *CsvReader) SetRows(rows int) *CsvReader {
	r.reader = r.reader.SetRows(rows)
	return r
}

func (r *CsvReader) SetPath(path string) *CsvReader {
	r.reader = r.reader.SetPath(path)
	return r
}

// SetNullValues sets if bools, numbers and times can be null. The default is false,
// and a column of numbers with an empty cell is read as text. With true, an empty cell
// is null, and so is a text for a missing value, such as NA, null, unknown or -. The
// documentation of the CsvReader in the package io has the whole list. Any other text
// is data and does not become null. A text column has no nulls.
func (r *CsvReader) SetNullValues(nullValues bool) *CsvReader {
	r.reader = r.reader.SetNullValues(nullValues)
	return r
}

func (r *CsvReader) SetReader(reader io.Reader) *CsvReader {
	r.reader = r.reader.SetReader(reader)
	return r
}

// SetSchema sets the type of every column. Durations such as 1h30m0s are only read
// with a schema.
func (r *CsvReader) SetSchema(schema *meta.Schema) *CsvReader {
	r.reader = r.reader.SetSchema(schema)
	return r
}

func (r *CsvReader) SetContext(ctx *enchanter.Context) *CsvReader {
	r.reader = r.reader.SetContext(ctx)
	return r
}

func (r *CsvReader) Read() DataFrame {
	iod := r.reader.Read()
	return FromIoData(iod)
}

////////////////////////			CSV WRITER

// CsvWriter writes CSV data from a DataFrame. Create one with WriteCsv,
// configure it with the Set methods, then call Write.
type CsvWriter struct {
	writer *encio.CsvWriter
}

// WriteCsv starts a CSV write of the frame.
func (df DataFrame) WriteCsv() *CsvWriter {
	return &CsvWriter{
		writer: encio.NewCsvWriter().SetIoData(df.ToIoData()),
	}
}

func (w *CsvWriter) SetDelimiter(delimiter rune) *CsvWriter {
	w.writer = w.writer.SetDelimiter(delimiter)
	return w
}

func (w *CsvWriter) SetHeader(header bool) *CsvWriter {
	w.writer = w.writer.SetHeader(header)
	return w
}

func (w *CsvWriter) SetFormat(format bool) *CsvWriter {
	w.writer = w.writer.SetFormat(format)
	return w
}

func (w *CsvWriter) SetPath(path string) *CsvWriter {
	w.writer = w.writer.SetPath(path)
	return w
}

func (w *CsvWriter) SetNaText(naText string) *CsvWriter {
	w.writer = w.writer.SetNaText(naText)
	return w
}

// SetDateTimeFormat sets the format of all times. Without it, a column uses its
// own format (Times.SetTimeFormat) or the one of the context. When these are the
// default format, the times are written in UTC and with their fraction of a
// second.
func (w *CsvWriter) SetDateTimeFormat(dateTimeFormat string) *CsvWriter {
	w.writer = w.writer.SetDateTimeFormat(dateTimeFormat)
	return w
}

func (w *CsvWriter) SetEol(eol string) *CsvWriter {
	w.writer = w.writer.SetEol(eol)
	return w
}

func (w *CsvWriter) SetQuote(quote string) *CsvWriter {
	w.writer = w.writer.SetQuote(quote)
	return w
}

func (w *CsvWriter) SetQuoting(quoting encio.CsvQuotingType) *CsvWriter {
	w.writer = w.writer.SetQuoting(quoting)
	return w
}

func (w *CsvWriter) SetWriter(writer io.Writer) *CsvWriter {
	w.writer = w.writer.SetWriter(writer)
	return w
}

func (w *CsvWriter) Write() error {
	return w.writer.Write()
}

////////////////////////			JSON READER

// JsonReader reads JSON data into a DataFrame. Create one with ReadJson,
// configure it with the Set methods, then call Read. The format and the types are
// described on io.JsonReader.
type JsonReader struct {
	reader *encio.JsonReader
}

// ReadJson creates a JSON reader with the given context.
func ReadJson(ctx *enchanter.Context) *JsonReader {
	return &JsonReader{
		reader: encio.NewJsonReader(ctx),
	}
}

func (r *JsonReader) SetPath(path string) *JsonReader {
	r.reader = r.reader.SetPath(path)
	return r
}

func (r *JsonReader) SetReader(reader io.Reader) *JsonReader {
	r.reader = r.reader.SetReader(reader)
	return r
}

// SetSchema sets the type of every column, in the order of the file. Times and
// durations are only read with a schema. The rules are described on io.JsonReader.
func (r *JsonReader) SetSchema(schema *meta.Schema) *JsonReader {
	r.reader = r.reader.SetSchema(schema)
	return r
}

func (r *JsonReader) Read() DataFrame {
	iod := r.reader.Read()
	return FromIoData(iod)
}

////////////////////////			JSON WRITER

// JsonWriter writes JSON data from a DataFrame. Create one with WriteJson,
// configure it with the Set methods, then call Write. The format is described
// on io.JsonWriter.
type JsonWriter struct {
	writer *encio.JsonWriter
}

// WriteJson starts a JSON write of the frame.
func (df DataFrame) WriteJson() *JsonWriter {
	return &JsonWriter{
		writer: encio.NewJsonWriter().SetIoData(df.ToIoData()),
	}
}

func (w *JsonWriter) SetPath(path string) *JsonWriter {
	w.writer = w.writer.SetPath(path)
	return w
}

func (w *JsonWriter) SetNewLine(newLine string) *JsonWriter {
	w.writer = w.writer.SetNewLine(newLine)
	return w
}

func (w *JsonWriter) SetIndent(indent string) *JsonWriter {
	w.writer = w.writer.SetIndent(indent)
	return w
}

func (w *JsonWriter) SetWriter(writer io.Writer) *JsonWriter {
	w.writer = w.writer.SetWriter(writer)
	return w
}

func (w *JsonWriter) Write() error {
	return w.writer.Write()
}

////////////////////////			XPT READER

// XptReader reads XPT data into a DataFrame. Create one with ReadXpt,
// configure it with the Set methods, then call Read.
//
// It returns the first data set of the file. Numbers with the SAS format DATE
// are read as times.
type XptReader struct {
	reader *encio.XptReader
}

// ReadXpt creates a XPT reader with the given context.
func ReadXpt(ctx *enchanter.Context) *XptReader {
	return &XptReader{
		reader: encio.NewXptReader(ctx),
	}
}

func (r *XptReader) SetMaxObservations(maxObservations int) *XptReader {
	r.reader = r.reader.SetMaxObservations(maxObservations)
	return r
}

func (r *XptReader) SetVersion(version encio.XptVersionType) *XptReader {
	r.reader = r.reader.SetVersion(version)
	return r
}

func (r *XptReader) SetByteOrder(byteOrder binary.ByteOrder) *XptReader {
	r.reader = r.reader.SetByteOrder(byteOrder)
	return r
}

func (r *XptReader) SetPath(path string) *XptReader {
	r.reader = r.reader.SetPath(path)
	return r
}

func (r *XptReader) SetReader(reader io.Reader) *XptReader {
	r.reader = r.reader.SetReader(reader)
	return r
}

func (r *XptReader) Read() DataFrame {
	iod := r.reader.Read()
	return FromIoData(iod)
}

////////////////////////			SAS7BDAT READER

// Sas7bdatReader reads SAS7BDAT data into a DataFrame. Create one with ReadSas7bdat,
// configure it with the Set methods, then call Read.
type Sas7bdatReader struct {
	reader *encio.Sas7bdatReader
}

// ReadSas7bdat creates a SAS7BDAT reader with the given context.
func ReadSas7bdat(ctx *enchanter.Context) *Sas7bdatReader {
	return &Sas7bdatReader{
		reader: encio.NewSas7bdatReader(ctx),
	}
}

func (r *Sas7bdatReader) SetPath(path string) *Sas7bdatReader {
	r.reader = r.reader.SetPath(path)
	return r
}

func (r *Sas7bdatReader) SetReader(reader io.ReadSeeker) *Sas7bdatReader {
	r.reader = r.reader.SetReader(reader)
	return r
}

func (r *Sas7bdatReader) SetTrimStrings(trim bool) *Sas7bdatReader {
	r.reader = r.reader.SetTrimStrings(trim)
	return r
}

func (r *Sas7bdatReader) SetConvertDates(convert bool) *Sas7bdatReader {
	r.reader = r.reader.SetConvertDates(convert)
	return r
}

func (r *Sas7bdatReader) Read() DataFrame {
	iod := r.reader.Read()
	return FromIoData(iod)
}

////////////////////////			XPT WRITER

// XptWriter writes XPT data from a DataFrame. Create one with WriteXpt,
// configure it with the Set methods, then call Write.
//
// The file has the layout of the versions 5 and 6, also after SetVersion. It
// has 8 bytes for the name of a column. A longer name is cut.
type XptWriter struct {
	writer *encio.XptWriter
}

// WriteXpt starts a XPT write of the frame.
func (df DataFrame) WriteXpt() *XptWriter {
	return &XptWriter{
		writer: encio.NewXptWriter().SetIoData(df.ToIoData()),
	}
}

func (w *XptWriter) SetVersion(version encio.XptVersionType) *XptWriter {
	w.writer = w.writer.SetVersion(version)
	return w
}

func (w *XptWriter) SetByteOrder(byteOrder binary.ByteOrder) *XptWriter {
	w.writer = w.writer.SetByteOrder(byteOrder)
	return w
}

func (w *XptWriter) SetPath(path string) *XptWriter {
	w.writer = w.writer.SetPath(path)
	return w
}

func (w *XptWriter) SetWriter(writer io.Writer) *XptWriter {
	w.writer = w.writer.SetWriter(writer)
	return w
}

func (w *XptWriter) Write() error {
	return w.writer.Write()
}

////////////////////////			XLSX READER

// XlsxReader reads XLSX data into a DataFrame. Create one with ReadXlsx,
// configure it with the Set methods, then call Read.
//
// The frame has the values of the cells, not what a spreadsheet shows: 12.345 in a
// cell with the format 0.00 is 12.345. Dates are times, exact to the millisecond. A
// time of day without a date and a number of hours are text, such as 18:30:00.
type XlsxReader struct {
	reader *encio.XlsxReader
}

// ReadXlsx creates a XLSX reader with the given context.
func ReadXlsx(ctx *enchanter.Context) *XlsxReader {
	return &XlsxReader{
		reader: encio.NewXlsxReader(ctx),
	}
}

func (r *XlsxReader) SetPath(path string) *XlsxReader {
	r.reader = r.reader.SetPath(path)
	return r
}

func (r *XlsxReader) SetSheet(sheet string) *XlsxReader {
	r.reader = r.reader.SetSheet(sheet)
	return r
}

// SetHeader sets the row with the names of the columns. The first row is 0, which is
// the default. The rows above the header are not read.
func (r *XlsxReader) SetHeader(header int) *XlsxReader {
	r.reader = r.reader.SetHeader(header)
	return r
}

func (r *XlsxReader) SetRows(rows int) *XlsxReader {
	r.reader = r.reader.SetRows(rows)
	return r
}

// SetGuessDataTypeLen sets how many rows decide the types of the columns when there
// is no schema. The rules are those of CsvReader.
func (r *XlsxReader) SetGuessDataTypeLen(guessDataTypeLen int) *XlsxReader {
	r.reader = r.reader.SetGuessDataTypeLen(guessDataTypeLen)
	return r
}

// SetNullValues sets if bools, numbers and times can be null. The rules are those of
// CsvReader.
func (r *XlsxReader) SetNullValues(nullValues bool) *XlsxReader {
	r.reader = r.reader.SetNullValues(nullValues)
	return r
}

// SetSchema sets the type of every column.
func (r *XlsxReader) SetSchema(schema *meta.Schema) *XlsxReader {
	r.reader = r.reader.SetSchema(schema)
	return r
}

func (r *XlsxReader) Read() DataFrame {
	iod := r.reader.Read()
	return FromIoData(iod)
}

////////////////////////			XLSX WRITER

// XlsxWriter writes XLSX data from a DataFrame. Create one with WriteXlsx,
// configure it with the Set methods, then call Write.
//
// A time is written as a date of a spreadsheet, in UTC and with milliseconds. A time
// before 1900 is written as text, because Excel has no such dates. A duration is
// written as its number of nanoseconds. A NaN is written like a null.
type XlsxWriter struct {
	writer *encio.XlsxWriter
}

// WriteXlsx starts a XLSX write of the frame.
func (df DataFrame) WriteXlsx() *XlsxWriter {
	return &XlsxWriter{
		writer: encio.NewXlsxWriter().SetIoData(df.ToIoData()),
	}
}

func (w *XlsxWriter) SetPath(path string) *XlsxWriter {
	w.writer = w.writer.SetPath(path)
	return w
}

func (w *XlsxWriter) SetSheet(sheet string) *XlsxWriter {
	w.writer = w.writer.SetSheet(sheet)
	return w
}

func (w *XlsxWriter) SetNaText(naText string) *XlsxWriter {
	w.writer = w.writer.SetNaText(naText)
	return w
}

func (w *XlsxWriter) SetWriter(writer io.Writer) *XlsxWriter {
	w.writer = w.writer.SetWriter(writer)
	return w
}

func (w *XlsxWriter) Write() error {
	return w.writer.Write()
}

////////////////////////			HTML WRITER

// HtmlWriter writes HTML data from a DataFrame. Create one with WriteHtml,
// configure it with the Set methods, then call Write.
type HtmlWriter struct {
	writer *encio.HtmlWriter
}

// WriteHtml starts a HTML write of the frame.
func (df DataFrame) WriteHtml() *HtmlWriter {
	return &HtmlWriter{
		writer: encio.NewHtmlWriter().SetIoData(df.ToIoData()),
	}
}

func (w *HtmlWriter) SetPath(path string) *HtmlWriter {
	w.writer = w.writer.SetPath(path)
	return w
}

func (w *HtmlWriter) SetNaText(naText string) *HtmlWriter {
	w.writer = w.writer.SetNaText(naText)
	return w
}

func (w *HtmlWriter) SetNewLine(newLine string) *HtmlWriter {
	w.writer = w.writer.SetNewLine(newLine)
	return w
}

func (w *HtmlWriter) SetIndent(indent string) *HtmlWriter {
	w.writer = w.writer.SetIndent(indent)
	return w
}

func (w *HtmlWriter) SetWriter(writer io.Writer) *HtmlWriter {
	w.writer = w.writer.SetWriter(writer)
	return w
}

func (w *HtmlWriter) SetDatatables(datatables bool) *HtmlWriter {
	w.writer = w.writer.SetDatatables(datatables)
	return w
}

func (w *HtmlWriter) Write() error {
	return w.writer.Write()
}

////////////////////////			MARKDOWN WRITER

// MarkdownWriter writes Markdown data from a DataFrame. Create one with WriteMarkdown,
// configure it with the Set methods, then call Write.
//
// Every text is shown as it is. Characters that have a meaning in Markdown or HTML
// get a backslash.
type MarkdownWriter struct {
	writer *encio.MarkDownWriter
}

// WriteMarkdown starts a Markdown write of the frame.
func (df DataFrame) WriteMarkdown() *MarkdownWriter {
	return &MarkdownWriter{
		writer: encio.NewMarkDownWriter().SetIoData(df.ToIoData()),
	}
}

func (w *MarkdownWriter) SetHeader(header bool) *MarkdownWriter {
	w.writer = w.writer.SetHeader(header)
	return w
}

func (w *MarkdownWriter) SetIndex(index bool) *MarkdownWriter {
	w.writer = w.writer.SetIndex(index)
	return w
}

func (w *MarkdownWriter) SetPath(path string) *MarkdownWriter {
	w.writer = w.writer.SetPath(path)
	return w
}

func (w *MarkdownWriter) SetNaText(naText string) *MarkdownWriter {
	w.writer = w.writer.SetNaText(naText)
	return w
}

func (w *MarkdownWriter) SetWriter(writer io.Writer) *MarkdownWriter {
	w.writer = w.writer.SetWriter(writer)
	return w
}

func (w *MarkdownWriter) Write() error {
	return w.writer.Write()
}

////////////////////////			PARQUET READER

// ParquetReader reads Parquet data into a DataFrame. Create one with ReadParquet,
// configure it with the Set methods, then call Read.
type ParquetReader struct {
	reader *encio.ParquetReader
}

// ReadParquet creates a Parquet reader with the given context.
func ReadParquet(ctx *enchanter.Context) *ParquetReader {
	return &ParquetReader{
		reader: encio.NewParquetReader(ctx),
	}
}

func (r *ParquetReader) SetPath(path string) *ParquetReader {
	r.reader = r.reader.SetPath(path)
	return r
}

func (r *ParquetReader) Read() DataFrame {
	iod := r.reader.Read()
	return FromIoData(iod)
}

////////////////////////			PARQUET WRITER

// ParquetWriter writes Parquet data from a DataFrame. Create one with WriteParquet,
// configure it with the Set methods, then call Write.
//
// A column of Ints comes back as Int64s. Durations are an error, because Parquet has
// no type for them.
type ParquetWriter struct {
	writer *encio.ParquetWriter
}

// WriteParquet starts a Parquet write of the frame.
func (df DataFrame) WriteParquet() *ParquetWriter {
	return &ParquetWriter{
		writer: encio.NewParquetWriter().SetIoData(df.ToIoData()),
	}
}

func (w *ParquetWriter) SetPath(path string) *ParquetWriter {
	w.writer = w.writer.SetPath(path)
	return w
}

func (w *ParquetWriter) Write() error {
	return w.writer.Write()
}

////////////////////////			ARROW IPC READER

// ArrowIPCReader reads Arrow IPC data into a DataFrame. Create one with ReadArrowIPC,
// configure it with the Set methods, then call Read.
type ArrowIPCReader struct {
	reader *encio.ArrowIPCReader
}

// ReadArrowIPC creates a Arrow IPC reader with the given context.
func ReadArrowIPC(ctx *enchanter.Context) *ArrowIPCReader {
	return &ArrowIPCReader{
		reader: encio.NewArrowIPCReader(ctx),
	}
}

func (r *ArrowIPCReader) SetPath(path string) *ArrowIPCReader {
	r.reader = r.reader.SetPath(path)
	return r
}

func (r *ArrowIPCReader) Read() DataFrame {
	iod := r.reader.Read()
	return FromIoData(iod)
}

////////////////////////			ARROW IPC WRITER

// ArrowIPCWriter writes Arrow IPC data from a DataFrame. Create one with WriteArrowIPC,
// configure it with the Set methods, then call Write.
//
// A column of Ints comes back as Int64s.
type ArrowIPCWriter struct {
	writer *encio.ArrowIPCWriter
}

// WriteArrowIPC starts a Arrow IPC write of the frame.
func (df DataFrame) WriteArrowIPC() *ArrowIPCWriter {
	return &ArrowIPCWriter{
		writer: encio.NewArrowIPCWriter().SetIoData(df.ToIoData()),
	}
}

func (w *ArrowIPCWriter) SetPath(path string) *ArrowIPCWriter {
	w.writer = w.writer.SetPath(path)
	return w
}

func (w *ArrowIPCWriter) Write() error {
	return w.writer.Write()
}
