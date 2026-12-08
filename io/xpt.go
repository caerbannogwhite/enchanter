package io

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"text/template"
	"time"
	"unicode/utf8"

	"github.com/caerbannogwhite/enchanter"
	"github.com/caerbannogwhite/enchanter/series"
)

// https://www.loc.gov/preservation/digital/formats/fdd/fdd000464.shtml

type XptVersionType uint8

const SAS_YEAR_THRESHOLD = 50

const (
	XPT_VERSION_5 XptVersionType = iota + 5
	XPT_VERSION_6
	XPT_VERSION_8 XptVersionType = iota + 6
	XPT_VERSION_9
)

// XptReader reads a SAS transport file of the versions 5 to 9. It returns the first data
// set of the file.
//
// Numbers are read as float64, and numbers with the SAS format DATE as times. A missing
// number is a null, see IsIbmSpecialMissingValue for its label. SAS has no null for
// text, a missing text is empty. The bytes of a text are not changed, because the file
// does not say which encoding they have.
type XptReader struct {
	useSelectedVersion bool
	maxObservations    int
	version            XptVersionType
	byteOrder          binary.ByteOrder
	path               string
	reader             io.Reader
	ctx                *enchanter.Context
}

func NewXptReader(ctx *enchanter.Context) *XptReader {
	return &XptReader{
		useSelectedVersion: false,
		maxObservations:    -1,
		version:            XPT_VERSION_5,
		byteOrder:          binary.BigEndian,
		path:               "",
		reader:             nil,
		ctx:                ctx,
	}
}

func (r *XptReader) SetMaxObservations(maxObservations int) *XptReader {
	r.maxObservations = maxObservations
	return r
}

// SetVersion sets the version of the file. Without it the reader takes the version from
// the first line of the file.
func (r *XptReader) SetVersion(version XptVersionType) *XptReader {
	r.useSelectedVersion = true
	r.version = version
	return r
}

func (r *XptReader) SetByteOrder(byteOrder binary.ByteOrder) *XptReader {
	r.byteOrder = byteOrder
	return r
}

func (r *XptReader) SetPath(path string) *XptReader {
	r.path = path
	return r
}

func (r *XptReader) SetReader(reader io.Reader) *XptReader {
	r.reader = reader
	return r
}

func (r *XptReader) Read() *IoData {
	reader := r.reader
	if r.path != "" {
		file, err := os.Open(r.path)
		if err != nil {
			return &IoData{Error: err}
		}
		defer file.Close()
		reader = file
	}

	if reader == nil {
		return &IoData{Error: fmt.Errorf("XptReader: no reader specified")}
	}

	if r.ctx == nil {
		return &IoData{Error: fmt.Errorf("XptReader: no context specified")}
	}

	content, err := io.ReadAll(reader)
	if err != nil {
		return &IoData{Error: fmt.Errorf("XptReader: %w", err)}
	}

	version := r.version
	if !r.useSelectedVersion {
		version, err = guessXptVersion(content)
		if err != nil {
			return &IoData{Error: err}
		}
	}

	iod, err := r.readXpt(content, version)
	if err != nil {
		return &IoData{Error: fmt.Errorf("XptReader: %w", err)}
	}

	iod.FileMeta.FileSize = int64(len(content))
	iod.FileMeta.FileFormat = FILE_FORMAT_XPT
	if r.path != "" {
		iod.FileMeta.FileName = filepath.Base(r.path)
		iod.FileMeta.FilePath = filepath.Dir(r.path)
		iod.FileMeta.FileExt = filepath.Ext(r.path)
	}
	return iod
}

// XptWriter writes a SAS transport file. The file has the layout of the versions 5 and 6,
// which other programs and all versions of SAS can read. SetVersion does not change it.
//
// Booleans are written as 0 and 1, and durations as a number of seconds. A null in a text
// column is written as an empty text. SAS fills every text with spaces, so spaces at the
// end of a text are lost. Times are not supported.
//
// All numbers in the file are floats. A whole number that a float64 cannot hold, such as
// 2^53 + 1, is an error. Cast the column to text to keep its digits.
//
// The format has 8 bytes for a name. A longer name is cut after the last character that
// fits. Columns that have the same name then are an error.
//
// SAS allows 200 bytes for a text in these versions. The writer takes texts with up to
// 32767 bytes, but SAS may not read a file with a text above 200 bytes.
type XptWriter struct {
	version   XptVersionType
	byteOrder binary.ByteOrder
	path      string
	writer    io.Writer
	ioData    *IoData
}

