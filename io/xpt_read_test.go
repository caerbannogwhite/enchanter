package io

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/caerbannogwhite/enchanter/series"
)

// xptRecords joins the parts of a file. Each part starts a new record of 80 bytes.
func xptRecords(parts ...string) string {
	var b strings.Builder
	for _, part := range parts {
		b.WriteString(part)
		if n := len(part) % 80; n != 0 {
			b.WriteString(strings.Repeat(" ", 80-n))
		}
	}
	return b.String()
}

// xptVariable describes a column of a file.
type xptVariable struct {
	kind     int // 1 for numbers, 2 for text
	length   int
	name     string
	label    string
	format   string
	position int
}

// namestr returns the 140 bytes for the column. Only the versions 8 and 9 have the
// long name and the length of the label.
func (v xptVariable) namestr(number int, long bool) string {
	var b []byte
	short := func(values ...int) {
		for _, value := range values {
			b = binary.BigEndian.AppendUint16(b, uint16(value))
		}
	}
	text := func(s string, n int) { b = append(b, padRight(s, n)[:n]...) }

	short(v.kind, 0, v.length, number)
	text(v.name, 8)
	text(v.label, 40)
	text(v.format, 8)
	short(0, 0, 0, 0)
	text("", 8)
	short(0, 0)
	b = binary.BigEndian.AppendUint32(b, uint32(v.position))
	if long {
		text(v.name, 32)
		short(len(v.label))
	}
	return string(append(b, make([]byte, 140-len(b))...))
}

// xptHead5 and xptHead8 return the file up to the data of the first column.
func xptHead5(dataSet string, variables ...xptVariable) string {
	return xptRecords("HEADER RECORD*******LIBRARY HEADER RECORD!!!!!!!000000000000000000000000000000",
		"SAS     SAS     SASLIB  6.06    bsd4.2                          13APR89:10:20:06",
		"13APR89:10:20:06") + xptMember5(dataSet, variables...)
}

func xptMember5(dataSet string, variables ...xptVariable) string {
	namestrs := ""
	for i, v := range variables {
		namestrs += v.namestr(i+1, false)
	}
	return xptRecords("HEADER RECORD*******MEMBER  HEADER RECORD!!!!!!!000000000000000001600000000140",
		"HEADER RECORD*******DSCRPTR HEADER RECORD!!!!!!!000000000000000000000000000000",
		"SAS     "+padRight(dataSet, 8)+"SASDATA 6.06    bsd4.2                          13APR89:10:20:06",
		"13APR89:10:20:06",
		fmt.Sprintf("HEADER RECORD*******NAMESTR HEADER RECORD!!!!!!!000000%04d00000000000000000000", len(variables)),
		namestrs,
		"HEADER RECORD*******OBS     HEADER RECORD!!!!!!!000000000000000000000000000000")
}

func xptHead8(dataSet string, variables ...xptVariable) string {
	namestrs := ""
	for i, v := range variables {
		namestrs += v.namestr(i+1, true)
	}
	return xptRecords("HEADER RECORD*******LIBV8   HEADER RECORD!!!!!!!000000000000000000000000000000",
		"SAS     SAS     SASLIB  9.1     LINUX\x00\x00\x00                        19OCT12:11:58:27",
		"19OCT12:11:58:27",
		"HEADER RECORD*******MEMBV8  HEADER RECORD!!!!!!!000000000000000001600000000140",
		"HEADER RECORD*******DSCPTV8 HEADER RECORD!!!!!!!000000000000000000000000000000",
		"SAS     "+padRight(dataSet, 32)+"SASDATA 9.1     LINUX\x00\x00\x0019OCT12:11:58:27",
		"19OCT12:11:58:27",
		fmt.Sprintf("HEADER RECORD*******NAMSTV8 HEADER RECORD!!!!!!!0000%06d00000000000000000000", len(variables)),
		namestrs)
}

const xptRows8 = "HEADER RECORD*******OBSV8   HEADER RECORD!!!!!!!"

