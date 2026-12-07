package dataframe

import (
	"math"
	"time"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/series"
)

var keyKinds = []string{"int64", "int", "bool", "string", "float64", "time", "duration"}

// keyValues holds, for each key type, values in ascending order. They are
// picked so that adding, shifting or truncating them makes different keys look
// equal.
func keyValues() map[string][]any {
	t0 := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	return map[string][]any{
		"int64":   {int64(-8192), int64(0), int64(1), int64(8192), int64(8193), int64(16384)},
		"int":     {-8192, 0, 1, 8192, 8193, 16384},
		"bool":    {false, true},
		"string":  {"", "8192", "Na", "a", "b"},
		"float64": {-1.5, 0.0, 1.0, math.Float64frombits(math.Float64bits(1) + 8192), math.Inf(1)},
		// The last one is 2^64 nanoseconds after t0, so both have the same
		// UnixNano.
		"time":     {t0, t0.Add(1), t0.Add(8192), time.Unix(t0.Unix()+18446744073, 709551616)},
		"duration": {time.Duration(-8192), time.Duration(0), time.Duration(1), time.Duration(8192)},
	}
}

// keyColumn builds a key column from cells. A cell is an index into the values
// of its type, or -1 for a null.
func keyColumn(kind string, values []any, cells []int, ctx *enchanter.Context) series.Series {
	nulls := make([]bool, len(cells))
	at := func(i int) any {
		nulls[i] = cells[i] == -1
		if nulls[i] {
			return values[0]
		}
		return values[cells[i]]
	}
	switch kind {
	case "int64":
		data := make([]int64, len(cells))
		for i := range cells {
			data[i] = at(i).(int64)
		}
		return series.NewSeriesInt64(data, nulls, false, ctx)
	case "int":
		data := make([]int, len(cells))
		for i := range cells {
			data[i] = at(i).(int)
		}
		return series.NewSeriesInt(data, nulls, false, ctx)
	case "bool":
		data := make([]bool, len(cells))
		for i := range cells {
			data[i] = at(i).(bool)
		}
		return series.NewSeriesBool(data, nulls, false, ctx)
	case "string":
		data := make([]string, len(cells))
		for i := range cells {
			data[i] = at(i).(string)
		}
		return series.NewSeriesString(data, nulls, false, ctx)
	case "float64":
		data := make([]float64, len(cells))
		for i := range cells {
			data[i] = at(i).(float64)
		}
		return series.NewSeriesFloat64(data, nulls, false, ctx)
	case "time":
		data := make([]time.Time, len(cells))
		for i := range cells {
			data[i] = at(i).(time.Time)
		}
		return series.NewSeriesTime(data, nulls, false, ctx)
	case "duration":
		data := make([]time.Duration, len(cells))
		for i := range cells {
			data[i] = at(i).(time.Duration)
		}
		return series.NewSeriesDuration(data, nulls, false, ctx)
	}
	panic("unknown key type " + kind)
}

// columnsOfEveryType returns a column of every type with the given cells, as in
// keyColumn. The times have a format of their own. A column of type NA has
// nulls only.
func columnsOfEveryType(cells []int, ctx *enchanter.Context) map[string]series.Series {
	columns := map[string]series.Series{"na": series.NewSeriesNA(len(cells), ctx)}
	for _, kind := range keyKinds {
		columns[kind] = keyColumn(kind, keyValues()[kind], cells, ctx)
	}
	columns["time"] = columns["time"].(series.Times).SetTimeFormat("02/01/2006")
	return columns
}
