package arrowutil

import (
	"math"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/caerbannogwhite/enchanter/meta"
)

// BaseTypeToArrowType maps an enchanter BaseType to the corresponding Arrow DataType.
// Returns nil for types that have no direct Arrow mapping.
func BaseTypeToArrowType(bt meta.BaseType) arrow.DataType {
	switch bt {
	case meta.BoolType:
		return arrow.FixedWidthTypes.Boolean
	case meta.IntType:
		// Go int is platform-dependent; map to int64 for Arrow.
		return arrow.PrimitiveTypes.Int64
	case meta.Int64Type:
		return arrow.PrimitiveTypes.Int64
	case meta.Float32Type:
		return arrow.PrimitiveTypes.Float32
	case meta.Float64Type:
		return arrow.PrimitiveTypes.Float64
	case meta.StringType:
		return arrow.BinaryTypes.String
	case meta.TimeType:
		// The type of a column can have another unit, see TimestampType.
		return TimestampType(nil, nil)
	case meta.DurationType:
		return &arrow.DurationType{Unit: arrow.Nanosecond}
	default:
		return nil
	}
}

// The times that fit in a number of nanoseconds, from 1677 to 2262.
var (
	firstNano = time.Unix(0, math.MinInt64)
	lastNano  = time.Unix(0, math.MaxInt64)
)

// TimestampType returns the Arrow type of a column of times. The times are in
// UTC and the type has no time zone. The unit is the nanosecond, or the
// microsecond when one of the times does not fit in nanoseconds.
//
// The null mask is bit-packed, with a set bit for a null. It can be empty.
func TimestampType(times []time.Time, nullMask []uint8) *arrow.TimestampType {
	for i, t := range times {
		if len(nullMask) > 0 && nullMask[i>>3]&(1<<uint(i%8)) != 0 {
			continue
		}
		if t.Before(firstNano) || t.After(lastNano) {
			return &arrow.TimestampType{Unit: arrow.Microsecond}
		}
	}
	return &arrow.TimestampType{Unit: arrow.Nanosecond}
}

// ArrowTypeToBaseType maps an Arrow DataType to the corresponding enchanter BaseType.
// Returns meta.ErrorType for unsupported types.
func ArrowTypeToBaseType(dt arrow.DataType) meta.BaseType {
	switch dt.ID() {
	case arrow.BOOL:
		return meta.BoolType
	case arrow.INT8, arrow.INT16, arrow.INT32:
		return meta.IntType
	case arrow.INT64:
		return meta.Int64Type
	case arrow.UINT8, arrow.UINT16, arrow.UINT32, arrow.UINT64:
		return meta.Int64Type
	case arrow.FLOAT32:
		return meta.Float32Type
	case arrow.FLOAT64:
		return meta.Float64Type
	case arrow.STRING, arrow.LARGE_STRING:
		return meta.StringType
	case arrow.TIMESTAMP:
		return meta.TimeType
	case arrow.DURATION:
		return meta.DurationType
	default:
		return meta.ErrorType
	}
}
