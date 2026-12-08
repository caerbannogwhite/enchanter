package io

import (
	"bytes"
	"encoding/xml"
	"os"
	"reflect"
	"testing"

	"github.com/caerbannogwhite/enchanter/series"
)

func Test_IoHtml_ValidWrite(t *testing.T) {
	iod := NewIoData(ctx)

	iod.AddSeries(series.NewSeriesFloat64([]float64{1, 2, 3}, nil, false, ctx), SeriesMeta{Name: "a"})
	iod.AddSeries(series.NewSeriesString([]string{"a", "b", "c"}, nil, false, ctx), SeriesMeta{Name: "b"})

	err := iod.ToHtml().
		SetPath("test.html").
		Write()

	if err != nil {
		t.Error(err.Error())
	}

	_, err = os.Stat("test.html")
	if err != nil {
		t.Error(err.Error())
	}

	err = os.Remove("test.html")
	if err != nil {
		t.Error(err.Error())
	}
}

// Text is text in an HTML table, also when it looks like a tag. A tag in the
// data used to become part of the page, and a script would run.
func Test_IoHtml_WriteKeepsTheText(t *testing.T) {
	texts := []string{"plain", "AT&T <new>", "a < b && c > d", `"double" and 'single'`, "&lt;", "é",
		"<script>alert(1)</script>", "</td></tr></table>", ""}

	iod := NewIoData(ctx)
	want := [][]string{{}}
	for range texts {
		want = append(want, []string{})
	}
	nulls := make([]bool, len(texts))
	nulls[0] = true
	for _, name := range texts {
		iod.AddSeries(series.NewSeriesString(texts, nulls, true, ctx), SeriesMeta{Name: name})
		want[0] = append(want[0], name)
		want[1] = append(want[1], "<NA>")
		for i, text := range texts[1:] {
			want[i+2] = append(want[i+2], text)
		}
	}

	var b bytes.Buffer
	if err := iod.ToHtml().SetNaText("<NA>").SetWriter(&b).Write(); err != nil {
		t.Fatal(err)
	}

	var page struct {
		Names []string `xml:"body>table>thead>tr>th"`
		Rows  []struct {
			Cells []string `xml:"td"`
		} `xml:"body>table>tbody>tr"`
	}
	if err := xml.Unmarshal(b.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	got := [][]string{page.Names}
	for _, row := range page.Rows {
		got = append(got, row.Cells)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("expected %q\ngot      %q", want, got)
	}
}
