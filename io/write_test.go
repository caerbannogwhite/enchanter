package io

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/caerbannogwhite/enchanter/series"
)

// failingWriter fails every write, standing in for a full disk or a
// disconnected network share.
type failingWriter struct{ err error }

func (f *failingWriter) Write(p []byte) (int, error) { return 0, f.err }

func oneCellIoData() *IoData {
	iod := NewIoData(ctx)
	iod.AddSeries(series.NewSeriesString([]string{"fresh"}, nil, false, ctx), SeriesMeta{Name: "value"})
	return iod
}

// The CSV writer used to discard the error from every write, so a write that
// never reached the destination was reported as a success.
func Test_IoCsv_WriteReportsWriteErrors(t *testing.T) {
	want := errors.New("no space left on device")

	err := oneCellIoData().ToCsv().SetWriter(&failingWriter{err: want}).Write()
	if err == nil {
		t.Fatal("expected an error when every write fails, got nil")
	}
	if !errors.Is(err, want) {
		t.Fatalf("expected the underlying write error, got %v", err)
	}
}

// A configuration error must be caught before the destination is opened:
// opening truncates, so validating late would destroy the previous contents
// on behalf of a write that could never succeed.
func Test_IoCsv_InvalidQuotingLeavesFileUntouched(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keep.csv")
	original := "irreplaceable,production,data\n1,2,3\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}

	err := oneCellIoData().ToCsv().SetPath(path).SetQuoting(CsvQuotingType(99)).Write()
	if err == nil {
		t.Fatal("expected an error for an invalid quoting type, got nil")
	}

	got, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != original {
		t.Fatalf("file was modified despite the error:\n got %q\nwant %q", got, original)
	}
}

// limitedWriter has space for a number of bytes, like a disk that is almost full.
type limitedWriter struct{ space int }

var errNoSpace = errors.New("no space left on device")

func (w *limitedWriter) Write(p []byte) (int, error) {
	if n := w.space; n < len(p) {
		w.space = 0
		return n, errNoSpace
	}
	w.space -= len(p)
	return len(p), nil
}

// When a part of the file is not written, Write returns an error, whichever part it
// is. The Parquet library does not return the errors of the end of the file. A file
// that nobody can read was reported as a success.
func Test_IoWriters_NoSpace(t *testing.T) {
	for _, rows := range []int{3, 3000} { // less and more than a buffer can hold
		ints, texts := make([]int64, rows), make([]string, rows)
		for i := range ints {
			ints[i] = int64(i * i * 7919)
			texts[i] = strconv.Itoa(i * 104729 % 65537)
		}
		iod := NewIoData(ctx)
		iod.AddSeries(series.NewSeriesInt64(ints, nil, false, ctx), SeriesMeta{Name: "ints"})
		iod.AddSeries(series.NewSeriesString(texts, nil, false, ctx), SeriesMeta{Name: "texts"})
		rec, err := iod.arrowRecord()
		if err != nil {
			t.Fatal(err)
		}
		defer rec.Release()

		for name, write := range map[string]func(w io.Writer) error{
			"csv":      func(w io.Writer) error { return iod.ToCsv().SetWriter(w).Write() },
			"json":     func(w io.Writer) error { return iod.ToJson().SetWriter(w).Write() },
			"xpt":      func(w io.Writer) error { return iod.ToXpt().SetWriter(w).Write() },
			"xlsx":     func(w io.Writer) error { return iod.ToXlsx().SetWriter(w).Write() },
			"html":     func(w io.Writer) error { return iod.ToHtml().SetWriter(w).Write() },
			"markdown": func(w io.Writer) error { return iod.ToMarkdown().SetWriter(w).Write() },
			// These two only have SetPath. Test_IoWriters_FullDevice has the path.
			"parquet": func(w io.Writer) error {
				return writeOutput("", "", w, func(out io.Writer) error { return writeRecordAsParquet(rec, out) })
			},
			"arrow": func(w io.Writer) error {
				return writeOutput("", "", w, func(out io.Writer) error { return writeRecordAsArrowIPC(rec, ctx.Allocator, out) })
			},
		} {
			var all bytes.Buffer
			if err := write(&all); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			size := all.Len()
			if name == "xlsx" {
				size -= 100 // the size of a ZIP file depends on the order of its parts
			}
			for space := 0; space < size; space += 1 + size/20 {
				if err := write(&limitedWriter{space}); !errors.Is(err, errNoSpace) {
					t.Errorf("%s, %d rows, space for %d of %d bytes: expected the error of the output, got %v", name, rows, space, size, err)
					break
				}
			}
			if err := write(&limitedWriter{size - 1}); !errors.Is(err, errNoSpace) {
				t.Errorf("%s, %d rows, one byte does not fit: expected the error of the output, got %v", name, rows, err)
			}
		}
	}
}

