package io

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/meta"
	"github.com/caerbannogwhite/enchanter/series"
)

// JsonReader reads the format that JsonWriter writes: an object for each
// column, with the row numbers as keys.
//
// Without a schema, the values decide the type of a column. Whole numbers are read
// as Int64. The column is Float64 as soon as a number has a decimal point or an
// exponent, as in 1.0 and 1e3, or is -0. When all numbers are whole and one does not
// fit in an int64, the column is read as text, as in CSV files. Times and durations
// are read as text.
//
// The keys of the rows can be any text. The rows keep the order of the file. All
// columns must have the same keys in the same order.
type JsonReader struct {
	path   string
	reader io.Reader
	schema *meta.Schema
	ctx    *enchanter.Context
}

func NewJsonReader(ctx *enchanter.Context) *JsonReader {
	return &JsonReader{
		path:   "",
		reader: nil,
		schema: nil,
		ctx:    ctx,
	}
}

func (r *JsonReader) SetPath(path string) *JsonReader {
	r.path = path
	return r
}

func (r *JsonReader) SetReader(reader io.Reader) *JsonReader {
	r.reader = reader
	return r
}

// SetSchema sets the type of every column, in the order of the file. A value is read
// as the same text in a CSV file: both 5 and "5" are a number in a column of numbers
// and the text 5 in a String column. A value that is not of the type is an error.
//
// 1.0 is also a whole number. Times can have the format that JsonWriter writes, as in
// 2020-01-31T10:30:00Z. They are read in UTC.
func (r *JsonReader) SetSchema(schema *meta.Schema) *JsonReader {
	r.schema = schema
	return r
}

func (r *JsonReader) Read() *IoData {
	if r.path != "" {
		file, err := os.OpenFile(r.path, os.O_RDONLY, 0666)
		if err != nil {
			return &IoData{Error: err}
		}
		defer file.Close()
		r.reader = file
	}

	if r.reader == nil {
		return &IoData{Error: fmt.Errorf("JsonReader: no reader specified")}
	}

	if r.ctx == nil {
		return &IoData{Error: fmt.Errorf("JsonReader: no context specified")}
	}

	names, series, err := readJson(r.reader, r.schema, r.ctx)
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
		iod.AddSeries(series[i], SeriesMeta{
			Name: name,
		})
	}

	return &iod
}

func readJson(reader io.Reader, schema *meta.Schema, ctx *enchanter.Context) ([]string, []series.Series, error) {

	tokens := json.NewDecoder(reader)
	tokens.UseNumber() // a float64 does not have every whole number above 2^53

	token, err := tokens.Token()
	if err != nil || token != json.Delim('{') {
		return nil, nil, fmt.Errorf("readJson: invalid json, expected '{' at the beginning")
	}

	var names []string
	var _series []series.Series
	var rows []string // the keys of the rows

	var types []meta.BaseType
	var tg typeGuesser
	if schema != nil {
		types, tg = schema.GetDataTypes(), newTypeGuesser(false)
	}

	// read by column
	for {

		// read column name or end of json
		token, err := tokens.Token()
		if err != nil {
			return nil, nil, fmt.Errorf("readJson: invalid json, expected column name or '}'")
		}

		switch t := token.(type) {
		case json.Delim:
			if t == json.Delim('}') {
				if _, err := tokens.Token(); err != io.EOF {
					return nil, nil, fmt.Errorf("readJson: invalid json, expected nothing after the '}' that ends the columns")
				}
				if schema != nil && len(types) != len(names) {
					return nil, nil, fmt.Errorf("readJson: the schema has %d columns, the data has %d", len(types), len(names))
				}
				return names, _series, nil
			} else {
				return nil, nil, fmt.Errorf("readJson: invalid json, expected column name or '}'")
			}

		case string:
			names = append(names, t)

		default:
			return nil, nil, fmt.Errorf("readJson: invalid json, expected column name or '}'")
		}

		// read the column
		token, err = tokens.Token()
		if err != nil || token != json.Delim('{') {
			return nil, nil, fmt.Errorf("readJson: invalid json, column '%s': expected '{', got '%v'", names[len(names)-1], token)
		}

		var cells column // nil without a schema
		if schema != nil {
			if len(names) > len(types) {
				return nil, nil, fmt.Errorf("readJson: the schema has %d columns, the data has more", len(types))
			}
			if cells = tg.newJsonColumn(types[len(names)-1], ctx); cells == nil {
				return nil, nil, fmt.Errorf("readJson: column '%s': the schema has the type %v, which is not supported", names[len(names)-1], types[len(names)-1])
			}
		}

		var s series.Series
		s, rows, err = readJsonColumn(tokens, rows, cells, ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("readJson: column '%s': %w", names[len(names)-1], err)
		}
		_series = append(_series, s)
	}
}