func NewXptWriter() *XptWriter {
	return &XptWriter{
		version:   XPT_VERSION_8,
		byteOrder: binary.BigEndian,
		path:      "",
		writer:    nil,
		ioData:    nil,
	}
}

func (w *XptWriter) SetVersion(version XptVersionType) *XptWriter {
	w.version = version
	return w
}

func (w *XptWriter) SetByteOrder(byteOrder binary.ByteOrder) *XptWriter {
	w.byteOrder = byteOrder
	return w
}

func (w *XptWriter) SetPath(path string) *XptWriter {
	w.path = path
	return w
}

func (w *XptWriter) SetWriter(writer io.Writer) *XptWriter {
	w.writer = writer
	return w
}

func (w *XptWriter) SetIoData(ioData *IoData) *XptWriter {
	w.ioData = ioData
	return w
}

// Write writes the data. The content is built in memory first, so a file is not
// replaced when the data does not fit the format.
func (w *XptWriter) Write() error {
	if w.ioData == nil {
		return fmt.Errorf("XptWriter: no ioData specified")
	}

	if w.ioData.Error != nil {
		return w.ioData.Error
	}

	switch w.version {
	case XPT_VERSION_5, XPT_VERSION_6, XPT_VERSION_8, XPT_VERSION_9:
	default:
		return fmt.Errorf("XptWriter: unknown SAS version '%d'", w.version)
	}

	var content bytes.Buffer
	if err := w.writeXpt(&content); err != nil {
		return fmt.Errorf("XptWriter: %w", err)
	}

	return writeOutput("XptWriter", w.path, w.writer, func(out io.Writer) error {
		_, err := content.WriteTo(out)
		return err
	})
}

const (
	valueHeaderStart = "HEADER RECORD*******"
	valueSas         = "SAS     "
	valueSasLib      = "SASLIB  "
)

// guessXptVersion returns the version that the first line of the file names.
func guessXptVersion(content []byte) (XptVersionType, error) {
	for _, header := range []struct {
		name    string
		version XptVersionType
	}{
		{"LIBRARY ", XPT_VERSION_5},
		{"LIBV8 ", XPT_VERSION_8},
		{"LIBV9 ", XPT_VERSION_9},
	} {
		if bytes.HasPrefix(content, []byte(valueHeaderStart+header.name)) {
			return header.version, nil
		}
	}
	return 0, fmt.Errorf("guessXptVersion: invalid XPT file")
}

// Technical documentation:
//
// Versions 5 and 6:
// https://support.sas.com/content/dam/SAS/support/en/technical-papers/record-layout-of-a-sas-version-5-or-6-data-set-in-sas-transport-xport-format.pdf
//
// Versions 8 and 9:
// https://support.sas.com/content/dam/SAS/support/en/technical-papers/record-layout-of-a-sas-version-8-or-9-data-set-in-sas-transport-format.pdf

const (
	xptRecordSize  = 80 // every part of a file starts a new record
	xptNamestrSize = 140
)

// namestrV89 describes a column. The versions 5 and 6 do not have the long name and the
// length of the label. Their last 52 bytes have no meaning.
type namestrV89 struct {
	ntype    int16    // VARIABLE TYPE: 1=NUMERIC, 2=CHAR	(bytes: 000 to 002)
	nhfun    int16    // HASH OF NNAME (always 0)			(bytes: 002 to 004)
	nlng     int16    // LENGTH OF VARIABLE IN OBSERVATION	(bytes: 004 to 006)
	nvar0    int16    // VARNUM								(bytes: 006 to 008)
	nname    [8]byte  // NAME OF VARIABLE					(bytes: 008 to 016)
	nlabel   [40]byte // LABEL OF VARIABLE					(bytes: 016 to 056)
	nform    [8]byte  // NAME OF FORMAT						(bytes: 056 to 064)
	nfl      int16    // FORMAT FIELD LENGTH OR 0			(bytes: 064 to 066)
	nfd      int16    // FORMAT NUMBER OF DECIMALS			(bytes: 066 to 068)
	nfj      int16    // 0=LEFT JUSTIFICATION, 1=RIGHT JUST	(bytes: 068 to 070)
	nfill    [2]byte  // (UNUSED, FOR ALIGNMENT AND FUTURE)	(bytes: 070 to 072)
	niform   [8]byte  // NAME OF INPUT FORMAT				(bytes: 072 to 080)
	nifl     int16    // INFORMAT LENGTH ATTRIBUTE			(bytes: 080 to 082)
	nifd     int16    // INFORMAT NUMBER OF DECIMALS		(bytes: 082 to 084)
	npos     int32    // POSITION OF VALUE IN OBSERVATION	(bytes: 084 to 088)
	longname [32]byte // long name for Version 8-style		(bytes: 088 to 120)
	lablen   int16    // length of label					(bytes: 120 to 122)
	rest     [18]byte // remaining fields are irrelevant	(bytes: 122 to 140)

	isDate bool
}