// The same with a path. /dev/full is a file of Linux that is always full.
func Test_IoWriters_FullDevice(t *testing.T) {
	const path = "/dev/full"
	if _, err := os.Stat(path); err != nil {
		t.Skip(err)
	}
	for name, write := range pathWriters {
		if err := write(oneCellIoData(), path); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

// A writer without a path and without a writer is an error.
func Test_IoWriters_NoOutput(t *testing.T) {
	for name, write := range pathWriters {
		if err := write(oneCellIoData(), ""); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

// failingCloser takes all data, and fails when it is closed.
type failingCloser struct {
	bytes.Buffer
	err error
}

func (f *failingCloser) Close() error { return f.err }

// Some file systems report a problem only when the file is closed.
func Test_IoWriters_CloseError(t *testing.T) {
	text := func(out io.Writer) error { _, err := io.WriteString(out, "text"); return err }
	file := &failingCloser{err: errNoSpace}
	if err := writeAndClose(file, text); err != errNoSpace || file.String() != "text" {
		t.Errorf("expected the text and the error of Close, got %q and %v", file.String(), err)
	}

	// The first error counts.
	want := errors.New("first")
	if err := writeAndClose(file, func(io.Writer) error { return want }); err != want {
		t.Errorf("expected the error of the write function, got %v", err)
	}
}

// pathWriters has the writers of all formats.
var pathWriters = map[string]func(iod *IoData, path string) error{
	"csv":      func(iod *IoData, p string) error { return iod.ToCsv().SetPath(p).Write() },
	"json":     func(iod *IoData, p string) error { return iod.ToJson().SetPath(p).Write() },
	"xpt":      func(iod *IoData, p string) error { return iod.ToXpt().SetPath(p).Write() },
	"xlsx":     func(iod *IoData, p string) error { return iod.ToXlsx().SetPath(p).SetSheet("s").Write() },
	"html":     func(iod *IoData, p string) error { return iod.ToHtml().SetPath(p).Write() },
	"markdown": func(iod *IoData, p string) error { return iod.ToMarkdown().SetPath(p).Write() },
	"parquet":  func(iod *IoData, p string) error { return iod.ToParquet().SetPath(p).Write() },
	"arrow":    func(iod *IoData, p string) error { return iod.ToArrowIPC().SetPath(p).Write() },
}

// Every writer that takes a path must truncate: writing a small dataset over a
// larger file previously left the tail of the old one in place, which is
// invalid output for each of these formats.
func Test_IoWriters_TruncateOnOverwrite(t *testing.T) {
	const staleMarker = "STALE-MUST-NOT-SURVIVE"
	stale := []byte(strings.Repeat(staleMarker+"\n", 512))

	writers := []struct {
		name  string
		ext   string
		write func(iod *IoData, path string) error
	}{
		{"csv", ".csv", func(iod *IoData, p string) error {
			return iod.ToCsv().SetPath(p).SetEol("\n").Write()
		}},
		{"json", ".json", func(iod *IoData, p string) error {
			return iod.ToJson().SetPath(p).Write()
		}},
		{"markdown", ".md", func(iod *IoData, p string) error {
			return iod.ToMarkdown().SetPath(p).Write()
		}},
		{"html", ".html", func(iod *IoData, p string) error {
			return iod.ToHtml().SetPath(p).Write()
		}},
	}

	for _, w := range writers {
		t.Run(w.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "out"+w.ext)
			if err := os.WriteFile(path, stale, 0600); err != nil {
				t.Fatal(err)
			}

			if err := w.write(oneCellIoData(), path); err != nil {
				t.Fatalf("write: %v", err)
			}

			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(got), staleMarker) {
				t.Fatalf("previous contents survived the overwrite: %q", truncateForMsg(string(got)))
			}
			if len(got) >= len(stale) {
				t.Fatalf("file was not truncated: %d bytes written over %d", len(got), len(stale))
			}
		})
	}
}

// Data that carries an error is not written. A DataFrame has an error after a failed
// step, such as Select with a misspelled name, and still has the columns from before
// that step. These were written, and Write reported a success. After a failed read the
// file was replaced by an empty one.
func Test_IoWriters_RefuseDataWithAnError(t *testing.T) {
	want := errors.New("column not found")
	const original = "previous contents"

	for name, write := range pathWriters {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "keep")
			if err := os.WriteFile(path, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}

			iod := oneCellIoData()
			iod.Error = want
			if err := write(iod, path); !errors.Is(err, want) {
				t.Errorf("expected the error %q, got %v", want, err)
			}

			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != original {
				t.Errorf("the file was replaced by %d other bytes", len(got))
			}
		})
	}
}

