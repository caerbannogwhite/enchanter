package io

import (
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/meta"
	"github.com/caerbannogwhite/enchanter/series"
)

// typeBucket counts the cells of a column by what they look like.
type typeBucket struct {
	nullCount     int
	boolCount     int
	intCount      int
	bigCount      int // whole numbers that do not fit in an int64
	floatCount    int
	stringCount   int
	dateCount     int
	datetimeCount int
	orders        [4]int // the dates, also those with a time, by their dateOrder
}

// Get the most common type in the bucket and whether it is the only type besides the
// nulls. Whole numbers and decimals count as one type, which is Float64 as soon as there
// is a decimal. Without one, a number that does not fit in an int64 makes it a String.
func (tb *typeBucket) getMostCommonType() (meta.BaseType, bool) {
	numberCount := tb.intCount + tb.bigCount + tb.floatCount
	timeCount := tb.dateCount + tb.datetimeCount
	total := tb.boolCount + numberCount + tb.stringCount + timeCount

	if tb.boolCount > numberCount && tb.boolCount > tb.stringCount && tb.boolCount > timeCount {
		return meta.BoolType, total == tb.boolCount
	} else if numberCount > tb.stringCount && numberCount > timeCount {
		switch {
		case tb.floatCount > 0:
			return meta.Float64Type, total == numberCount
		case tb.bigCount > 0:
			return meta.StringType, false
		}
		return meta.Int64Type, total == numberCount
	} else if timeCount > tb.stringCount {
		return meta.TimeType, total == timeCount
	}
	return meta.StringType, total == tb.stringCount
}

// infinityRegex matches an infinite number, as in +Inf, inf or -Infinity.
var infinityRegex = regexp.MustCompile(`(?i)^[-+]?inf(inity)?$`)

// nullRegex matches the texts for a missing value. All other text is data, which must
// not become null.
var nullRegex = regexp.MustCompile(`(?i)^(` + strings.Join([]string{
	`[-–—−.…?*/:_#\s\pZ]*`, // an empty cell, or only signs as in - and ?
	`[<(\[#+-]?(null|na[nt]|n ?/? ?a|n\.a\.|not (available|applicable)|none|nil|missing|unknown|undefined)[>)\]]?`, // also <NA>, (null) and #N/A
	`-?1\.#(ind|qnan)`, // NaN in old Windows programs
	`\\N`,              // MySQL and PostgreSQL
	`(0000[-/]00[-/]00|00[-/]00[-/]0000)( 00:00(:00(\.0+)?)?)?`, // MySQL has this date for no date

	// The errors of a spreadsheet. Excel translates them: #N/A is also #N/D, #N/B or #NV,
	// and #DIV/0! is also #¡DIV/0! or #JAKO/0!
	`#[¡¿]?[\pL_.]+(/0)?[!?]`,
	`#(\pL/\pL!?|nv|yok|hiányzik|nedostupný)`,
	`(?-i:#\p{Lu}+(_\p{Lu}+)+)`, // #GETTING_DATA, and #N/A in Czech
	`#n/a .*`,                   // with the reason
	`err:\d{3}`,                 // LibreOffice
}, `|`) + `)$`)

type typeGuesser struct {
	nullTexts      map[string]bool // the texts that are known to be nulls, nil when there are no nulls
	boolRegex      *regexp.Regexp
	boolTrueRegex  *regexp.Regexp
	boolFalseRegex *regexp.Regexp
	intRegex       *regexp.Regexp
	floatRegex     *regexp.Regexp
	dateRegex      *regexp.Regexp
	datetimeRegex  *regexp.Regexp

	// For each column, count the number of values that match each type
	typeBuckets []typeBucket
}