func NewNamestrV89() *namestrV89 {
	return &namestrV89{
		ntype: 0,
		nhfun: 0,
		nlng:  0,
		nvar0: 0,
		nname: [8]byte{' ', ' ', ' ', ' ', ' ', ' ', ' ', ' '},
		nlabel: [40]byte{
			' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ',
			' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ',
			' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ',
			' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ',
			' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ',
		},
		nform:  [8]byte{' ', ' ', ' ', ' ', ' ', ' ', ' ', ' '},
		nfl:    0,
		nfd:    0,
		nfj:    0,
		nfill:  [2]byte{},
		niform: [8]byte{' ', ' ', ' ', ' ', ' ', ' ', ' ', ' '},
		nifl:   0,
		nifd:   0,
		npos:   0,
		rest:   [18]byte{},
	}
}

func (nms *namestrV89) FromBinary(buffer []byte, byteOrder binary.ByteOrder) {
	nms.ntype = int16(byteOrder.Uint16(buffer[0:2]))
	nms.nhfun = int16(byteOrder.Uint16(buffer[2:4]))
	nms.nlng = int16(byteOrder.Uint16(buffer[4:6]))
	nms.nvar0 = int16(byteOrder.Uint16(buffer[6:8]))
	copy(nms.nname[:], buffer[8:16])
	copy(nms.nlabel[:], buffer[16:56])
	copy(nms.nform[:], buffer[56:64])
	nms.nfl = int16(byteOrder.Uint16(buffer[64:66]))
	nms.nfd = int16(byteOrder.Uint16(buffer[66:68]))
	nms.nfj = int16(byteOrder.Uint16(buffer[68:70]))
	copy(nms.nfill[:], buffer[70:72])
	copy(nms.niform[:], buffer[72:80])
	nms.nifl = int16(byteOrder.Uint16(buffer[80:82]))
	nms.nifd = int16(byteOrder.Uint16(buffer[82:84]))
	nms.npos = int32(byteOrder.Uint32(buffer[84:88]))
	copy(nms.longname[:], buffer[88:120])
	nms.lablen = int16(byteOrder.Uint16(buffer[120:122]))
	// copy(nms.rest[:], buffer[122:140])

	if strings.Trim(string(nms.nform[:]), " ") == "DATE" {
		nms.isDate = true
	}
}

func (nms *namestrV89) ToBinary(byteOrder binary.ByteOrder) []byte {
	buffer := make([]byte, 140)

	byteOrder.PutUint16(buffer[0:2], uint16(nms.ntype))
	byteOrder.PutUint16(buffer[2:4], uint16(nms.nhfun))
	byteOrder.PutUint16(buffer[4:6], uint16(nms.nlng))
	byteOrder.PutUint16(buffer[6:8], uint16(nms.nvar0))
	copy(buffer[8:16], nms.nname[:])
	copy(buffer[16:56], nms.nlabel[:])
	copy(buffer[56:64], nms.nform[:])
	byteOrder.PutUint16(buffer[64:66], uint16(nms.nfl))
	byteOrder.PutUint16(buffer[66:68], uint16(nms.nfd))
	byteOrder.PutUint16(buffer[68:70], uint16(nms.nfj))
	copy(buffer[70:72], nms.nfill[:])
	copy(buffer[72:80], nms.niform[:])
	byteOrder.PutUint16(buffer[80:82], uint16(nms.nifl))
	byteOrder.PutUint16(buffer[82:84], uint16(nms.nifd))
	byteOrder.PutUint32(buffer[84:88], uint32(nms.npos))
	copy(buffer[88:120], nms.longname[:])
	byteOrder.PutUint16(buffer[120:122], uint16(nms.lablen))
	// copy(buffer[122:140], nms.rest[:])

	return buffer
}