// written returns the file that a writer makes, or its error.
func written(t *testing.T, format string, iod *IoData) (string, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file")
	if err := pathWriters[format](iod, path); err != nil {
		return "", err
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content), nil
}

// The text under a null does not matter. There can be no text at all, which was a crash in
// the writers that only take valid UTF-8.
func Test_IoWriters_TextUnderANull(t *testing.T) {
	a, nulls := ctx.StringPool.Put("a"), []bool{false, true, false}
	for format := range pathWriters {
		iod := NewIoData(ctx)
		iod.AddSeries(series.NewSeriesString([]string{"a", "b", "a"}, nulls, false, ctx), SeriesMeta{Name: "x"})
		want, _ := written(t, format, iod)
		for name, hidden := range map[string]*string{"no text": nil, "invalid UTF-8": ctx.StringPool.Put("caf\xe9")} {
			iod := NewIoData(ctx)
			iod.AddSeries(series.NewSeriesStringFromPtrs([]*string{a, hidden, a}, nulls, false, ctx), SeriesMeta{Name: "x"})
			if got, err := written(t, format, iod); err != nil || len(got) != len(want) {
				t.Errorf("%s, %s: expected a file with %d bytes, got %d, %v", format, name, len(want), len(got), err)
			}
		}
	}
}

// A column without metadata is a column without a name. The JSON writer crashed, and in
// the other text formats the first line had no cell for the column.
func Test_IoWriters_ColumnsWithoutMetadata(t *testing.T) {
	for format := range pathWriters {
		for columns := 1; columns < 3; columns++ {
			without, with := NewIoData(ctx), NewIoData(ctx)
			for i := 0; i < columns; i++ {
				s := series.NewSeriesInt64([]int64{1, 2}, nil, false, ctx)
				without.Series = append(without.Series, s)
				with.AddSeries(s, SeriesMeta{})
			}
			got, gotErr := written(t, format, without)
			want, wantErr := written(t, format, with)
			if fmt.Sprint(gotErr) != fmt.Sprint(wantErr) || len(got) != len(want) {
				t.Errorf("%s, %d columns: expected %q, %v, got %q, %v", format, columns, truncateForMsg(want), wantErr, truncateForMsg(got), gotErr)
			}
		}
	}
}