// readJsonColumn reads the values of a column and the brace that ends it. rows has
// the keys that the column must have. It is nil for the first column, whose keys
// are returned. cells is an empty column of the type in the schema, or nil when the
// values decide the type.
func readJsonColumn(tokens *json.Decoder, rows []string, cells column, ctx *enchanter.Context) (series.Series, []string, error) {
	values := []any{}
	kind := "" // what the values are: bool, number or text. Nulls have no kind.

	first := rows == nil
	if first {
		rows = []string{}
	}

	for tokens.More() {
		row := len(values)
		key, err := tokens.Token()
		if err != nil {
			return nil, nil, fmt.Errorf("row %d: %w", row, err)
		}
		if first {
			rows = append(rows, key.(string))
		} else if row == len(rows) {
			return nil, nil, fmt.Errorf("row %d: the first column has only %d rows", row, len(rows))
		} else if key != rows[row] {
			return nil, nil, fmt.Errorf("row %d: the key is %q, in the first column it is %q", row, key, rows[row])
		}
		value, err := tokens.Token()
		if err != nil {
			return nil, nil, fmt.Errorf("row %d: %w", row, err)
		}

		valueKind := kind
		switch value.(type) {
		case nil:
		case bool:
			valueKind = "bool"
		case json.Number:
			valueKind = "number"
		case string:
			valueKind = "text"
		default:
			return nil, nil, fmt.Errorf("row %d: lists and objects are not supported", row)
		}
		if kind == "" {
			kind = valueKind
		} else if kind != valueKind && cells == nil {
			if text, ok := value.(string); ok {
				value = strconv.Quote(text)
			}
			return nil, nil, fmt.Errorf("row %d: expected a %s, got %v", row, kind, value)
		}
		values = append(values, value)
	}
	if _, err := tokens.Token(); err != nil {
		return nil, nil, err
	}
	if len(values) != len(rows) {
		return nil, nil, fmt.Errorf("the column has %d rows, the first one has %d", len(values), len(rows))
	}

	if cells != nil {
		for row, value := range values {
			if value == nil {
				cells.addNull()
			} else if err := cells.add(jsonText(value)); err != nil {
				return nil, nil, fmt.Errorf("row %d: %w", row, err)
			}
		}
		s, err := cells.series(ctx)
		return s, rows, err
	}

	switch kind {
	case "bool":
		data, nulls := splitNulls[bool](values)
		return series.NewSeriesBool(data, nulls, false, ctx), rows, nil
	case "number":
		s, err := jsonNumbers(values, ctx)
		return s, rows, err
	case "text":
		data, nulls := splitNulls[string](values)
		return series.NewSeriesString(data, nulls, false, ctx), rows, nil
	default:
		return series.NewSeriesNA(len(values), ctx), rows, nil
	}
}

// jsonText returns the text of a bool, a number or a text.
func jsonText(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case json.Number:
		return string(v)
	default:
		return fmt.Sprint(v)
	}
}

