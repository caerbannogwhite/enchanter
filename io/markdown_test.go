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
// meaning of the character after it, and <br> is a line break. The spaces around a
// text are not a part of it.
func markdownTable(text string) [][]string {
	rows := [][]string{}
	for _, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		cells, cell := []string{}, []byte{}
		for i := 1; i < len(line); i++ { // after the left border
			switch {
			case line[i] == '|':
				cells = append(cells, strings.Trim(strings.ReplaceAll(string(cell), "<br>", "\n"), " "))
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
		bold := "**" + strings.ReplaceAll(name, "\r\n", "\n") + "**"
		if strings.TrimSpace(name) == "" {
			bold = ""
		}
		want[0] = append(want[0], bold)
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

// A text shows as it is. A tag in the data was a part of the page, and 2*3*4 was shown as
// 234, with the 3 in italics. A backslash is only added where the character has a meaning.
func Test_IoMarkDown_WriteSpecialCharacters(t *testing.T) {
	for text, want := range map[string]string{
		"user_id":              "user_id",
		"a_1_b":                "a_1_b",
		"_a_":                  `\_a\_`,
		"__init__":             `\_\_init\_\_`,
		"a _b_ c":              `a \_b\_ c`,
		"\u00e9_\u00e8_\u00e9": "\u00e9\\_\u00e8\\_\u00e9",
		"2*3*4":                `2\*3\*4`,
		"**bold**":             `\*\*bold\*\*`,
		"`code`":               "\\`code\\`",
		"~~gone~~":             `\~\~gone\~\~`,
		"[a](b)":               `\[a](b)`,
		"![a](b)":              `!\[a](b)`,
		"<b>":                  `\<b>`,
		"</td>":                `\</td>`,
		"<!--":                 `\<!--`,
		"<?x?>":                `\<?x?>`,
		"a < b > c":            "a < b > c",
		"<5":                   "<5",
		"a<":                   "a<",
		"R&D":                  "R&D",
		"&lt;":                 `\&lt;`,
		"&#60;":                `\&#60;`,
		"a & b; c &amp;":       `a \& b; c \&amp;`,
		"# 1. - + ! > ()":      "# 1. - + ! > ()",
		"<5@a.b>":              `\<5@a.b>`,
		"<B>":                  `\<B>`,
		"A_B_C":                "A_B_C",
		"a\rb":                 "a<br>b",
		// These characters need a second one.
		"_id":     "_id",
		"~5":      "~5",
		"5` long": "5` long",
		// In a web address a backslash would be a part of the link, and also directly
		// after it.
		"http://a.b<c>":            "<http://a.b>" + `\<c>`,
		"http://a.b>*c*":           "<http://a.b>>" + `\*c\*`,
		"<http://a.b>":             `\<<http://a.b>>`,
		"http://a.b <c>":           `http://a.b \<c>`,
		"https://go.dev/doc":       "https://go.dev/doc",
		"http://a.b/user_id/~me":   "http://a.b/user_id/~me",
		"http://a.b/~me/~you":      "<http://a.b/~me/~you>",
		"see HTTPS://a.b/_c_ _d_":  `see <HTTPS://a.b/_c_> \_d\_`,
		"ftp://a.b/* http://a.b/*": "<ftp://a.b/*> <http://a.b/*>",
		"http://a.b/x|y":           `<http://a.b/x\|y>`,
		"http://a.b/*www.c.d":      "<http://a.b/*www.c.d>",
		"http://a.b/* http://c.d":  "<http://a.b/*> http://c.d",
		"_http://a.b/x_":           `\_<http://a.b/x_>`,
		"<http://a.b/*>":           `\<<http://a.b/*>>`,
		"a\nhttp://a.b/*\r\n*":     `a<br><http://a.b/*><br>\*`,
		// This is not possible for these addresses. They are not links.
		`http://a.b/\;www.c.d`:  `http\://a.b/\\;www\.c.d`,
		"www.a.b/user_id":       "www.a.b/user_id",
		"www.a.b/_c_ _d_":       `www\.a.b/\_c\_ \_d\_`,
		"WWW.a.b<c>":            `WWW\.a.b\<c>`,
		"www.a.b>*":             `www\.a.b>\*`,
		`http://a.b\`:           `http\://a.b\\ `,
		`https://a.b/x\|y`:      `https\://a.b/x\\\|y`,
		"http://a.b/?c&lt;d*":   `http\://a.b/?c\&lt;d\*`,
		"http://a.b/*;www.c.d*": `http\://a.b/\*;www\.c.d\*`,
		// Some programs take \\| for an escaped |.
		`C:\`:      `C:\\ `,
		`C:\a`:     `C:\\a`,
		"|":        `\|`,
		"\\\na":    `\\<br>a`,
		"a\r\r\nb": "a<br><br>b",
	} {
		iod := NewIoData(ctx)
		iod.AddSeries(series.NewSeriesString([]string{text}, nil, false, ctx), SeriesMeta{Name: text})
		var b bytes.Buffer
		if err := iod.ToMarkdown().SetHeader(true).SetWriter(&b).Write(); err != nil {
			t.Fatal(err)
		}
		if want := "|**" + strings.TrimSuffix(want, " ") + "**|\n|:----|\n|" + want + "|\n"; b.String() != want {
			t.Errorf("%q: expected %q, got %q", text, want, b.String())
		}
	}
}

// Two stars without a text between them are shown as stars, and so are stars next to a
// space.
func Test_IoMarkDown_WriteNames(t *testing.T) {
	for name, want := range map[string]string{"": "", "  ": "", " a ": "**a**", "a b": "**a b**", "\ta\n": "**a**", "*": `**\***`} {
		iod := NewIoData(ctx)
		iod.AddSeries(series.NewSeriesInt64(nil, nil, false, ctx), SeriesMeta{Name: name})
		var b bytes.Buffer
		if err := iod.ToMarkdown().SetHeader(true).SetWriter(&b).Write(); err != nil {
			t.Fatal(err)
		}
		if want := "|" + want + "|\n|----:|\n"; b.String() != want {
			t.Errorf("%q: expected %q, got %q", name, want, b.String())
		}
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
