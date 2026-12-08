package dataframe

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/meta"
	"github.com/caerbannogwhite/enchanter/series"
)

func TestArrowSchema(t *testing.T) {
	ctx := enchanter.NewContext()
	df := NewDataFrame(ctx).
		AddSeriesFromFloat64s("price", []float64{1.1, 2.2, 3.3}, nil, false).
		AddSeriesFromInts("qty", []int{10, 20, 30}, nil, false).
		AddSeriesFromStrings("name", []string{"a", "b", "c"}, nil, false)

	schema := df.ArrowSchema()
	if schema.NumFields() != 3 {
		t.Fatalf("expected 3 fields, got %d", schema.NumFields())
	}

	f0 := schema.Field(0)
	if f0.Name != "price" {
		t.Errorf("field 0 name: expected 'price', got %q", f0.Name)
	}
	if f0.Type.ID() != arrow.FLOAT64 {
		t.Errorf("field 0 type: expected FLOAT64, got %v", f0.Type)
	}

	f1 := schema.Field(1)
	if f1.Name != "qty" {
		t.Errorf("field 1 name: expected 'qty', got %q", f1.Name)
	}
	// Ints map to int64 in Arrow
	if f1.Type.ID() != arrow.INT64 {
		t.Errorf("field 1 type: expected INT64, got %v", f1.Type)
	}

	f2 := schema.Field(2)
	if f2.Name != "name" {
		t.Errorf("field 2 name: expected 'name', got %q", f2.Name)
	}
	if f2.Type.ID() != arrow.STRING {
		t.Errorf("field 2 type: expected STRING, got %v", f2.Type)
	}
}

func TestToArrowRecord(t *testing.T) {
	ctx := enchanter.NewContext()
	df := NewDataFrame(ctx).
		AddSeriesFromFloat64s("x", []float64{1.0, 2.0, 3.0}, nil, false).
		AddSeriesFromInt64s("y", []int64{10, 20, 30}, nil, false)

	rec := df.ToArrowRecord()
	defer rec.Release()

	if rec.NumCols() != 2 {
		t.Fatalf("expected 2 cols, got %d", rec.NumCols())
	}
	if rec.NumRows() != 3 {
		t.Fatalf("expected 3 rows, got %d", rec.NumRows())
	}

	col0 := rec.Column(0).(*array.Float64)
	if col0.Value(0) != 1.0 || col0.Value(1) != 2.0 || col0.Value(2) != 3.0 {
		t.Errorf("col 0 values mismatch")
	}

	col1 := rec.Column(1).(*array.Int64)
	if col1.Value(0) != 10 || col1.Value(1) != 20 || col1.Value(2) != 30 {
		t.Errorf("col 1 values mismatch")
	}
}

func TestNewDataFrameFromArrowRecord(t *testing.T) {
	ctx := enchanter.NewContext()
	alloc := memory.DefaultAllocator

	// Build an Arrow record
	schema := arrow.NewSchema([]arrow.Field{
		{Name: "a", Type: arrow.PrimitiveTypes.Float64, Nullable: false},
		{Name: "b", Type: arrow.BinaryTypes.String, Nullable: true},
	}, nil)

	fb := array.NewFloat64Builder(alloc)
	defer fb.Release()
	fb.AppendValues([]float64{1.1, 2.2}, nil)
	fArr := fb.NewFloat64Array()
	defer fArr.Release()

	sb := array.NewStringBuilder(alloc)
	defer sb.Release()
	sb.Append("hello")
	sb.AppendNull()
	sArr := sb.NewStringArray()
	defer sArr.Release()

	rec := array.NewRecordBatch(schema, []arrow.Array{fArr, sArr}, 2)
	defer rec.Release()

	df := NewDataFrameFromArrowRecord(rec, ctx)
	if df.Err() != nil {
		t.Fatal(df.Err())
	}
	if df.NCols() != 2 {
		t.Fatalf("expected 2 cols, got %d", df.NCols())
	}
	if df.NRows() != 2 {
		t.Fatalf("expected 2 rows, got %d", df.NRows())
	}

	names := df.Names()
	if names[0] != "a" || names[1] != "b" {
		t.Errorf("names mismatch: %v", names)
	}

	types := df.Types()
	if types[0] != meta.Float64Type {
		t.Errorf("expected Float64Type for col 0, got %v", types[0])
	}
	if types[1] != meta.StringType {
		t.Errorf("expected StringType for col 1, got %v", types[1])
	}

	// Check nullable string column
	s := df.Col("b")
	if !s.IsNullable() {
		t.Error("col 'b' should be nullable")
	}
	if !s.IsNull(1) {
		t.Error("col 'b' index 1 should be null")
	}
}