// newJsonColumn returns an empty column of the given type, or nil when the reader does
// not support the type. It reads the texts that JsonReader.SetSchema describes.
func (tg *typeGuesser) newJsonColumn(t meta.BaseType, ctx *enchanter.Context) column {
	switch c := tg.newColumn(t, ctx).(type) {
	case *cells[int, series.Ints]:
		parse := c.parse
		c.parse = func(text string) (int, error) { return parse(strings.TrimSuffix(text, ".0")) }
		return c
	case *cells[int64, series.Int64s]:
		parse := c.parse
		c.parse = func(text string) (int64, error) { return parse(strings.TrimSuffix(text, ".0")) }
		return c
	case *timeCells:
		parse := c.parse
		c.parse = func(text string) (time.Time, error) {
			if t, err := time.Parse(time.RFC3339, text); err == nil {
				return t.UTC(), nil
			}
			return parse(strings.Replace(text, "T", " ", 1)) // 2020-01-31T10:30:00 has no time zone
		}
		return c
	default:
		return c
	}
}

// jsonNumbers returns a column of numbers with the type that JsonReader describes.
func jsonNumbers(values []any, ctx *enchanter.Context) (series.Series, error) {
	numbers, nulls := splitNulls[json.Number](values)

	isFloat := func(n json.Number) bool {
		return strings.ContainsAny(string(n), ".eE") || n == "-0" // only floats have a negative zero
	}
	if slices.ContainsFunc(numbers, isFloat) {
		data, err := parseNumbers(numbers, nulls, json.Number.Float64)
		if err != nil {
			return nil, err
		}
		return series.NewSeriesFloat64(data, nulls, false, ctx), nil
	}

	if data, err := parseNumbers(numbers, nulls, json.Number.Int64); err == nil {
		return series.NewSeriesInt64(data, nulls, false, ctx), nil
	}

	texts := make([]string, len(numbers))
	for i, n := range numbers {
		texts[i] = string(n)
	}
	return series.NewSeriesString(texts, nulls, false, ctx), nil
}

// parseNumbers parses the numbers that are not null.
func parseNumbers[T any](numbers []json.Number, nulls []bool, parse func(json.Number) (T, error)) ([]T, error) {
	data := make([]T, len(numbers))
	for i, n := range numbers {
		if nulls != nil && nulls[i] {
			continue
		}
		var err error
		if data[i], err = parse(n); err != nil {
			return nil, fmt.Errorf("row %d: %w", i, err)
		}
	}
	return data, nil
}

// splitNulls returns the values as elements of type T and a null mask, which is
// nil when no value is nil.
func splitNulls[T any](values []any) (data []T, nulls []bool) {
	data = make([]T, len(values))
	for i, v := range values {
		if v != nil {
			data[i] = v.(T)
			continue
		}
		if nulls == nil {
			nulls = make([]bool, len(values))
		}
		nulls[i] = true
	}
	return data, nulls
}

// JsonWriter writes an object for each column, with the row numbers as keys:
//
//	{"name": {"0": "a", "1": null}}
//
// Times are written in the RFC 3339 format and durations as in "1h30m0s". NaN is
// written as null. The float 1 is written as 1.0, so JsonReader does not read it as
// a whole number.
//
// Data that the file cannot hold is an error: an infinity, text that is not valid
// UTF-8, a year before 0 or after 9999, and two columns with the same name.
type JsonWriter struct {
	path    string
	newLine string
	indent  string
	writer  io.Writer
	ioData  *IoData
}

func NewJsonWriter() *JsonWriter {
	return &JsonWriter{
		path:    "",
		newLine: "\n",
		indent:  "\t",
		writer:  nil,
		ioData:  nil,
	}
}

func (w *JsonWriter) SetPath(path string) *JsonWriter {
	w.path = path
	return w
}

func (w *JsonWriter) SetNewLine(newLine string) *JsonWriter {
	w.newLine = newLine
	return w
}

func (w *JsonWriter) SetIndent(indent string) *JsonWriter {
	w.indent = indent
	return w
}

func (w *JsonWriter) SetWriter(writer io.Writer) *JsonWriter {
	w.writer = writer
	return w
}

