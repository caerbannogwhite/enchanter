package io

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/ipc"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/apache/arrow-go/v18/parquet/pqarrow"
	"github.com/caerbannogwhite/enchanter"
)

// recordWriter is what the writers of both formats have in common.
type recordWriter interface {
	Write(rec arrow.RecordBatch) error
	Close() error
}

// A file of a table without rows can have no record batch or row group at all. It still has
// columns. They were missing when the file was an Arrow file.
func Test_ArrowFiles_WithoutBatches(t *testing.T) {
	types := []arrow.DataType{
		arrow.FixedWidthTypes.Boolean,
		arrow.PrimitiveTypes.Int8, arrow.PrimitiveTypes.Int16, arrow.PrimitiveTypes.Int32, arrow.PrimitiveTypes.Int64,
		arrow.PrimitiveTypes.Uint8, arrow.PrimitiveTypes.Uint16, arrow.PrimitiveTypes.Uint32, arrow.PrimitiveTypes.Uint64,
		arrow.PrimitiveTypes.Float32, arrow.PrimitiveTypes.Float64,
		arrow.BinaryTypes.String, arrow.BinaryTypes.LargeString,
		arrow.FixedWidthTypes.Timestamp_s, arrow.FixedWidthTypes.Timestamp_ns, arrow.FixedWidthTypes.Date32, arrow.FixedWidthTypes.Date64,
		arrow.FixedWidthTypes.Duration_ms,
		arrow.Null,
		arrow.StructOf(arrow.Field{Name: "x", Type: arrow.PrimitiveTypes.Int64}), // the library has no type for it
	}

	for format, f := range map[string]struct {
		newWriter func(schema *arrow.Schema, file *os.File) (recordWriter, error)
		read      func(ctx *enchanter.Context, path string) *IoData
	}{
		"Arrow": {
			func(schema *arrow.Schema, file *os.File) (recordWriter, error) {
				return ipc.NewFileWriter(file, ipc.WithSchema(schema))
			},
			func(ctx *enchanter.Context, path string) *IoData { return FromArrowIPC(ctx).SetPath(path).Read() },
		},
		"Parquet": {
			func(schema *arrow.Schema, file *os.File) (recordWriter, error) {
				return pqarrow.NewFileWriter(schema, file, nil, pqarrow.DefaultWriterProps())
			},
			func(ctx *enchanter.Context, path string) *IoData { return FromParquet(ctx).SetPath(path).Read() },
		},
	} {
		for _, dataType := range types {
			schema := arrow.NewSchema([]arrow.Field{{Name: "a", Type: dataType, Nullable: true}, {Name: "b", Type: dataType, Nullable: true}}, nil)
			var results []*IoData
			for batches := 0; batches < 2; batches++ {
				path := filepath.Join(t.TempDir(), "file")
				file, err := os.Create(path)
				if err != nil {
					t.Fatal(err)
				}
				w, err := f.newWriter(schema, file)
				if err != nil { // Parquet has no durations
					file.Close()
					break
				}
				for i := 0; i < batches; i++ {
					column := array.MakeArrayOfNull(memory.DefaultAllocator, dataType, 1)
					rec := array.NewRecordBatch(schema, []arrow.Array{column, column}, 1)
					if err := w.Write(rec); err != nil {
						t.Fatal(err)
					}
				}
				if err := w.Close(); err != nil {
					t.Fatal(err)
				}
				file.Close()
				results = append(results, f.read(enchanter.NewContext(), path))
			}
			if len(results) < 2 {
				continue
			}

			got, want := results[0], results[1]
			if want.Error != nil {
				if got.Error == nil || got.Error.Error() != want.Error.Error() {
					t.Errorf("%s, %v: expected the error %v, got %v", format, dataType, want.Error, got.Error)
				}
				continue
			}
			if got.Error != nil || len(got.Series) != 2 {
				t.Errorf("%s, %v: expected 2 columns, got %d, %v", format, dataType, len(got.Series), got.Error)
				continue
			}
			for j, s := range got.Series {
				if s.Len() != 0 || s.Type() != want.Series[j].Type() || got.SeriesMeta[j] != want.SeriesMeta[j] {
					t.Errorf("%s, %v: expected no rows of type %v, got %d rows of type %v (%+v)",
						format, dataType, want.Series[j].Type(), s.Len(), s.Type(), got.SeriesMeta[j])
				}
			}
		}
	}
}

// The library has no types for these columns. Without record batches, some of them were a crash.
func Test_ArrowFiles_WithoutBatchesAndWithoutAType(t *testing.T) {
	dictionary := func(values arrow.DataType) arrow.DataType {
		return &arrow.DictionaryType{IndexType: arrow.PrimitiveTypes.Uint32, ValueType: values}
	}
	for _, dataType := range []arrow.DataType{
		arrow.BinaryTypes.Binary, arrow.BinaryTypes.StringView, arrow.FixedWidthTypes.Time64ns, arrow.ListOf(arrow.BinaryTypes.String),
		dictionary(arrow.BinaryTypes.String), dictionary(arrow.PrimitiveTypes.Int64),
		// polars writes dictionaries of large strings and of string views.
		dictionary(arrow.BinaryTypes.LargeString), dictionary(arrow.BinaryTypes.StringView), dictionary(arrow.FixedWidthTypes.Boolean),
		arrow.ListOf(dictionary(arrow.BinaryTypes.LargeString)),
	} {
		path := filepath.Join(t.TempDir(), "file")
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		w, err := ipc.NewFileWriter(file, ipc.WithSchema(arrow.NewSchema([]arrow.Field{{Name: "a", Type: dataType}}, nil)))
		if err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		file.Close()

		iod := FromArrowIPC(enchanter.NewContext()).SetPath(path).Read()
		if want := "unsupported Arrow type " + dataType.Name(); iod.Error == nil || !strings.Contains(iod.Error.Error(), want) {
			t.Errorf("%v: expected the error %q, got %v", dataType, want, iod.Error)
		}
	}
}
