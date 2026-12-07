package io

import (
	"bytes"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/caerbannogwhite/enchanter/series"
)

func Test_IoMarkDown_ValidWrite(t *testing.T) {
	iod := NewIoData(ctx)

	iod.AddSeries(series.NewSeriesFloat64([]float64{1, 2, 3}, nil, false, ctx), SeriesMeta{Name: "a"})
	iod.AddSeries(series.NewSeriesString([]string{"a", "b", "c"}, nil, false, ctx), SeriesMeta{Name: "b"})

	err := iod.ToMarkdown().
		SetPath("test.md").
		Write()

	if err != nil {
		t.Error(err.Error())
	}

	_, err = os.Stat("test.md")
	if err != nil {
		t.Error(err.Error())
	}

	err = os.Remove("test.md")
	if err != nil {
		t.Error(err.Error())
	}
}

// markdownTable splits a Markdown table into cells. A backslash takes away the
// meaning of the character after it, and <br> is a line break.
func markdownTable(text string) [][]string {
	rows := [][]string{}
	for _, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		cells, cell := []string{}, []byte{}
		for i := 1; i < len(line); i++ { // after the left border
			switch {
			case line[i] == '|':
				cells = append(cells, strings.ReplaceAll(string(cell), "<br>", "\n"))
				cell = cell[:0]
				continue
			case line[i] == '\\' && i+1 < len(line):
				i++
			}
			cell = append(cell, line[i])
		}
		rows = append(rows, cells)
	}
	return rows
}

// Every cell of a Markdown table stays in its column and its row. A | in a text
// used to add a column, and a line break used to add a row.
func Test_IoMarkDown_WriteKeepsTheText(t *testing.T) {
	texts := []string{"plain", "a|b", "|", `C:\`, `C:\dir`, `a\|b`, `\\|`, "two\nlines", "two\r\nlines", "\n", "é|è", ""}

	iod := NewIoData(ctx)
	want := [][]string{{}, {}}
	for range texts {
		want = append(want, []string{})
	}
	nulls := make([]bool, len(texts))
	nulls[0] = true
	for _, name := range texts {
		iod.AddSeries(series.NewSeriesString(texts, nulls, true, ctx), SeriesMeta{Name: name})
		want[0] = append(want[0], "**"+strings.ReplaceAll(name, "\r\n", "\n")+"**")
		want[1] = append(want[1], ":----")
		want[2] = append(want[2], "|NA|")
		for i, text := range texts[1:] {
			want[i+3] = append(want[i+3], strings.ReplaceAll(text, "\r\n", "\n"))
		}
	}

	var b bytes.Buffer
	if err := iod.ToMarkdown().SetHeader(true).SetNaText("|NA|").SetWriter(&b).Write(); err != nil {
		t.Fatal(err)
	}
	if got := markdownTable(b.String()); !reflect.DeepEqual(got, want) {
		t.Errorf("expected %q\ngot      %q", want, got)
	}
}

// The output for text without special characters, with and without an index.
func Test_IoMarkDown_WritePlainText(t *testing.T) {
	iod := NewIoData(ctx)
	iod.AddSeries(series.NewSeriesString([]string{"x", "y"}, []bool{false, true}, false, ctx), SeriesMeta{Name: "text"})
	iod.AddSeries(series.NewSeriesFloat64([]float64{1.5, -2}, nil, false, ctx), SeriesMeta{Name: "number"})

	for index, want := range map[bool]string{
		false: "|**text**|**number**|\n|:----|----:|\n|x|1.5|\n|Na|-2|\n",
		true:  "| |**text**|**number**|\n|----:|:----|----:|\n|0|x|1.5|\n|1|Na|-2|\n",
	} {
		var b bytes.Buffer
		if err := iod.ToMarkdown().SetHeader(true).SetIndex(index).SetWriter(&b).Write(); err != nil {
			t.Fatal(err)
		}
		if got := b.String(); got != want {
			t.Errorf("index %v:\nexpected %q\ngot      %q", index, want, got)
		}
	}
}
