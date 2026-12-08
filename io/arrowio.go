package io

import (
	"fmt"
	"io"
	"os"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/ipc"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/series"
)

////////////////////////			ARROW IPC READER

type ArrowIPCReader struct {
	ctx   *enchanter.Context
	path  string
	alloc memory.Allocator
}

func NewArrowIPCReader(ctx *enchanter.Context) *ArrowIPCReader {
	alloc := memory.DefaultAllocator
	if ctx != nil {
		alloc = ctx.Allocator
	}
	return &ArrowIPCReader{ctx: ctx, alloc: alloc}
}

func FromArrowIPC(ctx *enchanter.Context) *ArrowIPCReader {
	return NewArrowIPCReader(ctx)
}

func (r *ArrowIPCReader) SetPath(path string) *ArrowIPCReader {
	r.path = path
	return r
}

func (r *ArrowIPCReader) Read() *IoData {
	iod := NewIoData(r.ctx)

	f, err := os.Open(r.path)
	if err != nil {
		iod.Error = fmt.Errorf("ArrowIPCReader.Read: %w", err)
		return iod
	}
	defer f.Close()

	reader, err := ipc.NewFileReader(f, ipc.WithAllocator(r.alloc))
	if err != nil {
		iod.Error = fmt.Errorf("ArrowIPCReader.Read: %w", err)
		return iod
	}
	defer reader.Close()

	schema := reader.Schema()

	// Read all record batches
	var allSeries []series.Series
	for i := 0; i < reader.NumRecords(); i++ {
		rec, err := reader.RecordBatch(i)
		if err != nil {
			iod.Error = fmt.Errorf("ArrowIPCReader.Read: record %d: %w", i, err)
			return iod
		}

		if i == 0 {
			// Initialize series from first record
			allSeries = make([]series.Series, rec.NumCols())
			for j := 0; j < int(rec.NumCols()); j++ {
				allSeries[j] = series.ArrowArrayToSeries(rec.Column(j), r.ctx)
				if allSeries[j].Err() != nil {
					iod.Error = fmt.Errorf("ArrowIPCReader.Read: column %q: %w", schema.Field(j).Name, allSeries[j].Err())
					return iod
				}
			}
		} else {
			// Append subsequent records
			for j := 0; j < int(rec.NumCols()); j++ {
				chunk := series.ArrowArrayToSeries(rec.Column(j), r.ctx)
				if chunk.Err() != nil {
					iod.Error = fmt.Errorf("ArrowIPCReader.Read: column %q record %d: %w", schema.Field(j).Name, i, chunk.Err())
					return iod
				}
				// Append the series (not its raw data) so the chunk's null
				// mask is merged instead of dropped.
				allSeries[j] = allSeries[j].Append(chunk)
			}
		}
	}

	// A file without record batches has columns too. Their types are in the schema.
	if reader.NumRecords() == 0 {
		for _, field := range schema.Fields() {
			s := emptySeries(field.Type, r.alloc, r.ctx)
			if s.Err() != nil {
				iod.Error = fmt.Errorf("ArrowIPCReader.Read: column %q: %w", field.Name, s.Err())
				return iod
			}
			allSeries = append(allSeries, s)
		}
	}

	// Build IoData
	for j := 0; j < schema.NumFields(); j++ {
		name := schema.Field(j).Name
		if j < len(allSeries) {
			iod.AddSeries(allSeries[j], SeriesMeta{Name: name, Type: allSeries[j].Type()})
		}
	}

	iod.FileMeta.FilePath = r.path
	iod.FileMeta.FileFormat = FILE_FORMAT_ARROW_IPC

	return iod
}

// emptySeries returns a series without elements for an Arrow type.
func emptySeries(dataType arrow.DataType, alloc memory.Allocator, ctx *enchanter.Context) (empty series.Series) {
	defer func() {
		// arrow-go panics when it has no builder. The library does not support these types.
		if recover() != nil {
			empty = series.NewSeriesError("unsupported Arrow type " + dataType.Name())
		}
	}()
	builder := array.NewBuilder(alloc, dataType)
	defer builder.Release()
	values := builder.NewArray()
	defer values.Release()
	return series.ArrowArrayToSeries(values, ctx)
}

////////////////////////			ARROW IPC WRITER

// ArrowIPCWriter writes an Arrow IPC file, which is also called Feather. A column of Ints is
// written as int64 and comes back as Int64s. Times are written in UTC, in nanoseconds. When a
// time of the column is before 1677 or after 2262, the unit is the microsecond.
//
// Write returns an error for text that is not valid UTF-8 and for years after 294246.
type ArrowIPCWriter struct {
	iod   *IoData
	path  string
	alloc memory.Allocator
}

func NewArrowIPCWriter() *ArrowIPCWriter {
	return &ArrowIPCWriter{alloc: memory.DefaultAllocator}
}

func (w *ArrowIPCWriter) SetIoData(iod *IoData) *ArrowIPCWriter {
	w.iod = iod
	if iod != nil && iod.ctx != nil {
		w.alloc = iod.ctx.Allocator
	}
	return w
}

func (w *ArrowIPCWriter) SetPath(path string) *ArrowIPCWriter {
	w.path = path
	return w
}

func (w *ArrowIPCWriter) Write() error {
	if w.iod == nil {
		return fmt.Errorf("ArrowIPCWriter.Write: no data")
	}

	if w.iod.Error != nil {
		return w.iod.Error
	}

	rec, err := w.iod.arrowRecord()
	if err != nil {
		return fmt.Errorf("ArrowIPCWriter.Write: %w", err)
	}
	defer rec.Release()

	return writeOutput("ArrowIPCWriter.Write", w.path, nil, func(out io.Writer) error { return writeRecordAsArrowIPC(rec, w.alloc, out) })
}

func writeRecordAsArrowIPC(rec arrow.RecordBatch, alloc memory.Allocator, w io.Writer) error {
	writer, err := ipc.NewFileWriter(w, ipc.WithSchema(rec.Schema()), ipc.WithAllocator(alloc))
	if err != nil {
		return err
	}
	if err := writer.Write(rec); err != nil {
		writer.Close()
		return err
	}
	return writer.Close()
}

func (iod *IoData) ToArrowIPC() *ArrowIPCWriter {
	return NewArrowIPCWriter().SetIoData(iod)
}