// Get the regexes for guessing data types
func newTypeGuesser(nullValues bool) typeGuesser {
	// Dates are YYYY-MM-DD, MM-DD-YYYY or DD-MM-YYYY, with - or / between the numbers,
	// and MM/DD/YY or DD/MM/YY. 19-05-21 is not a date, because the year can be 19 or 21.
	// Times are HH:MM or HH:MM:SS, with a fraction of a second or with AM or PM. atoTime
	// reads them.
	const (
		month = `(0[1-9]|1[0-2])`
		day   = `(0[1-9]|[12]\d|3[01])`
		date  = `(\d{4}[-/]` + month + `[-/]` + day + `|(` + month + `[-/]` + day + `|` + day + `[-/]` + month + `)([-/]\d{4}|/\d{2}))`
		clock = `([01]\d|2[0-3]):[0-5]\d(:[0-5]\d(\.\d+)?)?( *[AP]M)?`
	)

	var nullTexts map[string]bool
	if nullValues {
		nullTexts = map[string]bool{}
	}

	return typeGuesser{
		nullTexts,
		regexp.MustCompile(`^[Tt]([Rr][Uu][Ee])?$|^[Ff]([Aa][Ll][Ss][Ee])?$`),
		regexp.MustCompile(`^[Tt]([Rr][Uu][Ee])?$`),
		regexp.MustCompile(`^[Ff]([Aa][Ll][Ss][Ee])?$`),
		regexp.MustCompile(`^[-+]?[0-9]+$`),
		regexp.MustCompile(`^[-+]?[0-9]*\.?[0-9]+([eE][-+]?[0-9]+)?$`),
		regexp.MustCompile(`^` + date + `$`),
		regexp.MustCompile(`^` + date + ` +` + clock + `$`),
		nil,
	}
}

// isNull returns if a text stands for a missing value.
func (tg *typeGuesser) isNull(text string) bool {
	if tg.nullTexts[text] {
		return true
	}
	if tg.nullTexts == nil || !nullRegex.MatchString(text) {
		return false
	}
	tg.nullTexts[text] = true
	return true
}

func (tg *typeGuesser) setLength(length int) {
	tg.typeBuckets = make([]typeBucket, length)
}

func (tg *typeGuesser) guessType(record string) meta.BaseType {
	var bucket typeBucket
	tg.count(&bucket, record, false)
	t, _ := bucket.getMostCommonType()
	return t
}

func (tg *typeGuesser) guessTypes(records []string) {
	for i, v := range records {
		tg.count(&tg.typeBuckets[i], v, false)
	}
}

func (tg *typeGuesser) guessTypesNulls(records []string) {
	for i, v := range records {
		tg.count(&tg.typeBuckets[i], v, true)
	}
}

// count adds a cell to a bucket. A cell only counts as a number or a time when it
// can be read as one.
func (tg *typeGuesser) count(bucket *typeBucket, v string, nulls bool) {
	isInt := tg.intRegex.MatchString(v)
	isTime := func(pattern *regexp.Regexp) bool {
		if !pattern.MatchString(v) {
			return false
		}
		_, err := tg.atoTime(v)
		return err == nil
	}

	if tg.boolRegex.MatchString(v) {
		bucket.boolCount++
		return
	}
	if isInt {
		if _, err := strconv.ParseInt(v, 10, 64); err == nil {
			bucket.intCount++
			return
		}
	}
	if isInt || tg.floatRegex.MatchString(v) || infinityRegex.MatchString(v) {
		if _, err := strconv.ParseFloat(v, 64); err == nil && isInt {
			bucket.bigCount++
			return
		} else if err == nil {
			bucket.floatCount++
			return
		}
	}

	switch {
	case isTime(tg.datetimeRegex):
		bucket.datetimeCount++
		bucket.orders[orderOf(v)]++
	case isTime(tg.dateRegex):
		bucket.dateCount++
		bucket.orders[orderOf(v)]++
	case nulls && tg.isNull(v):
		bucket.nullCount++
	default:
		bucket.stringCount++
	}
}