func (w *JsonWriter) SetIoData(ioData *IoData) *JsonWriter {
	w.ioData = ioData
	return w
}

// Write writes the data. It checks the data first, so a file is not replaced
// when there is an error in it.
func (w *JsonWriter) Write() error {
	if w.ioData == nil {
		return fmt.Errorf("writeJson: no ioData specified")
	}

	if w.ioData.Error != nil {
		return w.ioData.Error
	}

	if err := w.ioData.checkUtf8(); err != nil {
		return fmt.Errorf("writeJson: %w", err)
	}

	columns := make([]func(i int) any, len(w.ioData.Series))
	names := map[string]bool{}
	for j, s := range w.ioData.Series {
		name := w.ioData.nameAt(j)
		if names[name] {
			return fmt.Errorf("writeJson: there is more than one column '%s', a reader would keep only one of them", name)
		}
		names[name] = true

		var err error
		if columns[j], err = jsonValues(s); err != nil {
			return fmt.Errorf("writeJson: column '%s': %w", name, err)
		}
	}

	return writeOutput("writeJson", w.path, w.writer, func(out io.Writer) error { return w.writeJson(out, columns) })
}

// jsonValues returns a function that gives the value to write for an element
// that is not null.
func jsonValues(s series.Series) (func(i int) any, error) {
	switch s := s.(type) {
	case series.Bools, series.Ints, series.Int64s, series.Strings, series.NAs:
		return s.Get, nil

	case series.Float64s:
		if err := checkFinite(s); err != nil {
			return nil, err
		}
		data := s.Float64s()
		return func(i int) any {
			if math.IsNaN(data[i]) {
				return nil
			}
			return data[i]
		}, nil

	case series.Times:
		if err := checkYears(s, rfc3339Zone, 0, 9999); err != nil {
			return nil, err
		}
		data := s.Times()
		return func(i int) any { return rfc3339Zone(data[i]).Format(time.RFC3339Nano) }, nil

	case series.Durations:
		data := s.Durations()
		return func(i int) any { return data[i].String() }, nil

	default:
		return nil, fmt.Errorf("the type %s is not supported", s.Type())
	}
}

// rfc3339Zone returns the time in UTC when the RFC 3339 format has no way to write
// its offset from UTC. The offset can only have hours, up to 23, and minutes.
func rfc3339Zone(t time.Time) time.Time {
	if _, offset := t.Zone(); offset%60 != 0 || offset <= -24*60*60 || offset >= 24*60*60 {
		return t.UTC()
	}
	return t
}

func (w *JsonWriter) writeJson(writer io.Writer, columns []func(i int) any) error {
	// A bufio.Writer keeps its first error, and Flush returns it.
	out := bufio.NewWriter(writer)

	// text returns v in JSON. Encode ends it with a line break.
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	var encodeErr error
	text := func(v any) []byte {
		buf.Reset()
		if err := encoder.Encode(v); err != nil && encodeErr == nil {
			encodeErr = err
		}
		b := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
		if _, isFloat := v.(float64); isFloat && !bytes.ContainsAny(b, ".e") {
			b = append(b, ".0"...)
		}
		return b
	}

	out.WriteString("{" + w.newLine)
	for j, s := range w.ioData.Series {
		out.WriteString(w.indent)
		out.Write(text(w.ioData.nameAt(j)))
		out.WriteString(": {" + w.newLine)

		for i := 0; i < s.Len(); i++ {
			var v any
			if !s.IsNull(i) {
				v = columns[j](i)
			}
			fmt.Fprintf(out, "%s%s\"%d\": ", w.indent, w.indent, i)
			out.Write(text(v))
			if i < s.Len()-1 {
				out.WriteString(",")
			}
			out.WriteString(w.newLine)
		}

		out.WriteString(w.indent + "}")
		if j < len(w.ioData.Series)-1 {
			out.WriteString(",")
		}
		out.WriteString(w.newLine)
	}
	out.WriteString("}" + w.newLine)

	if err := out.Flush(); err != nil {
		return err
	}
	return encodeErr
}