func (nms *namestrV89) String() string {
	return fmt.Sprintf(
		"NAMESTRv89[\n"+
			"\tntype:    %d\n"+
			"\tnhfun:    %d\n"+
			"\tnlng:     %d\n"+
			"\tnvar0:    %d\n"+
			"\tnname:    %s\n"+
			"\tnlabel:   %s\n"+
			"\tnform:    %s\n"+
			"\tnfl:      %d\n"+
			"\tnfd:      %d\n"+
			"\tnfj:      %d\n"+
			"\tnfill:    %s\n"+
			"\tniform:   %s\n"+
			"\tnifl:     %d\n"+
			"\tnifd:     %d\n"+
			"\tnpos:     %d\n"+
			"\tlongname: %s\n"+
			"\tlablen:   %d\n"+
			"\trest:     %s\n"+
			"]\n",
		nms.ntype,
		nms.nhfun,
		nms.nlng,
		nms.nvar0,
		string(nms.nname[:]),
		string(nms.nlabel[:]),
		string(nms.nform[:]),
		nms.nfl,
		nms.nfd,
		nms.nfj,
		string(nms.nfill[:]),
		string(nms.niform[:]),
		nms.nifl,
		nms.nifd,
		nms.npos,
		string(nms.longname[:]),
		nms.lablen,
		string(nms.rest[:]),
	)
}

func parseSize(content []byte) (int, error) {
	sizeRegex := regexp.MustCompile(`[-+]?[0-9]+`)
	val := sizeRegex.Find(content)
	if val != nil {
		size, err := strconv.Atoi(string(val))
		if err != nil {
			return 0, fmt.Errorf("invalid size '%s'", string(val))
		}
		return size, nil
	}

	return 0, fmt.Errorf("invalid size")
}

