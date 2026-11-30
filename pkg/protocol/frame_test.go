package protocol

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"testing"
	"testing/iotest"
)

type chunkWriter struct {
	bytes.Buffer
	limit int
}

func (w *chunkWriter) Write(p []byte) (int, error) {
	if len(p) > w.limit {
		p = p[:w.limit]
	}
	return w.Buffer.Write(p)
}

type zeroWriter struct{}

func (zeroWriter) Write([]byte) (int, error) { return 0, nil }

type errorWriter struct{ err error }

func (w errorWriter) Write([]byte) (int, error) { return 0, w.err }

func TestWriteAllCompletesShortWrites(t *testing.T) {
	payload := bytes.Repeat([]byte("frame"), 100)
	for _, limit := range []int{1, 3, 17, len(payload)} {
		w := &chunkWriter{limit: limit}
		if err := WriteAll(w, payload); err != nil {
			t.Fatalf("limit=%d: %v", limit, err)
		}
		if !bytes.Equal(w.Bytes(), payload) {
			t.Fatalf("limit=%d: short payload delivered", limit)
		}
	}
	if err := WriteAll(&zeroWriter{}, []byte("x")); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("zero writer error = %v, want ErrShortWrite", err)
	}
	if err := WriteAll(&zeroWriter{}, nil); err != nil {
		t.Fatalf("empty write: %v", err)
	}
	wantErr := errors.New("closed")
	if err := WriteAll(errorWriter{wantErr}, []byte("x")); !errors.Is(err, wantErr) {
		t.Fatalf("writer error = %v, want %v", err, wantErr)
	}
}

func TestFrameRoundTripWithShortIO(t *testing.T) {
	payload := bytes.Repeat([]byte{0x00, 0xff, 0x7f, 0x80}, 1024)
	w := &chunkWriter{limit: 7}
	if err := WriteFrame(w, payload, MaxBeaconFrameSize); err != nil {
		t.Fatal(err)
	}
	wire := w.Bytes()
	if got := binary.BigEndian.Uint32(wire[:4]); got != uint32(len(payload)) {
		t.Fatalf("prefix = %d, want %d", got, len(payload))
	}
	got, err := ReadFrame(iotest.OneByteReader(bytes.NewReader(wire)), MaxBeaconFrameSize)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("framed payload changed")
	}
}

func TestFrameRejectsInvalidSizesBeforeAllocation(t *testing.T) {
	if err := WriteFrame(&bytes.Buffer{}, nil, MaxBeaconFrameSize); !errors.Is(err, ErrInvalidFrameSize) {
		t.Fatalf("empty write error = %v", err)
	}
	if err := WriteFrame(&bytes.Buffer{}, []byte("abcd"), 3); !errors.Is(err, ErrInvalidFrameSize) {
		t.Fatalf("oversize write error = %v", err)
	}
	for _, size := range []uint32{0, MaxBeaconFrameSize + 1} {
		var prefix [4]byte
		binary.BigEndian.PutUint32(prefix[:], size)
		if _, err := ReadFrame(bytes.NewReader(prefix[:]), MaxBeaconFrameSize); !errors.Is(err, ErrInvalidFrameSize) {
			t.Fatalf("size=%d error = %v, want ErrInvalidFrameSize", size, err)
		}
	}
	if _, err := ReadFrame(bytes.NewReader(nil), 0); !errors.Is(err, ErrInvalidFrameSize) {
		t.Fatalf("zero limit error = %v", err)
	}
}

func TestFrameRejectsTruncatedPayload(t *testing.T) {
	var wire [5]byte
	binary.BigEndian.PutUint32(wire[:4], 4)
	wire[4] = 'x'
	if _, err := ReadFrame(bytes.NewReader(wire[:]), MaxBeaconFrameSize); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("truncated frame error = %v, want ErrUnexpectedEOF", err)
	}
}
