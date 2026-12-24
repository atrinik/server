// Package frame puts the length in front of each message on a stream, as the
// play protocol wants it on WebTransport.
package frame

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"math"

	"github.com/atrinik/protocol/play"
)

// Read reads one message. The length is an unsigned LEB128 number in its
// shortest form that fits into 32 bits. At the end of the stream Read returns
// io.EOF, and for a wrong length play.ErrMalformed or play.ErrTooLarge.
func Read(reader *bufio.Reader, maximum func() int64) ([]byte, error) {
	var length uint64
	for index := 0; ; index++ {
		digit, err := reader.ReadByte()
		if err != nil {
			if index > 0 && errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			return nil, err
		}
		length |= uint64(digit&0x7f) << (7 * index)
		if digit&0x80 != 0 {
			if index == binary.MaxVarintLen32-1 {
				return nil, play.ErrMalformed
			}
			continue
		}
		if digit == 0 || length > math.MaxUint32 { // Empty, not the shortest form, or too long.
			return nil, play.ErrMalformed
		}
		break
	}
	// Only now, because the limit can grow while nothing arrives.
	if int64(length) > maximum() {
		return nil, play.ErrTooLarge
	}
	data := make([]byte, length)
	_, err := io.ReadFull(reader, data)
	if errors.Is(err, io.EOF) {
		err = io.ErrUnexpectedEOF
	}
	return data, err
}

// Append writes a message the same way.
func Append(data, message []byte) []byte {
	return append(binary.AppendUvarint(data, uint64(len(message))), message...)
}
