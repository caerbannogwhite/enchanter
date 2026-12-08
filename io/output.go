package io

import (
	"bufio"
	"fmt"
	"io"
	"os"
)

// writeOutput calls write with an output that goes to the file at the path, or to the
// writer when the path is empty. The name is for the errors.
//
// It returns the first error of the output, also when the write function does not
// return it. The file is opened right away, so the data must be checked before.
func writeOutput(name, path string, writer io.Writer, write func(out io.Writer) error) error {
	if path != "" {
		// os.Create truncates the file. See #22.
		file, err := os.Create(path)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		return writeAndClose(file, write)
	}
	if writer == nil {
		return fmt.Errorf("%s: no writer specified", name)
	}
	return writeBuffered(writer, write)
}

// writeAndClose writes to the file and closes it. Some file systems only write the
// data when the file is closed, so an error of Close means that the file is damaged.
func writeAndClose(file io.WriteCloser, write func(out io.Writer) error) error {
	err := writeBuffered(file, write)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	return err
}

func writeBuffered(writer io.Writer, write func(out io.Writer) error) error {
	// A bufio.Writer keeps its first error, and Flush returns it.
	out := bufio.NewWriter(writer)
	if err := write(out); err != nil {
		return err
	}
	return out.Flush()
}
