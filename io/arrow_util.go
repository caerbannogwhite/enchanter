package io

import (
	"fmt"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/caerbannogwhite/enchanter/series"
)

const FILE_FORMAT_PARQUET FileFormat = "PARQUET"
const FILE_FORMAT_ARROW_IPC FileFormat = "ARROW_IPC"

// makeRecord creates an Arrow record batch from a schema and columns.
func makeRecord(schema *arrow.Schema, cols []arrow.Array, nrows int64) arrow.RecordBatch {
	return array.NewRecordBatch(schema, cols, nrows)
}

// arrowRecord returns the data as an Arrow record. Arrow and Parquet hold only text
// that is valid UTF-8, and times that fit in a number of microseconds. The caller must
// release the record.
func (iod *IoData) arrowRecord() (arrow.RecordBatch, error) {
	if err := iod.checkUtf8(); err != nil {
		return nil, err
	}

	fields := make([]arrow.Field, len(iod.Series))
	cols := make([]arrow.Array, len(iod.Series))
	var nrows int64 = 0
	if len(iod.Series) > 0 {
		nrows = int64(iod.Series[0].Len())
	}

	for i, s := range iod.Series {
		name := iod.nameAt(i)

		arr := s.ArrowArray()
		if arr == nil {
			return nil, fmt.Errorf("column %d (%q) returned nil Arrow array", i, name)
		}

		if typ, ok := arr.DataType().(*arrow.TimestampType); ok && typ.Unit == arrow.Microsecond {
			// The years that fit in a number of microseconds.
			if err := checkYears(s.(series.Times), time.Time.UTC, -290307, 294246); err != nil {
				return nil, fmt.Errorf("column '%s', %w", name, err)
			}
		}

		fields[i] = arrow.Field{
			Name:     name,
			Type:     arr.DataType(),
			Nullable: s.IsNullable(),
		}
		cols[i] = arr
	}

	rec := makeRecord(arrow.NewSchema(fields, nil), cols, nrows)
	// makeRecord retains the columns. Without our references, releasing the record
	// frees everything.
	for _, c := range cols {
		c.Release()
	}
	return rec, nil
}

// recordToTable wraps an Arrow record batch in a Table (single-chunk columns).
func recordToTable(rec arrow.RecordBatch) arrow.Table {
	return array.NewTableFromRecords(rec.Schema(), []arrow.RecordBatch{rec})
}