// getTypes returns the type of each column. It is the type that all cells have, besides
// the nulls. It is String when they have several types, or when there are dates that can
// be read in two ways.
func (tg typeGuesser) getTypes() []meta.BaseType {
	types := make([]meta.BaseType, len(tg.typeBuckets))
	for i, v := range tg.typeBuckets {
		var onlyType bool
		types[i], onlyType = v.getMostCommonType()
		if !onlyType {
			types[i] = meta.StringType
		}
		if v.orders[monthFirst] > 0 && v.orders[dayFirst] > 0 && v.orders[eitherFirst] > 0 {
			types[i] = meta.StringType
		}
	}
	return types
}

func (tg typeGuesser) atoBool(s string) (bool, error) {
	if tg.boolTrueRegex.MatchString(s) {
		return true, nil
	} else if tg.boolFalseRegex.MatchString(s) {
		return false, nil
	}
	return false, fmt.Errorf("cannot convert \"%s\" to bool", s)
}

// dateLayouts has the layouts of a date. The last three are the three before them
// with the day first.
var dateLayouts = [...]string{
	"2006-01-02", "2006/01/02",
	"01/02/2006", "01-02-2006", "01/02/06",
	"02/01/2006", "02-01-2006", "02/01/06",
}

// clockLayouts has the layouts of what follows a date. time.Parse also accepts a
// fraction after the seconds.
var clockLayouts = [...]string{"", " 15:04", " 15:04:05", " 03:04 PM", " 03:04:05 PM", " 03:04PM", " 03:04:05PM"}

// timeLayouts has every layout of a date with every layout of a time.
var timeLayouts = func() (all [len(dateLayouts)][len(clockLayouts)]string) {
	for i, date := range dateLayouts {
		for j, clock := range clockLayouts {
			all[i][j] = date + clock
		}
	}
	return all
}()

// atoTime reads a date, with or without a time. When the month or the day can be
// the first number of the date, it is the month.
func (tg typeGuesser) atoTime(s string) (time.Time, error) {
	date, clock, hasClock := strings.Cut(s, " ")

	var i, j int
	switch {
	case len(date) == 10 && date[4] == '-':
		i = 0
	case len(date) == 10 && date[4] == '/':
		i = 1
	case len(date) == 10 && date[2] == '/':
		i = 2
	case len(date) == 10:
		i = 3
	default:
		i = 4
	}
	if hasClock {
		j = strings.Count(clock, ":")
		if strings.HasSuffix(clock, " AM") || strings.HasSuffix(clock, " PM") {
			j += 2
		} else if strings.HasSuffix(clock, "M") {
			j += 4
		}
	}

	if j < len(clockLayouts) {
		if t, err := time.Parse(timeLayouts[i][j], s); err == nil {
			return t, nil
		}
		if i >= 2 {
			if t, err := time.Parse(timeLayouts[i+3][j], s); err == nil {
				return t, nil
			}
		}
	}
	return time.Time{}, fmt.Errorf("cannot convert \"%s\" to time", s)
}

// A dateOrder says what comes first in a date.
type dateOrder int

const (
	yearFirst   dateOrder = iota // also for 05/05/2020, where the order does not matter
	monthFirst                   // 01/31/2020
	dayFirst                     // 31/01/2020
	eitherFirst                  // 03/04/2020 can be March 4 or April 3
)

// orderOf returns the order of a date that atoTime can read.
func orderOf(date string) dateOrder {
	if date[2] != '/' && date[2] != '-' {
		return yearFirst
	}
	switch first, second := date[0:2], date[3:5]; {
	case first > "12":
		return dayFirst
	case second > "12":
		return monthFirst
	case first != second:
		return eitherFirst
	}
	return yearFirst
}

// A column collects the cells of a column of the file.
type column interface {
	add(cell string) error
	addNull()
	series(ctx *enchanter.Context) (series.Series, error)
}

// cells is a column with elements of type T.
type cells[T any, S series.Series] struct {
	type_ meta.BaseType
	parse func(cell string) (T, error)
	build func(data []T, nullMask []bool, makeCopy bool, ctx *enchanter.Context) S
	data  []T
	nulls []bool // nil when no cell can be a null and addNull was not called

	isNull func(cell string) bool
}