// readXpt reads the first data set. The versions 8 and 9 have long names, long labels
// and the number of rows. The rest is the same in all versions.
func (r *XptReader) readXpt(content []byte, version XptVersionType) (*IoData, error) {
	var version8 bool
	switch version {
	case XPT_VERSION_5, XPT_VERSION_6:
	case XPT_VERSION_8, XPT_VERSION_9:
		version8 = true
	default:
		return nil, fmt.Errorf("unknown version '%d'", version)
	}

	const nHeaders = 8
	if len(content) < nHeaders*xptRecordSize {
		return nil, fmt.Errorf("the file ends inside its header")
	}
	header := func(i int) string { return string(content[i*xptRecordSize : (i+1)*xptRecordSize]) }
	trim := func(s string) string { return strings.Trim(s, " \x00") }

	var fileMeta FileMeta
	var err error

	///////////////////////////////////////
	// 1	First header record
	if !strings.HasPrefix(header(0), valueHeaderStart) {
		return nil, fmt.Errorf("invalid header")
	}

	///////////////////////////////////////
	// 2	First real header record
	if !strings.HasPrefix(header(1), valueSas+valueSas+valueSasLib) {
		return nil, fmt.Errorf("invalid first real header")
	}
	fileMeta.SasLibVersion = trim(header(1)[24:32])
	fileMeta.SasOs = header(1)[32:40]
	// ie: 04APR12:22:16:21
	creationDate := trim(header(1)[64:80])
	fileMeta.Created, err = parseSasDate(creationDate)
	if err != nil {
		return nil, fmt.Errorf("invalid creation date '%s'", creationDate)
	}

	///////////////////////////////////////
	// 3	Second real header record
	lastModifiedDate := trim(header(2))
	fileMeta.LastModified, err = parseSasDate(lastModifiedDate)
	if err != nil {
		return nil, fmt.Errorf("invalid last modified date '%s'", lastModifiedDate)
	}

	///////////////////////////////////////
	// 4	Member header records
	if !strings.HasPrefix(header(3), valueHeaderStart) {
		return nil, fmt.Errorf("invalid member header")
	}
	if size, err := parseSize(content[3*xptRecordSize+74 : 3*xptRecordSize+78]); version8 && (err != nil || size != xptNamestrSize) {
		return nil, fmt.Errorf("invalid NAMESTR size '%s'", header(3)[74:78])
	}

	///////////////////////////////////////
	// 5	Member header data
	if version8 {
		fileMeta.SasDsName = trim(header(5)[8:40])
		fileMeta.SasDataVersion = trim(header(5)[48:56])
	} else {
		fileMeta.SasDsName = trim(header(5)[8:16])
		fileMeta.SasDataVersion = trim(header(5)[24:32])
	}

	///////////////////////////////////////
	// 6	Namestr header record
	if !strings.HasPrefix(header(7), valueHeaderStart) {
		return nil, fmt.Errorf("invalid namestr header")
	}
	variablesNumber, err := parseSize([]byte(header(7)[48:58]))
	if err != nil || variablesNumber < 0 {
		return nil, fmt.Errorf("invalid number of variables '%s'", header(7)[48:58])
	}

	///////////////////////////////////////
	// 7	Namestr records
	rest := content[nHeaders*xptRecordSize:]
	if variablesNumber > len(rest)/xptNamestrSize {
		return nil, fmt.Errorf("the file ends before the last of its %d variables", variablesNumber)
	}

	seriesMeta := make([]SeriesMeta, variablesNumber)
	namestrs := make([]namestrV89, variablesNumber)
	rowLen, hasNumbers := 0, false
	for i := range namestrs {
		namestrs[i].FromBinary(rest[i*xptNamestrSize:(i+1)*xptNamestrSize], r.byteOrder)

		seriesMeta[i] = SeriesMeta{
			Name:   trim(string(namestrs[i].nname[:])),
			Label:  trim(string(namestrs[i].nlabel[:])),
			Length: int(namestrs[i].nlng),
		}
		if name := trim(string(namestrs[i].longname[:])); version8 && name != "" {
			seriesMeta[i].Name = name
		}

		switch length := seriesMeta[i].Length; namestrs[i].ntype {
		case 1:
			if length < 1 || length > 8 {
				return nil, fmt.Errorf("variable '%s': a number of %d bytes", seriesMeta[i].Name, length)
			}
			hasNumbers = true
		case 2:
			if length < 0 {
				return nil, fmt.Errorf("variable '%s': a text of %d bytes", seriesMeta[i].Name, length)
			}
		default:
			return nil, fmt.Errorf("invalid variable type '%d'", namestrs[i].ntype)
		}
		rowLen += seriesMeta[i].Length
	}
	rest = nextXptRecord(rest, variablesNumber*xptNamestrSize)

	if version8 {
		if rest, err = readXptLabels(rest, r.byteOrder, seriesMeta); err != nil {
			return nil, err
		}
	}

	///////////////////////////////////////
	// 8	Observation header

	// An empty record can follow labels that end at the end of a record.
	for len(rest) >= xptRecordSize && len(bytes.Trim(rest[:xptRecordSize], " ")) == 0 {
		rest = rest[xptRecordSize:]
	}

	observationHeader := valueHeaderStart + "OBS "
	if version8 {
		observationHeader = valueHeaderStart + "OBSV"
	}
	if len(rest) < xptRecordSize || !bytes.HasPrefix(rest, []byte(observationHeader)) {
		return nil, fmt.Errorf("invalid observation header")
	}

	rows := 0 // not known
	if version8 {
		rows, _ = parseSize(rest[48:63])
	}

	///////////////////////////////////////
	// 9	Data records
	data := rest[xptRecordSize:]
	if rows <= 0 {
		data = firstXptMember(data)
		rows = countXptRows(data, rowLen, hasNumbers)
	}
	if r.maxObservations >= 0 {
		rows = min(rows, r.maxObservations)
	}
	if rowLen == 0 {
		rows = 0
	} else if complete := len(data) / rowLen; rows > complete {
		return nil, fmt.Errorf("the file ends after %d of %d rows", complete, rows)
	}

	// The columns of a row are in the order of the namestr records. SAS does not use
	// the field npos, and there are files with a wrong npos.
	_series := make([]series.Series, variablesNumber)
	position := 0
	for i := range _series {
		length := seriesMeta[i].Length
		value := func(row int) []byte { return data[row*rowLen+position:][:length] }
		nulls := make([]bool, rows)

		if namestrs[i].ntype == 2 {
			texts := make([]string, rows)
			for row := range texts {
				texts[row] = string(bytes.TrimRight(value(row), " "))
			}
			_series[i] = series.NewSeriesString(texts, nulls, false, r.ctx)
		} else {
			numbers := make([]float64, rows)
			for row := range numbers {
				number := make([]byte, 8) // a shorter number has no last bytes
				copy(number, value(row))
				numbers[row], err = NewSasFloat(number).ToIeee(r.byteOrder)
				if err != nil {
					return nil, fmt.Errorf("variable '%s', row %d: %w", seriesMeta[i].Name, row, err)
				}
				nulls[row] = math.IsNaN(numbers[row])
			}
			if namestrs[i].isDate {
				dates := make([]time.Time, rows)
				for row, number := range numbers {
					if !nulls[row] {
						dates[row] = sasNumericToDate(int(number))
					}
				}
				_series[i] = series.NewSeriesTime(dates, nulls, false, r.ctx)
			} else {
				_series[i] = series.NewSeriesFloat64(numbers, nulls, false, r.ctx)
			}
		}

		seriesMeta[i].Type = _series[i].Type()
		position += length
	}

	return &IoData{
		FileMeta:   fileMeta,
		SeriesMeta: seriesMeta,
		Series:     _series,
		ctx:        r.ctx,
	}, nil
}

