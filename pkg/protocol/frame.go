package protocol

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// MaxBeaconFrameSize is the shared limit for length-prefixed C2 frames. The
// server, implant and relay peers all reject larger frames before allocating a
// payload buffer.
const MaxBeaconFrameSize = 16 << 20

// ErrInvalidFrameSize reports an empty frame, a frame above the caller's limit,
// or an unusable limit. It is shared so transports can classify size failures
// without parsing error text.
var ErrInvalidFrameSize = errors.New("invalid frame size")

// WriteAll writes the entire slice. io.Writer permits a short write with a nil
// error; treating that as success silently truncates envelopes on stream
// transports such as TCP, Unix sockets and named pipes.
func WriteAll(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if n < 0 || n > len(data) {
			return fmt.Errorf("%w: writer returned %d bytes for %d-byte buffer", io.ErrShortWrite, n, len(data))
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}

// WriteFrame writes the C2 stream wire format: a four-byte big-endian payload
// length followed by exactly that many bytes. The limit is explicit so small
// control protocols can keep a tighter bound than beacon envelopes.
func WriteFrame(w io.Writer, payload []byte, limit int) error {
	if limit <= 0 || len(payload) == 0 || len(payload) > limit {
		return fmt.Errorf("%w: payload=%d limit=%d", ErrInvalidFrameSize, len(payload), limit)
	}
	if uint64(len(payload)) > 1<<32-1 {
		return fmt.Errorf("%w: payload exceeds uint32 length prefix", ErrInvalidFrameSize)
	}
	var prefix [4]byte
	binary.BigEndian.PutUint32(prefix[:], uint32(len(payload)))
	if err := WriteAll(w, prefix[:]); err != nil {
		return err
	}
	return WriteAll(w, payload)
}

// ReadFrame reads one WriteFrame-compatible frame. The length is validated
// before allocation, and a truncated payload is never returned as a valid
// frame.
func ReadFrame(r io.Reader, limit int) ([]byte, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("%w: limit=%d", ErrInvalidFrameSize, limit)
	}
	var prefix [4]byte
	if _, err := io.ReadFull(r, prefix[:]); err != nil {
		return nil, err
	}
	size := binary.BigEndian.Uint32(prefix[:])
	if size == 0 || uint64(size) > uint64(limit) {
		return nil, fmt.Errorf("%w: payload=%d limit=%d", ErrInvalidFrameSize, size, limit)
	}
	payload := make([]byte, int(size))
	if _, err := io.ReadFull(r, payload); err != nil {
		return nil, err
	}
	return payload, nil
}