// The files of the sample sessions in the SAS documents "Record Layout of a SAS Version
// 5 or 6 Data Set in SAS Transport (Xport) Format" and "Record Layout for a SAS Version
// 8 or 9 Data Set in SAS Transport Format".
func xptSamples() map[string]string {
	const label = "this is a label that is over 40 characters long"
	return map[string]string{
		"version 5": xptHead5("ABC", xptVariable{1, 8, "X", "", "DATE", 0}, xptVariable{2, 8, "Y", "character variable", "", 8}) +
			xptRecords("A\x10\x00\x00\x00\x00\x00\x00a       A\x20\x00\x00\x00\x00\x00\x00B       "+
				".\x00\x00\x00\x00\x00\x00\x00        A\x00\x00\x00\x00\x00\x00\x00*       "),

		"version 8": xptHead8("TEMP", xptVariable{1, 8, "x", "", "DATE", 0}, xptVariable{2, 3, "abcdefghi", "", "", 8}) +
			xptRecords(xptRows8+"              1", "DJ1\x00\x00\x00\x00\x00xyz"),

		// The labels end at byte 80. An empty record follows them all the same.
		"version 9": xptHead8("TEMP2", xptVariable{1, 8, "longvarname", label, "LONGFMTN", 0}) +
			xptRecords("HEADER RECORD*******LABELV9 HEADER RECORD!!!!!!!1",
				"\x00\x01\x00\x0b\x00\x2f\x00\x0c\x00\x00longvarname"+label+"LONGFMTNAME.", strings.Repeat(" ", 80),
				xptRows8+"              1", "A\x10\x00\x00\x00\x00\x00\x00"),
	}
}

// xptRead reads the content with SetReader.
func xptRead(content string) *IoData {
	return FromXpt(ctx).SetReader(strings.NewReader(content)).Read()
}

// xptReadExactly reads the content from a slice that ends with it. An index behind the
// end is a panic then. Behind the content of SetReader there can be unused memory.
func xptReadExactly(content string) *IoData {
	exact := make([]byte, len(content))
	copy(exact, content)
	version, err := guessXptVersion(exact)
	if err == nil {
		var iod *IoData
		if iod, err = FromXpt(ctx).readXpt(exact, version); err == nil {
			return iod
		}
	}
	return &IoData{Error: err}
}

// xptSummary returns the names, labels and elements of all columns.
func xptSummary(iod *IoData) string {
	if iod.Error != nil {
		return "error"
	}
	var parts []string
	for i, s := range iod.Series {
		parts = append(parts, fmt.Sprintf("%s %q %q", iod.SeriesMeta[i].Name, iod.SeriesMeta[i].Label, elements(s)))
	}
	return strings.Join(parts, ", ")
}

func Test_IoXpt_SasSamples(t *testing.T) {
	day := func(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC) }
	for name, want := range map[string]struct {
		dataSet string
		names   []string
		labels  []string
		columns [][]any
	}{
		"version 5": {"ABC", []string{"X", "Y"}, []string{"", "character variable"},
			[][]any{{day(1960, 1, 2), day(1960, 1, 3), nil, nil}, {"a", "B", "", "*"}}},
		"version 8": {"TEMP", []string{"x", "abcdefghi"}, []string{"", ""},
			[][]any{{day(2012, 1, 1)}, {"xyz"}}},
		"version 9": {"TEMP2", []string{"longvarname"}, []string{"this is a label that is over 40 characters long"},
			[][]any{{1.0}}},
	} {
		path := filepath.Join(t.TempDir(), "sample.xpt")
		if err := os.WriteFile(path, []byte(xptSamples()[name]), 0600); err != nil {
			t.Fatal(err)
		}
		iod := FromXpt(ctx).SetPath(path).Read()
		if iod.Error != nil {
			t.Errorf("%s: %v", name, iod.Error)
			continue
		}
		if iod.FileMeta.SasDsName != want.dataSet || iod.FileMeta.FileName != "sample.xpt" || iod.FileMeta.FileSize != int64(len(xptSamples()[name])) {
			t.Errorf("%s: wrong data of the file: %v", name, iod.FileMeta.String())
		}
		for j, s := range iod.Series {
			if m := iod.SeriesMeta[j]; m.Name != want.names[j] || m.Label != want.labels[j] || m.Type != s.Type() {
				t.Errorf("%s: column %d: expected %q with the label %q, got %v", name, j, want.names[j], want.labels[j], m.String())
			}
			if got := elements(s); !reflect.DeepEqual(got, want.columns[j]) {
				t.Errorf("%s: column %d: expected %v, got %v", name, j, want.columns[j], got)
			}
			if times, ok := s.(series.Times); ok {
				for i, v := range times.Times() {
					if times.IsNull(i) && !v.IsZero() {
						t.Errorf("%s: column %d: the null in row %d has the time %v", name, j, i, v)
					}
				}
			}
		}
	}
}