// nextXptRecord returns the content after the first n bytes and the spaces that fill
// their last record.
func nextXptRecord(content []byte, n int) []byte {
	n = (n + xptRecordSize - 1) / xptRecordSize * xptRecordSize
	return content[min(n, len(content)):]
}

// readXptLabels reads the section for labels with more than 40 bytes, which is not in
// every file. It sets the labels and returns the content after the section.
//
// A label starts with the number of its variable and the lengths of the texts that
// follow: the name, the label and, in a LABELV9 section, the format and the informat.
func readXptLabels(content []byte, byteOrder binary.ByteOrder, seriesMeta []SeriesMeta) ([]byte, error) {
	nTexts := 2
	if bytes.HasPrefix(content, []byte(valueHeaderStart+"LABELV9 ")) {
		nTexts = 4
	} else if !bytes.HasPrefix(content, []byte(valueHeaderStart+"LABELV8 ")) {
		return content, nil
	}

	cutOff := fmt.Errorf("the file ends inside its labels")
	if len(content) < xptRecordSize {
		return nil, cutOff
	}
	labelsNumber, err := parseSize(content[48:xptRecordSize])
	if err != nil {
		return nil, fmt.Errorf("number of labels: %w", err)
	}

	offset := xptRecordSize
	for i := 0; i < labelsNumber; i++ {
		if len(content)-offset < 2+2*nTexts {
			return nil, cutOff
		}
		variable := int(byteOrder.Uint16(content[offset:]))
		lengths := make([]int, nTexts)
		for j := range lengths {
			lengths[j] = int(byteOrder.Uint16(content[offset+2+2*j:]))
		}
		offset += 2 + 2*nTexts

		for j, length := range lengths {
			if len(content)-offset < length {
				return nil, cutOff
			}
			if j == 1 && length > 0 && variable >= 1 && variable <= len(seriesMeta) {
				seriesMeta[variable-1].Label = strings.Trim(string(content[offset:offset+length]), " ")
			}
			offset += length
		}
	}
	return nextXptRecord(content, offset), nil
}

// firstXptMember returns the rows of the first data set. The next data set starts with
// a header in a new record.
func firstXptMember(data []byte) []byte {
	for _, name := range []string{"MEMBER  ", "MEMBV8  "} {
		header := []byte(valueHeaderStart + name + valueHeaderStart[:13])
		for from := 0; ; {
			i := bytes.Index(data[from:], header)
			if i < 0 {
				break
			}
			if from += i; from%xptRecordSize == 0 {
				data = data[:from]
				break
			}
			from++
		}
	}
	return data
}

// countXptRows returns the number of rows in the data of a file that does not have this
// number. Spaces fill the last record. A row of only spaces could also be a part of
// them.
//
// A number is never written as spaces, so the last row with a number ends the data. A
// text can be. Then the data has at least as many rows as it needs to reach the last
// record. SAS counts the rows in the same way.
func countXptRows(data []byte, rowLen int, hasNumbers bool) int {
	if rowLen == 0 {
		return 0
	}
	used := len(bytes.TrimRight(data, " "))
	if !hasNumbers && len(data) > 0 {
		used = max(used, (len(data)-1)/xptRecordSize*xptRecordSize+1)
	}
	return (used + rowLen - 1) / rowLen
}