func newCells[T any, S series.Series](
	tg *typeGuesser, type_ meta.BaseType, parse func(cell string) (T, error),
	build func(data []T, nullMask []bool, makeCopy bool, ctx *enchanter.Context) S,
) *cells[T, S] {
	c := &cells[T, S]{type_: type_, parse: parse, build: build, isNull: tg.isNull}
	if tg.nullTexts != nil {
		c.nulls = []bool{}
	}
	return c
}

// add adds the value of a cell. A cell that has no value of this type is an error,
// except for the text of a null in a column that can have nulls.
func (c *cells[T, S]) add(cell string) error {
	v, err := c.parse(cell)
	if err != nil && !c.isNull(cell) {
		return fmt.Errorf("%q is not of type %v", cell, c.type_)
	}
	c.data = append(c.data, v)
	if c.nulls != nil {
		c.nulls = append(c.nulls, err != nil)
	}
	return nil
}

// addNull adds a null, for files that have nulls besides the texts.
func (c *cells[T, S]) addNull() {
	if c.nulls == nil {
		c.nulls = make([]bool, len(c.data))
	}
	v, _ := c.parse(enchanter.NA_TEXT) // the text that a String series has below a null
	c.data, c.nulls = append(c.data, v), append(c.nulls, true)
}

func (c *cells[T, S]) series(ctx *enchanter.Context) (series.Series, error) {
	return c.build(c.data, c.nulls, false, ctx), nil
}

// timeCells is a column of times. All its dates have the same order, so one date
// such as 31/01/2020 says what 03/04/2020 is.
type timeCells struct {
	*cells[time.Time, series.Times]
	examples [4]string // a date of each dateOrder
	either   []int     // the rows with a date of the order eitherFirst
}

func (c *timeCells) add(cell string) error {
	if err := c.cells.add(cell); err != nil {
		return err
	}
	row := len(c.data) - 1
	if c.nulls != nil && c.nulls[row] {
		return nil
	}
	order := orderOf(cell)
	c.examples[order] = cell
	if order == eitherFirst {
		c.either = append(c.either, row)
	}
	return nil
}

func (c *timeCells) series(ctx *enchanter.Context) (series.Series, error) {
	if len(c.either) > 0 && c.examples[dayFirst] != "" {
		if c.examples[monthFirst] != "" {
			return nil, fmt.Errorf("%q starts with the month and %q with the day, so %q can be read in two ways",
				c.examples[monthFirst], c.examples[dayFirst], c.examples[eitherFirst])
		}
		// atoTime took the first number for the month.
		for _, row := range c.either {
			t := c.data[row]
			c.data[row] = time.Date(t.Year(), time.Month(t.Day()), int(t.Month()), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC)
		}
	}
	return c.cells.series(ctx)
}

// newColumn returns an empty column of the given type, or nil when the readers do
// not support the type.
func (tg *typeGuesser) newColumn(t meta.BaseType, ctx *enchanter.Context) column {
	switch t {
	case meta.BoolType:
		return newCells(tg, t, tg.atoBool, series.NewSeriesBool)

	case meta.IntType:
		return newCells(tg, t, strconv.Atoi, series.NewSeriesInt)

	case meta.Int64Type:
		return newCells(tg, t, func(s string) (int64, error) { return strconv.ParseInt(s, 10, 64) }, series.NewSeriesInt64)

	case meta.Float64Type:
		return newCells(tg, t, func(s string) (float64, error) {
			v, err := strconv.ParseFloat(s, 64)
			if err != nil {
				v = math.NaN()
			}
			return v, err
		}, series.NewSeriesFloat64)

	case meta.StringType:
		return newCells(tg, t, func(s string) (*string, error) { return ctx.StringPool.Put(s), nil }, series.NewSeriesStringFromPtrs)

	case meta.TimeType:
		return &timeCells{cells: newCells(tg, t, tg.atoTime, series.NewSeriesTime)}

	case meta.DurationType:
		return newCells(tg, t, time.ParseDuration, series.NewSeriesDuration)
	}
	return nil
}