// The versions 8 and 9 have the number of rows in the file. Programs write it in
// different ways, and zeros mean that it is not known. SAS ignores the positions of the
// columns in a row, and they can be wrong.
func Test_IoXpt_ReadVersion8(t *testing.T) {
	const number = "A\x10\x00\x00\x00\x00\x00\x00"
	file := func(count string, positions [2]int, rows string) string {
		return xptHead8("T", xptVariable{1, 8, "temperature_max", "", "", positions[0]}, xptVariable{2, 3, "temperature_min", "", "", positions[1]}) +
			xptRecords(xptRows8+count, rows)
	}
	rows := number + "abc" + number + " d " + number + "   "
	const want = `temperature_max "" ['\x01' '\x01' '\x01'], temperature_min "" ["abc" " d" ""]`

	for name, content := range map[string]string{
		"number on the right":       file("              3", [2]int{0, 8}, rows),
		"number on the left":        file("3", [2]int{0, 8}, rows),
		"number with zeros":         file("000000000000003", [2]int{0, 8}, rows),
		"zeros":                     file("000000000000000000000000000000", [2]int{0, 8}, rows),
		"no number":                 file("", [2]int{0, 8}, rows),
		"positions from 1":          file("3", [2]int{1, 9}, rows),
		"positions of another file": file("3", [2]int{16, 0}, rows),
	} {
		iod := xptRead(content)
		if iod.Error != nil {
			t.Errorf("%s: %v", name, iod.Error)
			continue
		}
		if got := strings.ReplaceAll(xptSummary(iod), "%!q(float64=1)", `'\x01'`); got != want {
			t.Errorf("%s: expected %s, got %s", name, want, got)
		}
	}
}

// Bytes without a meaning do not change what is read.
func Test_IoXpt_UnusedBytes(t *testing.T) {
	text := xptVariable{2, 3, "name", "", "", 0}
	const want = `name "" ["abc"]`

	// The versions 5 and 6 do not use the bytes of the long name.
	file := xptHead5("T", text) + xptRecords("abc")
	from := strings.Index(file, "name") - 8
	for _, name := range []string{"garbage", "\xff\xff"} {
		if got := xptSummary(xptRead(file[:from+88] + name + file[from+88+len(name):])); got != want {
			t.Errorf("version 5: expected %s, got %s", want, got)
		}
	}

	// A program that does not know the long name leaves zeros there.
	file = xptHead8("T", text) + xptRecords(xptRows8+"1", "abc")
	from = strings.Index(file, "name") - 8
	if got := xptSummary(xptRead(file[:from+88] + strings.Repeat("\x00", 32) + file[from+88+32:])); got != want {
		t.Errorf("version 8: expected %s, got %s", want, got)
	}

	// The start of another data set is the start of a record. Here it is a text.
	header := "HEADER RECORD*******MEMBER  HEADER RECORD!!!!!!!"
	got := xptSummary(xptRead(xptHead5("T", xptVariable{2, 50, "name", "", "", 0}) + xptRecords(padRight("a", 50)+padRight(header, 50)+padRight("b", 50))))
	if want := `name "" ["a" "` + header + `" "b"]`; got != want {
		t.Errorf("expected %s, got %s", want, got)
	}
}

