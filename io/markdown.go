package io

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/meta"
)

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

	if w.path != "" {
		file, err := os.Create(w.path)
		if err != nil {
			return err
		}
		defer file.Close()
		w.writer = file
	}

	if w.writer == nil {
		return fmt.Errorf("writeMarkDown: no writer specified")
	}

	err := writeMarkDown(w.ioData, w.writer, w.header, w.index, w.naText)
	if err != nil {
		return err
	}

	return nil
}

// markdownEscaper keeps a text inside its cell. A | would end the cell and a line
// break would end the row.
var markdownEscaper = strings.NewReplacer(`\`, `\\`, "|", `\|`, "\r\n", "<br>", "\n", "<br>", "\r", "<br>")

func writeMarkDown(ioData *IoData, writer io.Writer, header, index bool, naText string) error {
	var buff strings.Builder
	if header {
		buff.WriteString("|")
		if index {
			buff.WriteString(" |")
		}

		for _, col := range ioData.SeriesMeta {
			buff.WriteString("**" + markdownEscaper.Replace(col.Name) + "**|")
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
			buff.WriteString(markdownEscaper.Replace(text) + "|")
		}
		buff.WriteString("\n")
	}

	_, err := io.WriteString(writer, buff.String())
	return err
}
