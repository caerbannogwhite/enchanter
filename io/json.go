package io

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"time"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/meta"
	"github.com/caerbannogwhite/enchanter/series"
)

// JsonReader reads the format that JsonWriter writes: an object for each
// column, with the row numbers as keys. All numbers are read as float64, and
// times and durations as text.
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

	token, err := tokens.Token()
	if err != nil || token != json.Delim('{') {
		return nil, nil, fmt.Errorf("readJson: invalid json, expected '{' at the beginning")
	}

	var names []string
	var _series []series.Series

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

		s, err := readJsonColumn(tokens, ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("readJson: column '%s': %w", names[len(names)-1], err)
		}
		_series = append(_series, s)
	}
}

// readJsonColumn reads the values of a column and the brace that ends it. The
// values are in row order, the row numbers in the file are not used.
func readJsonColumn(tokens *json.Decoder, ctx *enchanter.Context) (series.Series, error) {
	values := []any{}
	type_ := meta.NullType // until there is a value

	for tokens.More() {
		row := len(values)
		if _, err := tokens.Token(); err != nil {
			return nil, fmt.Errorf("row %d: %w", row, err)
		}
		value, err := tokens.Token()
		if err != nil {
			return nil, fmt.Errorf("row %d: %w", row, err)
		}

		valueType := type_
		switch value.(type) {
		case nil:
		case bool:
			valueType = meta.BoolType
		case float64:
			valueType = meta.Float64Type
		case string:
			valueType = meta.StringType
		default:
			return nil, fmt.Errorf("row %d: lists and objects are not supported", row)
		}
		if type_ == meta.NullType {
			type_ = valueType
		} else if type_ != valueType {
			return nil, fmt.Errorf("row %d: expected a value of type %s, got %v", row, type_, value)
		}
		values = append(values, value)
	}
	if _, err := tokens.Token(); err != nil {
		return nil, err
	}

	switch type_ {
	case meta.BoolType:
		data, nulls := splitNulls[bool](values)
		return series.NewSeriesBool(data, nulls, false, ctx), nil
	case meta.Float64Type:
		data, nulls := splitNulls[float64](values)
		return series.NewSeriesFloat64(data, nulls, false, ctx), nil
	case meta.StringType:
		data, nulls := splitNulls[string](values)
		return series.NewSeriesString(data, nulls, false, ctx), nil
	default:
		return series.NewSeriesNA(len(values), ctx), nil
	}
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
// written as null. JSON has no infinity, so a column that holds one is an error.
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
func (w *JsonWriter) Write() (err error) {
	if w.ioData == nil {
		return fmt.Errorf("writeJson: no ioData specified")
	}

	if w.ioData.Error != nil {
		return w.ioData.Error
	}

	columns := make([]func(i int) any, len(w.ioData.Series))
	for j, s := range w.ioData.Series {
		if columns[j], err = jsonValues(s); err != nil {
			return fmt.Errorf("writeJson: column '%s': %w", w.ioData.SeriesMeta[j].Name, err)
		}
	}

	if w.path != "" {
		file, openErr := os.Create(w.path)
		if openErr != nil {
			return openErr
		}
		defer func() {
			if cerr := file.Close(); err == nil {
				err = cerr
			}
		}()
		w.writer = file
	}

	if w.writer == nil {
		return fmt.Errorf("writeJson: no writer specified")
	}

	return w.writeJson(columns)
}

// jsonValues returns a function that gives the value to write for an element
// that is not null.
func jsonValues(s series.Series) (func(i int) any, error) {
	switch s := s.(type) {
	case series.Bools, series.Ints, series.Int64s, series.Strings, series.NAs:
		return s.Get, nil

	case series.Float64s:
		data := s.Float64s()
		for i, v := range data {
			if math.IsInf(v, 0) && !s.IsNull(i) {
				return nil, fmt.Errorf("row %d: JSON has no value for %v", i, v)
			}
		}
		return func(i int) any {
			if math.IsNaN(data[i]) {
				return nil
			}
			return data[i]
		}, nil

	case series.Times:
		data := s.Times()
		return func(i int) any { return data[i].Format(time.RFC3339Nano) }, nil

	case series.Durations:
		data := s.Durations()
		return func(i int) any { return data[i].String() }, nil

	default:
		return nil, fmt.Errorf("the type %s is not supported", s.Type())
	}
}

func (w *JsonWriter) writeJson(columns []func(i int) any) error {
	// A bufio.Writer keeps its first error, and Flush returns it.
	out := bufio.NewWriter(w.writer)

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
		return bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	}

	out.WriteString("{" + w.newLine)
	for j, s := range w.ioData.Series {
		out.WriteString(w.indent)
		out.Write(text(w.ioData.SeriesMeta[j].Name))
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