// A file can have no rows. A text column can have no bytes.
func Test_IoXpt_NothingToRead(t *testing.T) {
	for name, content := range map[string]string{
		"no columns":                      xptHead5("T"),
		"no columns, version 8":           xptHead8("T") + xptRecords(xptRows8+"3"),
		"no rows":                         xptHead5("T", xptVariable{2, 3, "a", "", "", 0}),
		"no rows, numbers":                xptHead5("T", xptVariable{1, 8, "a", "", "", 0}),
		"no rows, version 8":              xptHead8("T", xptVariable{2, 3, "a", "", "", 0}) + xptRecords(xptRows8+"0"),
		"text without bytes":              xptHead5("T", xptVariable{2, 0, "a", "", "", 0}) + xptRecords("x"),
		"text without bytes, version 8":   xptHead8("T", xptVariable{2, 0, "a", "", "", 0}) + xptRecords(xptRows8+"3", "x"),
		"no rows because of the settings": "",
	} {
		iod := xptRead(content)
		if content == "" {
			iod = FromXpt(ctx).SetReader(strings.NewReader(xptSamples()["version 5"])).SetMaxObservations(0).Read()
		}
		if iod.Error != nil || iod.NRows() != 0 {
			t.Errorf("%s: expected no rows, got %s, error %v", name, xptSummary(iod), iod.Error)
		}
	}

	content := xptHead5("T", xptVariable{2, 0, "a", "", "", 0}, xptVariable{2, 1, "b", "", "", 0}) + xptRecords("xy")
	if got, want := xptSummary(xptRead(content)), `a "" ["" ""], b "" ["x" "y"]`; got != want {
		t.Errorf("expected %s, got %s", want, got)
	}
}

// The labels can end at the end of a record. Then there can be an empty record behind
// them, or not.
func Test_IoXpt_LongLabels(t *testing.T) {
	variables := []xptVariable{{2, 1, "first", "a label", "", 0}, {2, 1, "second", "this label has more than 40 character", "", 1}}
	label := func(number int, texts ...string) string {
		b := binary.BigEndian.AppendUint16(nil, uint16(number))
		for _, text := range texts {
			b = binary.BigEndian.AppendUint16(b, uint16(len(text)))
		}
		return string(b) + strings.Join(texts, "")
	}
	data := xptRecords(xptRows8+"2", "abcd")

	for length := 41; length < 41+160; length++ {
		long := strings.Repeat("x", length-1) + "y"
		want := `first "a label" ["a" "c"], second "` + long + `" ["b" "d"]`
		for name, labels := range map[string]string{
			"V8": xptRecords("HEADER RECORD*******LABELV8 HEADER RECORD!!!!!!!1", label(2, "second", long)),
			"V8 and an empty record": xptRecords("HEADER RECORD*******LABELV8 HEADER RECORD!!!!!!!1    ", label(2, "second", long),
				strings.Repeat(" ", 80)),
			"V9": xptRecords("HEADER RECORD*******LABELV9 HEADER RECORD!!!!!!!00002",
				label(1, "first", "", "my_long_format8.", "my_long_informat8.2")+label(2, "second", long, "", "my_long_informat8.")),
		} {
			if got := xptSummary(xptRead(xptHead8("T", variables...) + labels + data)); got != want {
				t.Fatalf("%s, %d bytes: expected %s, got %s", name, length, want, got)
			}
		}
	}
}

// A file can have more than one data set. The reader returns the first one. It took the
// others for rows.
func Test_IoXpt_TwoDataSets(t *testing.T) {
	text := xptVariable{2, 20, "text", "", "", 0}
	first := xptRecords(padRight("a", 20) + padRight("b", 20) + padRight("c", 20) + padRight("d", 20) + padRight("e", 20))
	second := xptMember5("B", text) + xptRecords("other")
	const want = `text "" ["a" "b" "c" "d" "e"]`

	if got := xptSummary(xptRead(xptHead5("A", text) + first + second)); got != want {
		t.Errorf("version 5: expected %s, got %s", want, got)
	}
	second = strings.ReplaceAll(second, "*******MEMBER  HEADER", "*******MEMBV8  HEADER")
	if got := xptSummary(xptRead(xptHead8("A", text) + xptRecords(xptRows8, first) + second)); got != want {
		t.Errorf("version 8: expected %s, got %s", want, got)
	}
}

// The versions 5 and 6 have no number of rows. A row of spaces at the end can be a row
// or a part of the last record. It is a row when a file without it would be shorter.
func Test_IoXpt_BlankRowsAtTheEnd(t *testing.T) {
	for length := 1; length <= 170; length++ {
		for blanks := 0; blanks <= 100; blanks++ {
			rows := 1 + blanks
			content := xptHead5("T", xptVariable{2, length, "text", "", "", 0}) + xptRecords("x"+strings.Repeat(" ", rows*length-1))
			iod := xptRead(content)
			if iod.Error != nil {
				t.Fatal(iod.Error)
			}
			least := rows // the number of rows that the file must have
			for least > 1 && (least-1)*length > (rows*length-1)/80*80 {
				least--
			}
			if got := iod.NRows(); got != least || length >= 80 && got != rows {
				t.Fatalf("%d rows of %d bytes: expected %d rows, got %d", rows, length, least, got)
			}
		}
	}

	// A number is never blank, so here the spaces are not rows.
	content := xptHead5("T", xptVariable{1, 8, "number", "", "", 0}) + xptRecords("A\x10\x00\x00\x00\x00\x00\x00", strings.Repeat(" ", 800))
	if got, want := xptSummary(xptRead(content)), `number "" [%!q(float64=1)]`; got != want {
		t.Errorf("expected %s, got %s", want, got)
	}
}

