package frame

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/atrinik/protocol/play"
)

func most(length int64) func() int64 { return func() int64 { return length } }

func TestRead(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		data []byte
		want error
	}{
		"end":                     {nil, io.EOF},
		"end in the length":       {[]byte{0x81}, io.ErrUnexpectedEOF},
		"end after the length":    {[]byte{5}, io.ErrUnexpectedEOF},
		"end in the message":      {[]byte{5, 1, 2}, io.ErrUnexpectedEOF},
		"empty":                   {[]byte{0}, play.ErrMalformed},
		"empty, longer":           {[]byte{0x80, 0}, play.ErrMalformed},
		"not the shortest":        {[]byte{0x85, 0, 1, 2, 3, 4, 5}, play.ErrMalformed},
		"six bytes":               {[]byte{0x80, 0x80, 0x80, 0x80, 0x80, 1}, play.ErrMalformed},
		"beyond 32 bits":          {[]byte{0xff, 0xff, 0xff, 0xff, 0x1f}, play.ErrMalformed},
		"largest number":          {[]byte{0xff, 0xff, 0xff, 0xff, 0x0f}, play.ErrTooLarge},
		"one more than allowed":   {append([]byte{0xad, 2}, make([]byte, 301)...), play.ErrTooLarge},
		"exactly what is allowed": {append([]byte{0xac, 2}, make([]byte, 300)...), nil},
	} {
		data, err := Read(bufio.NewReader(bytes.NewReader(test.data)), most(300))
		if !errors.Is(err, test.want) || (err == nil && len(data) != 300) {
			t.Errorf("%s: %d bytes, %v", name, len(data), err)
		}
	}
}

func FuzzFrames(f *testing.F) {
	f.Add([]byte{1, 2, 0x81, 1, 5}, 3)
	f.Fuzz(func(t *testing.T, data []byte, split int) {
		// Whatever can be read is written the same way.
		reader, written := bufio.NewReader(bytes.NewReader(data)), []byte(nil)
		for {
			message, err := Read(reader, most(1<<16))
			if err != nil {
				break
			}
			written = Append(written, message)
		}
		if !bytes.HasPrefix(data, written) {
			t.Fatalf("%x became %x", data, written)
		}
		// Whatever is written can be read.
		if split = min(max(split, 1), len(data)); split < 1 {
			return
		}
		reader = bufio.NewReader(bytes.NewReader(append(Append(nil, data[:split]), 1, 9)))
		message, err := Read(reader, most(int64(len(data))))
		next, nextErr := Read(reader, most(1))
		if err != nil || nextErr != nil || !bytes.Equal(message, data[:split]) || !bytes.Equal(next, []byte{9}) {
			t.Fatal(err, nextErr)
		}
	})
}
