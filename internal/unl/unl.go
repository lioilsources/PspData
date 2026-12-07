// Package unl decodes psp.cz UNL files: windows-1250, '|' separated, every
// record terminated by '|' + newline, backslash escapes for special characters
// (including an escaped newline inside a value), empty value = NULL.
package unl

import (
	"bufio"
	"io"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// Stats collected while reading.
type Stats struct {
	Escapes        int `json:"escapes"`
	EscapedPipes   int `json:"escaped_pipes"`
	EscapedNewline int `json:"escaped_newlines"`
	UndefinedBytes int `json:"undefined_cp1250_bytes"`
	HighBytes      int `json:"bytes_over_0x7f"`
	ValidUTF8Lines int `json:"lines_valid_utf8_with_high_bytes"`
	CRLF           int `json:"crlf_records"`
	NoTrailingPipe int `json:"records_without_trailing_pipe"`
}

// undefined code points in windows-1250
var undefined = map[byte]bool{0x81: true, 0x83: true, 0x88: true, 0x90: true, 0x98: true}

// Reader yields records as raw cp1250 fields decoded to UTF-8 strings.
// A nil entry marks a NULL (empty) value.
type Reader struct {
	r     *bufio.Reader
	Stats Stats
	dec   func([]byte) string
}

func NewReader(r io.Reader) *Reader {
	d := charmap.Windows1250.NewDecoder()
	return &Reader{r: bufio.NewReaderSize(r, 1<<20), dec: func(b []byte) string {
		out, err := d.Bytes(b)
		if err != nil {
			return string(b)
		}
		return string(out)
	}}
}

// Next returns the next record or io.EOF.
func (u *Reader) Next() ([]*string, error) {
	var rec []*string
	var cur []byte
	escaped := false
	any := false
	high := false
	raw := []byte{}
	for {
		c, err := u.r.ReadByte()
		if err == io.EOF {
			if !any {
				return nil, io.EOF
			}
			// last record without newline
			if len(cur) > 0 {
				rec = append(rec, u.field(cur))
				u.Stats.NoTrailingPipe++
			}
			return rec, nil
		}
		if err != nil {
			return nil, err
		}
		any = true
		raw = append(raw, c)
		if c >= 0x80 {
			u.Stats.HighBytes++
			high = true
			if undefined[c] {
				u.Stats.UndefinedBytes++
			}
		}
		if escaped {
			escaped = false
			u.Stats.Escapes++
			switch c {
			case '|':
				u.Stats.EscapedPipes++
			case '\n':
				u.Stats.EscapedNewline++
			}
			cur = append(cur, c)
			continue
		}
		switch c {
		case '\\':
			escaped = true
		case '|':
			rec = append(rec, u.field(cur))
			cur = cur[:0]
		case '\n':
			if len(cur) == 1 && cur[0] == '\r' {
				u.Stats.CRLF++
				cur = cur[:0]
			}
			if len(cur) > 0 {
				rec = append(rec, u.field(cur))
				u.Stats.NoTrailingPipe++
			}
			if high && utf8.Valid(raw) {
				u.Stats.ValidUTF8Lines++
			}
			return rec, nil
		default:
			cur = append(cur, c)
		}
	}
}

func (u *Reader) field(b []byte) *string {
	if len(b) == 0 {
		return nil
	}
	s := u.dec(b)
	return &s
}