// A number can have less than 8 bytes. The others are zero.
func Test_IoXpt_ShortNumbers(t *testing.T) {
	for length := 2; length <= 8; length++ {
		rows := ""
		for _, bytes := range []string{"A\x10\x00\x00\x00\x00\x00\x00", "B\x64\x00\x00\x00\x00\x00\x00", ".\x00\x00\x00\x00\x00\x00\x00", "Z\x00\x00\x00\x00\x00\x00\x00"} {
			rows += bytes[:length] + "x"
		}
		content := xptHead5("T", xptVariable{1, length, "a", "", "", 0}, xptVariable{2, 1, "b", "", "", length}) + xptRecords(rows)
		iod := xptRead(content)
		if iod.Error != nil {
			t.Fatal(iod.Error)
		}
		if got, want := elements(iod.Series[0]), []any{1.0, 100.0, nil, nil}; !reflect.DeepEqual(got, want) {
			t.Errorf("%d bytes: expected %v, got %v", length, want, got)
		}
	}
}

// A file that is cut off is an error. The reader crashed, or filled the missing part
// with zeros. In the versions 5 and 6 nobody can see that whole rows are missing.
func Test_IoXpt_CutOff(t *testing.T) {
	files := xptSamples()
	files["labels"] = xptHead8("T", xptVariable{2, 1, "a", "", "", 0}) +
		xptRecords("HEADER RECORD*******LABELV8 HEADER RECORD!!!!!!!1", "\x00\x01\x00\x01\x00\x32a"+strings.Repeat("b", 50), xptRows8+"3", "xyz")

	for name, content := range files {
		all := xptSummary(xptRead(content))
		for n := 0; n < len(content); n++ {
			iod := xptReadExactly(content[:n])
			if iod.Error != nil {
				continue
			}
			onlyPadding := strings.Trim(content[n:], " ") == ""
			switch got := xptSummary(iod); {
			case onlyPadding && got == all:
			case name == "version 5" && (n-(len(content)-80))%16 == 0: // whole rows
			default:
				t.Errorf("%s: %d of %d bytes: expected an error, got %s", name, n, len(content), got)
			}
		}
	}
}

