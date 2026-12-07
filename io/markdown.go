package io

import (
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/meta"
)

// MarkDownWriter writes a Markdown table. Every text is shown as it is: characters that
// have a meaning in Markdown or HTML get a backslash, and a line break becomes a <br>.
type MarkDownWriter struct {
	header bool
	index  bool
	types  bool
	path   string
	naText string
	writer io.Writer
	ioData *IoData
}

func NewMarkDownWriter() *MarkDownWriter {
	return &MarkDownWriter{
		header: true,
		index:  false,
		path:   "",
		naText: enchanter.NA_TEXT,
		writer: nil,
		ioData: nil,
	}
}

func (w *MarkDownWriter) SetHeader(header bool) *MarkDownWriter {
	w.header = header
	return w
}

func (w *MarkDownWriter) SetIndex(index bool) *MarkDownWriter {
	w.index = index
	return w
}

func (w *MarkDownWriter) SetPath(path string) *MarkDownWriter {
	w.path = path
	return w
}

func (w *MarkDownWriter) SetNaText(naText string) *MarkDownWriter {
	w.naText = naText
	return w
}

func (w *MarkDownWriter) SetWriter(writer io.Writer) *MarkDownWriter {
	w.writer = writer
	return w
}

func (w *MarkDownWriter) SetIoData(ioData *IoData) *MarkDownWriter {
	w.ioData = ioData
	return w
}

func (w *MarkDownWriter) Write() error {
	if w.ioData == nil {
		return fmt.Errorf("writeMarkDown: no ioData specified")
	}

	if w.ioData.Error != nil {
		return w.ioData.Error
	}

	return writeOutput("writeMarkDown", w.path, w.writer, func(out io.Writer) error {
		return writeMarkDown(w.ioData, out, w.header, w.index, w.naText)
	})
}

// markdownLink finds the start of a web address. GitHub and other programs make a link of
// the text from there up to a space or a <.
var markdownLink = regexp.MustCompile(`(?i)(?:https?|ftp)://|www\.`)

// markdownText returns a text in a form that is shown as it is. A character that has a
// meaning in Markdown gets a backslash, and a line break becomes a <br>.
//
// In a web address the backslash would be a part of the link. An address with such a
// character gets a < and a > instead. Where this is not possible, a backslash in http\://
// or www\. makes it a text without a link.
func markdownText(text string) string {
	if !strings.ContainsAny(text, "\\|*[_`~<&\r\n") {
		return text
	}

	// These characters need a second one, or another one after them.
	underscores, backticks, tildes := strings.Count(text, "_"), strings.Count(text, "`"), strings.Count(text, "~")
	lastSemicolon, lastAt := strings.LastIndexByte(text, ';'), strings.LastIndexByte(text, '@')

	at := func(i int) byte {
		if i < 0 || i >= len(text) {
			return 0
		}
		return text[i]
	}
	isLetter := func(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }
	isWord := func(c byte) bool { return isLetter(c) || c >= '0' && c <= '9' }

	hasMeaning := func(i int) bool {
		switch text[i] {
		case '\\', '|', '*', '[':
			return true
		case '`':
			return backticks > 1
		case '~':
			return tildes > 1
		case '_': // not inside a word
			return underscores > 1 && !(isWord(at(i-1)) && isWord(at(i+1)))
		case '<': // a tag, or an address such as <a@b.c>
			return isLetter(at(i+1)) || strings.IndexByte("/!?", at(i+1)) >= 0 || i < lastAt
		case '&': // a character such as &lt;
			return i < lastSemicolon
		}
		return false
	}

	var b strings.Builder
	write := func(from, to int) {
		for i := from; i < to; i++ {
			switch {
			case text[i] == '\r' && at(i+1) == '\n':
			case text[i] == '\r' || text[i] == '\n':
				b.WriteString("<br>")
			case hasMeaning(i):
				b.WriteByte('\\')
				b.WriteByte(text[i])
			default:
				b.WriteByte(text[i])
			}
		}
	}

	pos := 0
	end, special, brackets := 0, false, false // of the last address
	for _, link := range markdownLink.FindAllStringIndex(text, -1) {
		start := link[0]
		if start < pos {
			continue // it is a part of the last address
		}
		if start >= end {
			special = false
			for end = start; at(end) > ' ' && at(end) != 0x7f && at(end) != '<' && at(end) != '>'; end++ {
				special = special || hasMeaning(end)
			}
			special = special || at(end) == '<' || at(end) == '>'
			brackets = !strings.ContainsAny(text[start:end], `\;`)
		}
		if !special {
			continue
		}

		write(pos, start)
		if mark := start + strings.IndexAny(text[start:], ":."); text[mark] == ':' && brackets {
			b.WriteString("<" + strings.ReplaceAll(text[start:end], "|", `\|`) + ">")
			pos = end
		} else {
			write(start, mark)
			b.WriteString(`\`)
			pos = mark
		}
	}
	write(pos, len(text))
	return b.String()
}

func writeMarkDown(ioData *IoData, writer io.Writer, header, index bool, naText string) error {
	var buff strings.Builder
	if header {
		buff.WriteString("|")
		if index {
			buff.WriteString(" |")
		}

		for _, col := range ioData.SeriesMeta {
			// The stars have no meaning next to a space, or without a text between them.
			if name := strings.TrimSpace(col.Name); name != "" {
				buff.WriteString("**" + markdownText(name) + "**")
			}
			buff.WriteString("|")
		}
		buff.WriteString("\n")
	}

	buff.WriteString("|")
	if index {
		buff.WriteString("----:|")
	}

	for _, t := range ioData.Types() {
		switch t.GetDefaultJustification() {
		case meta.JUSTIFY_LEFT:
			buff.WriteString(":----|")
		case meta.JUSTIFY_RIGHT:
			buff.WriteString("----:|")
		case meta.JUSTIFY_CENTER:
			buff.WriteString(":---:|")
		}
	}
	buff.WriteString("\n")

	for i := 0; i < ioData.NRows(); i++ {
		buff.WriteString("|")
		if index {
			fmt.Fprintf(&buff, "%d|", i)
		}

		for _, s := range ioData.Series {
			text := naText
			if !s.IsNull(i) {
				text = s.GetAsString(i)
			}
			text = markdownText(text)
			buff.WriteString(text)
			if strings.HasSuffix(text, `\`) {
				buff.WriteString(" ") // some programs do not end the cell at \\|
			}
			buff.WriteString("|")
		}
		buff.WriteString("\n")
	}

	_, err := io.WriteString(writer, buff.String())
	return err
}
