package io

import (
	"errors"
	"math"
	"os"
	"path/filepath"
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

// Data that carries an error is not written. This is the state of a DataFrame
// after a failed step, such as Select with a misspelled name. Writing it would
// replace the file with an empty one and report success.
func Test_IoWriters_RefuseDataWithAnError(t *testing.T) {
	want := errors.New("column not found")
	const original = "previous contents"

	for name, write := range map[string]func(iod *IoData, path string) error{
		"csv":      func(iod *IoData, p string) error { return iod.ToCsv().SetPath(p).Write() },
		"json":     func(iod *IoData, p string) error { return iod.ToJson().SetPath(p).Write() },
		"xpt":      func(iod *IoData, p string) error { return iod.ToXpt().SetPath(p).Write() },
		"xlsx":     func(iod *IoData, p string) error { return iod.ToXlsx().SetPath(p).SetSheet("s").Write() },
		"html":     func(iod *IoData, p string) error { return iod.ToHtml().SetPath(p).Write() },
		"markdown": func(iod *IoData, p string) error { return iod.ToMarkdown().SetPath(p).Write() },
		"parquet":  func(iod *IoData, p string) error { return iod.ToParquet().SetPath(p).Write() },
		"arrow":    func(iod *IoData, p string) error { return iod.ToArrowIPC().SetPath(p).Write() },
	} {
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

// A writer returns an error for data that its format cannot hold. The error says
// where the problem is, and the file keeps its contents.
func Test_IoWriters_DataThatDoesNotFit(t *testing.T) {
	const original = "previous contents"
	const latin1 = "caf\xe9" // the last byte is not valid UTF-8

	writers := map[string]func(iod *IoData, path string) error{
		"json":    func(iod *IoData, p string) error { return iod.ToJson().SetPath(p).Write() },
		"parquet": func(iod *IoData, p string) error { return iod.ToParquet().SetPath(p).Write() },
		"arrow":   func(iod *IoData, p string) error { return iod.ToArrowIPC().SetPath(p).Write() },
	}
	good := series.NewSeriesInt64([]int64{1, 2, 3}, nil, false, ctx)
	text := func(texts ...string) series.Series { return series.NewSeriesString(texts, nil, false, ctx) }
	times := func(year int) series.Series {
		day := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
		return series.NewSeriesTime([]time.Time{day, time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC), day}, nil, false, ctx)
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
		{"json", "infinity", "bad", series.NewSeriesFloat64([]float64{1, 2, math.Inf(-1)}, nil, false, ctx), []string{"'bad'", "row 2"}},

		{"parquet", "text that is not UTF-8", "bad", text("a", "b", latin1), []string{"'bad'", "row 2"}},
		{"parquet", "a name that is not UTF-8", latin1, text("a", "b", "c"), []string{`"caf\xe9"`}},
		{"parquet", "durations", "bad", series.NewSeriesDuration(make([]time.Duration, 3), nil, false, ctx), []string{"'bad'"}},

		{"arrow", "text that is not UTF-8", "bad", text("a", "b", latin1), []string{"'bad'", "row 2"}},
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
			err := writers[c.format](iod, path)
			if err == nil {
				t.Error("expected an error")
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