// A damaged file can give an error or other data, but the reader does not crash.
func Test_IoXpt_Damaged(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for name, content := range xptSamples() {
		for i := 0; i < 5000; i++ {
			damaged := []byte(content)
			for j := 0; j <= rng.Intn(3); j++ {
				position := rng.Intn(len(damaged))
				switch rng.Intn(3) {
				case 0:
					damaged[position] = byte(rng.Intn(256))
				case 1:
					damaged[position] = byte('0' + rng.Intn(10))
				case 2:
					damaged[position] = 0xFF
				}
			}
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("%s: %v in\n%q", name, r, damaged)
					}
				}()
				xptReadExactly(string(damaged))
			}()
		}
	}

	// The wrong number of columns or labels is an error.
	one := xptVariable{2, 1, "a", "", "", 0}
	for _, count := range []string{"0000009999", "0000000002", "-000000001", "          "} {
		content := strings.Replace(xptHead5("T", one)+xptRecords("x"), "!0000000001", "!"+count, 1)
		if iod := xptReadExactly(content); iod.Error == nil {
			t.Errorf("%s columns: expected an error, got %s", count, xptSummary(iod))
		}
	}
	for _, labels := range []string{"2", "99999999"} {
		content := xptHead8("T", one) + xptRecords("HEADER RECORD*******LABELV8 HEADER RECORD!!!!!!!"+labels, "\x00\x01\x00\x01\x00\x01ab", xptRows8+"1", "x")
		if iod := xptReadExactly(content); iod.Error == nil {
			t.Errorf("%s labels: expected an error, got %s", labels, xptSummary(iod))
		}
	}

	// A label for a column that is not in the file is ignored.
	for _, number := range []string{"\x00\x00", "\x00\x02", "\xff\xff"} {
		content := xptHead8("T", one) + xptRecords("HEADER RECORD*******LABELV8 HEADER RECORD!!!!!!!1", number+"\x00\x01\x00\x01ab", xptRows8+"1", "x")
		if got, want := xptSummary(xptReadExactly(content)), `a "" ["x"]`; got != want {
			t.Errorf("label for %q: expected %s, got %s", number, want, got)
		}
	}

	// The wrong length of a column is an error, and so is another type.
	for _, v := range []xptVariable{{1, 0, "a", "", "", 0}, {1, 9, "a", "", "", 0}, {1, -1, "a", "", "", 0}, {2, -1, "a", "", "", 0}, {0, 8, "a", "", "", 0}, {3, 8, "a", "", "", 0}} {
		content := xptHead5("T", v, xptVariable{2, 80 - v.length, "b", "", "", 0}) + xptRecords(strings.Repeat("A\x10\x00\x00\x00\x00\x00\x00", 40))
		if iod := xptReadExactly(content); iod.Error == nil {
			t.Errorf("type %d with %d bytes: expected an error, got %s", v.kind, v.length, xptSummary(iod))
		}
	}

	// The versions 8 and 9 say how long the description of a column is.
	if iod := xptRead(strings.Replace(xptSamples()["version 8"], "1600000000140", "1600000000136", 1)); iod.Error == nil {
		t.Error("descriptions of 136 bytes: expected an error")
	}
	for _, c := range []struct {
		sample  string
		version XptVersionType
	}{{"version 5", 0}, {"version 5", 4}, {"version 5", 7}, {"version 5", 99}, {"version 5", 8}, {"version 5", 9}, {"version 8", 5}, {"version 9", 6}} {
		if iod := FromXpt(ctx).SetReader(strings.NewReader(xptSamples()[c.sample])).SetVersion(c.version).Read(); iod.Error == nil {
			t.Errorf("a file of %s read as version %d: expected an error, got %s", c.sample, c.version, xptSummary(iod))
		}
	}
}

// A reader can be used for more than one file. With SetVersion it returned the first
// file again, and one file changed the limit of SetMaxObservations for the next.
func Test_IoXpt_ReaderIsUsedAgain(t *testing.T) {
	text := xptVariable{2, 1, "text", "", "", 0}
	file := func(rows string) string {
		path := filepath.Join(t.TempDir(), "a.xpt")
		if err := os.WriteFile(path, []byte(xptHead8("T", text)+xptRecords(fmt.Sprintf("%s%d", xptRows8, len(rows)), rows)), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	small, large := file("a"), file("bcdefgh")

	for name, reader := range map[string]func() *XptReader{
		"found":  func() *XptReader { return FromXpt(ctx) },
		"set":    func() *XptReader { return FromXpt(ctx).SetVersion(XPT_VERSION_8) },
		"5 rows": func() *XptReader { return FromXpt(ctx).SetMaxObservations(5) },
		"0 rows": func() *XptReader { return FromXpt(ctx).SetMaxObservations(0) },
	} {
		r := reader()
		for _, path := range []string{small, large, small, large} {
			got, want := xptSummary(r.SetPath(path).Read()), xptSummary(reader().SetPath(path).Read())
			if got != want || want == "error" {
				t.Errorf("%s: expected %s, got %s", name, want, got)
			}
		}
	}

	if got, want := xptSummary(FromXpt(ctx).SetPath(large).SetMaxObservations(5).Read()), `text "" ["b" "c" "d" "e" "f"]`; got != want {
		t.Errorf("expected %s, got %s", want, got)
	}
	if iod := FromXpt(ctx).SetReader(&failingReader{bytes.NewReader([]byte(xptSamples()["version 5"]))}).Read(); !errors.Is(iod.Error, errNoSpace) {
		t.Errorf("expected the error of the reader, got %v", iod.Error)
	}
}

// failingReader returns an error in place of the end.
type failingReader struct{ r *bytes.Reader }

func (f *failingReader) Read(p []byte) (int, error) {
	n, err := f.r.Read(p)
	if err != nil {
		err = errNoSpace
	}
	return n, err
}