// padRight adds spaces to s up to a length in bytes. The width of a fmt verb
// counts characters instead.
func padRight(s string, length int) string {
	return s + strings.Repeat(" ", max(0, length-len(s)))
}

// xptName returns the part of a name that fits into 8 bytes. It does not end inside a
// character or with a space, because the file has spaces after a short name.
func xptName(name string) string {
	if len(name) > 8 {
		end := 8
		for end > 0 && !utf8.RuneStart(name[end]) {
			end--
		}
		name = name[:end]
	}
	return strings.TrimRight(name, " ")
}

// wholeNumberToFloat returns the float with the same value. The error is for a number that has
// none, because a float64 has 53 bits for the digits.
func wholeNumberToFloat(v int64) (float64, error) {
	f := float64(v)
	if f >= 1<<63 || int64(f) != v {
		return 0, fmt.Errorf("the format cannot hold %d, the closest number is %.0f", v, f)
	}
	return f, nil
}

// xptLengths returns the number of bytes for each column in a row.
func xptLengths(ioData *IoData) ([]int, error) {
	lengths := make([]int, ioData.NCols())
	rowLen := 0
	lastRow := ioData.NRows() - 1
	lastRowIsBlank := lastRow >= 0 && len(lengths) > 0

	for j, s := range ioData.Series {
		switch s := s.(type) {
		case series.Bools, series.Ints, series.Int64s, series.Float64s, series.Durations:
			lengths[j] = 8
			lastRowIsBlank = false

		case series.Strings:
			lengths[j] = 1 // SAS has no text without bytes
			for i, text := range s.Interned() {
				if s.IsNull(i) {
					continue
				}
				lengths[j] = max(lengths[j], len(*text))
				if i == lastRow && strings.Trim(*text, " ") != "" {
					lastRowIsBlank = false
				}
			}
			if lengths[j] > math.MaxInt16 {
				return nil, fmt.Errorf("column '%s': a text of %d bytes, the format allows %d", ioData.nameAt(j), lengths[j], math.MaxInt16)
			}

		// TODO: implement times

		default:
			return nil, fmt.Errorf("column '%s': the type %s is not supported", ioData.nameAt(j), s.Type())
		}
		rowLen += lengths[j]
	}

	// The file does not have the number of rows. A reader takes a row of spaces at the
	// end for the rest of the last record, unless a row is longer than a record.
	if lastRowIsBlank && rowLen <= xptRecordSize {
		lengths[len(lengths)-1] += xptRecordSize + 1 - rowLen
	}
	return lengths, nil
}