type RowDataProvider interface {
	Read() ([]string, error)
}

// A cellPosition is a RowDataProvider that knows where in the file a cell of the
// last row is.
type cellPosition interface {
	position(cell int) string
}

// matchHeader checks that there is a column for each name in the header. Data
// without rows has no columns, so it gets text columns without rows.
func matchHeader(columns []series.Series, names int, ctx *enchanter.Context) ([]series.Series, error) {
	if len(columns) == 0 {
		for i := 0; i < names; i++ {
			columns = append(columns, series.NewSeriesString(nil, nil, false, ctx))
		}
	}
	if len(columns) != names {
		return nil, fmt.Errorf("the schema has %d columns, the header has %d", len(columns), names)
	}
	return columns, nil
}

// readRowData reads at most maxLen rows, or all of them when maxLen is negative.
// Without a schema, the first guessDataTypeLen rows decide the types.
func readRowData(reader RowDataProvider, nullValues bool, guessDataTypeLen int, maxLen int, schema *meta.Schema, ctx *enchanter.Context) ([]series.Series, error) {
	tg := newTypeGuesser(nullValues)
	if nullValues {
		tg.nullTexts[ctx.GetNaText()] = true // the text that CsvWriter writes for a null
	}
	if maxLen < 0 {
		maxLen = math.MaxInt
	}
	guessDataTypeLen = max(1, guessDataTypeLen)

	var dataTypes []meta.BaseType
	var firstRows [][]string
	if schema != nil {
		dataTypes = schema.GetDataTypes()
	} else {
		for len(firstRows) < min(guessDataTypeLen, maxLen) {
			record, err := reader.Read()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			if len(firstRows) == 0 {
				tg.setLength(len(record))
			} else if len(record) != len(firstRows[0]) {
				return nil, fmt.Errorf("expected a row of %d fields, got %d", len(firstRows[0]), len(record))
			}
			if nullValues {
				tg.guessTypesNulls(record)
			} else {
				tg.guessTypes(record)
			}
			firstRows = append(firstRows, record)
		}
		dataTypes = tg.getTypes()
	}

	hint := ""
	if schema == nil {
		hint = fmt.Sprintf(" (the type comes from the first %d rows, SetGuessDataTypeLen or SetSchema can change it)", len(firstRows))
	}

	columns := make([]column, len(dataTypes))
	for i, t := range dataTypes {
		if columns[i] = tg.newColumn(t, ctx); columns[i] == nil {
			return nil, fmt.Errorf("the schema has a column of type %v, which is not supported", t)
		}
	}

	for row := 0; row < maxLen; row++ {
		var record []string
		var err error
		if row < len(firstRows) {
			record = firstRows[row]
		} else if record, err = reader.Read(); err == io.EOF {
			break
		} else if err != nil {
			return nil, err
		}

		if len(record) != len(columns) {
			if schema != nil {
				return nil, fmt.Errorf("the schema has %d columns, the data has %d", len(columns), len(record))
			}
			return nil, fmt.Errorf("expected a row of %d fields, got %d", len(columns), len(record))
		}
		for i, cell := range record {
			if err := columns[i].add(cell); err != nil {
				position := fmt.Sprintf("row %d, column %d", row+1, i+1)
				if p, ok := reader.(cellPosition); ok {
					position = p.position(i)
				}
				return nil, fmt.Errorf("%s: %w%s", position, err, hint)
			}
		}
	}

	_series := make([]series.Series, len(columns))
	for i, c := range columns {
		var err error
		if _series[i], err = c.series(ctx); err != nil {
			return nil, fmt.Errorf("column %d: %w%s", i+1, err, hint)
		}
	}
	return _series, nil
}
