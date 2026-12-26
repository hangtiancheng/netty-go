package resp

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const (
	maxDepth    = 1024
	maxBulkSize = 512 * 1024 * 1024
)

type Decoder struct {
	r       *bufio.Reader
	maxLine int
}

func (d *Decoder) readLine() ([]byte, error) {
	ln, err := d.r.ReadSlice('\n')
	if err != nil {
		return nil, err
	}
	if len(ln) < 2 || ln[len(ln)-2] != '\r' {
		return nil, fmt.Errorf("expect terminated with CRLF")
	}
	if len(ln) > d.maxLine || bytes.ContainsRune(ln[:len(ln)-2], '\r') {
		return nil, fmt.Errorf("invalid RESP line")
	}
	return ln[:len(ln)-2], nil
}

func (d *Decoder) Decode(r *Resp) error {
	return d.decode(r, 0)
}

func (d *Decoder) decode(r *Resp, depth int) error {
	if depth > maxDepth {
		return fmt.Errorf("response nesting exceeds %d", maxDepth)
	}
	ch, err := d.r.ReadByte()
	if err != nil {
		return err
	}
	switch RespKind(ch) {
	case SimpleKind, ErrorKind, IntegerKind:
		ln, err := d.readLine()
		if err != nil {
			return err
		}
		if RespKind(ch) == IntegerKind {
			if _, err := strconv.ParseInt(string(ln), 10, 64); err != nil {
				return err
			}
		}
		*r = Resp{
			Kind: RespKind(ch),
			Data: string(ln),
		}
	case BulkKind:
		ln, err := d.readLine()
		if err != nil {
			return err
		}
		n, err := strconv.Atoi(string(ln))
		if err != nil {
			return err
		}
		if n < -1 || n > maxBulkSize {
			return fmt.Errorf("invalid bulk length: %d", n)
		}
		if n == -1 {
			*r = Resp{
				Kind: RespKind(ch),
				Null: true,
			}
		} else {
			// Only allocate for data actually received.
			var data strings.Builder
			if _, err := io.CopyN(&data, d.r, int64(n)); err != nil {
				return err
			}
			var end [2]byte
			if _, err := io.ReadFull(d.r, end[:]); err != nil {
				return err
			}
			if string(end[:]) != "\r\n" {
				return fmt.Errorf("expect terminated with CRLF")
			}
			*r = Resp{
				Kind: RespKind(ch),
				Data: data.String(),
			}
		}
	case ArrayKind:
		ln, err := d.readLine()
		if err != nil {
			return err
		}
		n, err := strconv.Atoi(string(ln))
		if err != nil {
			return err
		}
		if n == -1 {
			*r = Resp{Kind: ArrayKind, Null: true}
			return nil
		}
		if n < 0 {
			return fmt.Errorf("invalid array length: %d", n)
		}
		array := make([]Resp, 0, min(n, 16))
		for i := 0; i < n; i++ {
			var item Resp
			err = d.decode(&item, depth+1)
			if err != nil {
				return err
			}
			array = append(array, item)
		}
		*r = Resp{
			Kind:  RespKind(ch),
			Array: array,
		}
	default:
		return fmt.Errorf("unrecognized kind: %c", ch)
	}
	return nil
}

func NewDecoder(r io.Reader, maxLineSize int) *Decoder {
	if maxLineSize <= 0 {
		maxLineSize = 4096
	}
	br, ok := r.(*bufio.Reader)
	if !ok || br.Size() < maxLineSize {
		br = bufio.NewReaderSize(r, maxLineSize)
	}
	return &Decoder{
		r: br, maxLine: maxLineSize,
	}
}