// writeXpt writes a SAS XPT file with the layout of the versions 5 and 6.
func (w *XptWriter) writeXpt(out io.Writer) error {
	// The header has four digits for the number of columns.
	if w.ioData.NCols() > 9999 {
		return fmt.Errorf("%d columns, the format allows 9999", w.ioData.NCols())
	}

	lengths, err := xptLengths(w.ioData)
	if err != nil {
		return err
	}

	const xptTemplate = "" +
		"HEADER RECORD*******LIBRARY HEADER RECORD!!!!!!!000000000000000000000000000000  " +
		"SAS     SAS     SASLIB  {{.SasLibVersion}}{{.SasOs}}                        {{.SasCreateDt}}" +
		"{{.SasCreateDt}}                                                                " +
		"HEADER RECORD*******MEMBER  HEADER RECORD!!!!!!!000000000000000001600000000140  " +
		"HEADER RECORD*******DSCRPTR HEADER RECORD!!!!!!!000000000000000000000000000000  " +
		"SAS     VALUES  SASDATA {{.SasDataVersion}}{{.SasOs}}                        {{.SasCreateDt}}" +
		"{{.SasCreateDt}}                                                                " +
		"HEADER RECORD*******NAMESTR HEADER RECORD!!!!!!!{{.VarsN}}00000000000000000000  "

	const xptObsHeader = "" +
		"HEADER RECORD*******OBS     HEADER RECORD!!!!!!!000000000000000000000000000000  "

	type xptTemplateData struct {
		SasLibVersion     string
		SasDataVersion    string
		SasOs             string
		SasCreateDt       string
		SasLastModifiedDt string
		VarsN             string
	}

	tmpl, err := template.New("xpt").Parse(xptTemplate)
	if err != nil {
		return err
	}

	err = tmpl.Execute(out, xptTemplateData{
		SasLibVersion:     "9.4     ",
		SasDataVersion:    "9.4     ",
		SasOs:             "X64_10HO",
		SasCreateDt:       formatDateTimeSAS(time.Now()),
		SasLastModifiedDt: formatDateTimeSAS(time.Now()),
		VarsN:             fmt.Sprintf("%010d", w.ioData.NCols()),
	})
	if err != nil {
		return err
	}

	offset := 0
	names := map[string]string{} // from the name in the file to the full name

	var _series series.Series
	for i := 0; i < w.ioData.NCols(); i++ {
		namestr := NewNamestrV89()
		namestr.npos = int32(offset)
		namestr.nvar0 = int16(i + 1)
		namestr.nlng = int16(lengths[i])
		offset += lengths[i]

		namestr.ntype = 1
		if _, ok := w.ioData.At(i).(series.Strings); ok {
			namestr.ntype = 2
		}

		name := xptName(w.ioData.nameAt(i))
		if other, ok := names[name]; ok {
			return fmt.Errorf("the columns '%s' and '%s' have the same name in the file, '%s', because the format has 8 bytes for it and no spaces at the end",
				other, w.ioData.nameAt(i), name)
		}
		names[name] = w.ioData.nameAt(i)
		copy(namestr.nname[:], name)
		// copy(namestr.nlabel[:], []byte(df.NameAt(i))[0:40]) // TODO: add labels to writer

		_, err = out.Write(namestr.ToBinary(w.byteOrder))
		if err != nil {
			return err
		}
	}

	// add padding
	if p := ((140 * w.ioData.NCols()) % 80); p != 0 {
		_, err = out.Write(bytes.Repeat([]byte{0x20}, 80-p))
		if err != nil {
			return err
		}
	}

	_, err = out.Write([]byte(xptObsHeader))
	if err != nil {
		return err
	}

	offset = 0
	for i := 0; i < w.ioData.NRows(); i++ {
		for j := 0; j < w.ioData.NCols(); j++ {
			_series = w.ioData.At(j)

			switch _series.(type) {

			// Numeric types
			case series.Bools, series.Ints, series.Int64s, series.Float64s, series.Durations:
				var val float64
				if _series.IsNull(i) {
					val = math.NaN()
					if s, ok := _series.(series.Float64s); ok && IsIbmSpecialMissingValue(s.Float64s()[i]) {
						val = s.Float64s()[i]
					}
				} else {
					switch s := _series.(type) {
					case series.Bools:
						val = 0
						if s.Get(i).(bool) {
							val = 1
						}
					case series.Ints:
						val, err = wholeNumberToFloat(int64(s.Get(i).(int)))
					case series.Int64s:
						val, err = wholeNumberToFloat(s.Get(i).(int64))
					case series.Float64s:
						val = s.Get(i).(float64)
					case series.Durations:
						val = s.Get(i).(time.Duration).Seconds()
					}
				}

				if err != nil {
					return fmt.Errorf("column '%s', row %d: %w", w.ioData.nameAt(j), i, err)
				}

				sf := NewSasFloat([]byte{})
				err = sf.FromIeee(val, w.byteOrder)
				if err != nil {
					return fmt.Errorf("column '%s', row %d: %v: %w", w.ioData.nameAt(j), i, val, err)
				}

				_, err = out.Write([]byte(*sf))
				if err != nil {
					return err
				}

				offset += 8

			// String types
			case series.Strings:
				val := ""
				if !_series.IsNull(i) {
					val = _series.Get(i).(string)
				}

				_, err = out.Write([]byte(padRight(val, lengths[j])))
				if err != nil {
					return err
				}

				offset += lengths[j]

				// TODO: implement
				// case Times:
			}
		}
	}

	// add padding
	if p := (offset % 80); p != 0 {
		_, err = out.Write(bytes.Repeat([]byte{0x20}, 80-p))
		if err != nil {
			return err
		}
	}

	return nil
}