// A writer returns an error for data that its format cannot hold. The error says
// where the problem is, and the file keeps its contents.
func Test_IoWriters_DataThatDoesNotFit(t *testing.T) {
	const original = "previous contents"
	const latin1 = "caf\xe9" // the last byte is not valid UTF-8

	good := series.NewSeriesInt64([]int64{1, 2, 3}, nil, false, ctx)
	text := func(texts ...string) series.Series { return series.NewSeriesString(texts, nil, false, ctx) }
	times := func(year int) series.Series {
		day := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
		return series.NewSeriesTime([]time.Time{day, time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC), day}, nil, false, ctx)
	}

	// The zone decides whether the year of these times has five digits.
	newYear := time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
	before := newYear.Add(-time.Minute).In(time.FixedZone("", 3600)) // 9999 in UTC
	after := newYear.Add(time.Minute).In(time.FixedZone("", -3600))  // 10000 in UTC
	one := func(v time.Time) series.Series {
		return series.NewSeriesTime([]time.Time{newYear, v, newYear}, []bool{true, false, true}, false, ctx)
	}

	for _, c := range []struct {
		format string
		data   string
		name   string // of the second column, the first one is called good
		column series.Series
		want   []string // parts of the error
	}{
		{"json", "text that is not UTF-8", "bad", text("a", "b", latin1), []string{"'bad'", "row 2"}},
		{"json", "a name that is not UTF-8", latin1, text("a", "b", "c"), []string{`"caf\xe9"`}},
		{"json", "two columns with one name", "good", good, []string{"'good'"}},
		{"json", "a year with five digits", "bad", times(10000), []string{"'bad'", "row 1", "10000"}},
		{"json", "a negative year", "bad", times(-1), []string{"'bad'", "row 1", "-1"}},
		{"json", "a year with five digits in its zone", "bad", one(before), []string{"'bad'", "row 1", "10000"}},
		{"json", "infinity", "bad", series.NewSeriesFloat64([]float64{1, 2, math.Inf(-1)}, nil, false, ctx), []string{"'bad'", "row 2"}},

		{"parquet", "text that is not UTF-8", "bad", text("a", "b", latin1), []string{"'bad'", "row 2"}},
		{"parquet", "a name that is not UTF-8", latin1, text("a", "b", "c"), []string{`"caf\xe9"`}},
		{"parquet", "a year that does not fit in microseconds", "bad", times(400000), []string{"'bad'", "row 1", "400000"}},
		{"parquet", "durations", "bad", series.NewSeriesDuration(make([]time.Duration, 3), nil, false, ctx), []string{"'bad'"}},

		{"xlsx", "text that is not UTF-8", "bad", text("a", "b", latin1), []string{"'bad'", "row 2"}},
		{"xlsx", "a name that is not UTF-8", latin1, text("a", "b", "c"), []string{`"caf\xe9"`}},
		{"xlsx", "text with a control character", "bad", text("a", "b\x1f", "c"), []string{"'bad'", "row 1", `"b\x1f"`}},
		{"xlsx", "text with U+FFFF", "bad", text("a", "b", "\uffff"), []string{"'bad'", "row 2"}},
		{"xlsx", "a name with a control character", "b\x00d", text("a", "b", "c"), []string{`"b\x00d"`}},
		{"xlsx", "a year with five digits", "bad", times(10000), []string{"'bad'", "row 1", "10000"}},
		{"xlsx", "a negative year", "bad", times(-1), []string{"'bad'", "row 1", "-1"}},
		{"xlsx", "a year with five digits in UTC", "bad", one(after), []string{"'bad'", "row 1", "10000"}},
		{"xlsx", "infinity", "bad", series.NewSeriesFloat64([]float64{1, 2, math.Inf(1)}, nil, false, ctx), []string{"'bad'", "row 2"}},

		{"xlsx", "a long text", "bad", text("a", strings.Repeat("x", 32768), "c"), []string{"'bad'", "row 1", "32767"}},
		{"xlsx", "a long text with characters that count twice", "bad", text("a", strings.Repeat("😀", 16384), "c"), []string{"'bad'", "row 1", "32767"}},
		{"xlsx", "a long name", strings.Repeat("é", 32768), good, []string{"éé", "32767"}},

		{"xpt", "a name that only has one more space", "good ", good, []string{"'good'", "'good '"}},

		{"arrow", "text that is not UTF-8", "bad", text("a", "b", latin1), []string{"'bad'", "row 2"}},
		{"arrow", "a year that does not fit in microseconds", "bad", times(294247), []string{"'bad'", "row 1", "294247"}},
		{"arrow", "a negative year that does not fit", "bad", times(-290308), []string{"'bad'", "row 1", "-290308"}},
		{"arrow", "a name that is not UTF-8", latin1, text("a", "b", "c"), []string{`"caf\xe9"`}},
	} {
		t.Run(c.format+"/"+c.data, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "keep")
			if err := os.WriteFile(path, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}

			iod := NewIoData(ctx)
			iod.AddSeries(good, SeriesMeta{Name: "good"})
			iod.AddSeries(c.column, SeriesMeta{Name: c.name})
			err := pathWriters[c.format](iod, path)
			if err == nil {
				t.Error("expected an error")
			} else if len(err.Error()) > 1000 {
				t.Errorf("the error has %d bytes", len(err.Error()))
			}
			for _, part := range c.want {
				if err != nil && !strings.Contains(err.Error(), part) {
					t.Errorf("expected %s in the error, got %v", part, err)
				}
			}
			if got, _ := os.ReadFile(path); string(got) != original {
				t.Errorf("the file was replaced by %q", truncateForMsg(string(got)))
			}
		})
	}
}

func truncateForMsg(s string) string {
	if len(s) > 160 {
		return s[:160] + "..."
	}
	return s
}