func TestArrowRecordRoundTrip(t *testing.T) {
	ctx := enchanter.NewContext()

	// Build a DataFrame
	df := NewDataFrame(ctx).
		AddSeriesFromFloat64s("x", []float64{1.5, 2.5}, nil, false).
		AddSeriesFromInts("y", []int{10, 20}, nil, false).
		AddSeriesFromBools("z", []bool{true, false}, nil, false)

	// Convert to Arrow Record
	rec := df.ToArrowRecord()
	defer rec.Release()

	// Convert back to DataFrame
	df2 := NewDataFrameFromArrowRecord(rec, ctx)
	if df2.Err() != nil {
		t.Fatal(df2.Err())
	}

	if df2.NCols() != 3 {
		t.Fatalf("expected 3 cols, got %d", df2.NCols())
	}
	if df2.NRows() != 2 {
		t.Fatalf("expected 2 rows, got %d", df2.NRows())
	}

	// Verify column names preserved
	names := df2.Names()
	if names[0] != "x" || names[1] != "y" || names[2] != "z" {
		t.Errorf("names mismatch: %v", names)
	}
}

// Every type of column can go to an Arrow record and back. A time column used
// to crash, because the schema had a time zone and the data did not.
func TestArrowRecordRoundTrip_EveryType(t *testing.T) {
	ctx := enchanter.NewContext()
	t0 := time.Date(2020, 1, 2, 3, 4, 5, 678, time.UTC)

	for name, nulls := range map[string][]bool{"without nulls": nil, "with a null": {false, true}} {
		for _, s := range []series.Series{
			series.NewSeriesBool([]bool{true, false}, nulls, false, ctx),
			series.NewSeriesInt64([]int64{1, 2}, nulls, false, ctx),
			series.NewSeriesFloat64([]float64{1.5, 2.5}, nulls, false, ctx),
			series.NewSeriesString([]string{"a", "b"}, nulls, false, ctx),
			series.NewSeriesTime([]time.Time{t0, t0.Add(time.Hour)}, nulls, false, ctx),
			series.NewSeriesDuration([]time.Duration{time.Second, 5}, nulls, false, ctx),
			series.NewSeriesNA(2, ctx),
		} {
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("%s %s: %v", s.Type(), name, r)
					}
				}()
				back := NewDataFrameFromArrowRecord(NewDataFrame(ctx).AddSeries("c", s).ToArrowRecord(), ctx)
				if back.Err() != nil {
					t.Errorf("%s %s: %v", s.Type(), name, back.Err())
					return
				}
				got := back.Col("c")
				if got.Type() != s.Type() || !reflect.DeepEqual(got.NullMask(), s.NullMask()) || !got.IsNull(0) && got.Get(0) != s.Get(0) {
					t.Errorf("%s %s: expected %v, got %s %v", s.Type(), name, s.Data(), got.Type(), got.Data())
				}
			}()
		}
	}
}

// Times keep their value in Arrow records, Arrow files and Parquet files. They
// come back in UTC, not in the time zone of the machine. Dates outside the range
// of nanoseconds work too: many databases use 9999-12-31 for "no end".
func TestArrow_TimesKeepTheirValue(t *testing.T) {
	ctx := enchanter.NewContext()
	summer := time.Date(2020, 7, 1, 12, 0, 0, 123456789, time.UTC)
	first, last := time.Unix(0, -1<<63).UTC(), time.Unix(0, 1<<63-1).UTC() // of the range of nanoseconds

	for _, c := range []struct {
		name  string
		times []time.Time
		nulls []bool
		unit  arrow.TimeUnit
	}{
		{"in the range of nanoseconds", []time.Time{summer, first, last}, nil, arrow.Nanosecond},
		{"a null with a far date under it", []time.Time{summer, {}, last}, []bool{false, true, false}, arrow.Nanosecond},
		{"after the range", []time.Time{summer.Truncate(time.Microsecond), time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)}, nil, arrow.Microsecond},
		{"before the range", []time.Time{{}, time.Date(1600, 1, 1, 0, 0, 0, 1000, time.UTC)}, []bool{false, false}, arrow.Microsecond},
	} {
		df := NewDataFrame(ctx).AddSeriesFromTimes("t", c.times, c.nulls, true)
		path := filepath.Join(t.TempDir(), "times")

		for format, roundTrip := range map[string]func() (DataFrame, error){
			"record": func() (DataFrame, error) {
				rec := df.ToArrowRecord()
				if got := rec.Schema().Field(0).Type.(*arrow.TimestampType); got.Unit != c.unit || !rec.Schema().Equal(df.ArrowSchema()) {
					t.Errorf("%s: expected the unit %s, got %s in the record and %s in the schema", c.name, c.unit, got, df.ArrowSchema().Field(0).Type)
				}
				return NewDataFrameFromArrowRecord(rec, ctx), nil
			},
			"Parquet": func() (DataFrame, error) {
				err := df.WriteParquet().SetPath(path).Write()
				return ReadParquet(ctx).SetPath(path).Read(), err
			},
			"Arrow IPC": func() (DataFrame, error) {
				err := df.WriteArrowIPC().SetPath(path).Write()
				return ReadArrowIPC(ctx).SetPath(path).Read(), err
			},
		} {
			back, err := roundTrip()
			if err != nil || back.Err() != nil {
				t.Errorf("%s, %s: %v, %v", c.name, format, err, back.Err())
				continue
			}
			for i, want := range c.times {
				got := back.Col("t")
				if isNull := c.nulls != nil && c.nulls[i]; got.IsNull(i) != isNull || !isNull && got.Get(i) != want {
					t.Errorf("%s, %s: expected %v, got %v", c.name, format, want, got.Get(i))
				}
			}
		}
	}
}
