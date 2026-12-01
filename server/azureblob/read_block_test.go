package azureblob

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReadBlockTreatsEOFAsTheEnd(t *testing.T) {
	n, err := readBlock(bytes.NewReader([]byte("short")), make([]byte, 16))
	require.ErrorIs(t, err, io.EOF)
	require.Equal(t, 5, n)
}

type unexpectedEOFReader struct{}

func (unexpectedEOFReader) Read([]byte) (int, error) {
	return 3, io.ErrUnexpectedEOF
}

func TestReadBlockKeepsUnexpectedEOF(t *testing.T) {
	n, err := readBlock(unexpectedEOFReader{}, make([]byte, 16))
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	require.Equal(t, 3, n)
	require.False(t, errors.Is(err, io.EOF))
}

type zeroThenData struct {
	zeros int
	rest  []byte
}

func (z *zeroThenData) Read(p []byte) (int, error) {
	if z.zeros > 0 {
		z.zeros--
		return 0, nil
	}
	if len(z.rest) == 0 {
		return 0, io.EOF
	}
	n := copy(p, z.rest)
	z.rest = z.rest[n:]
	if len(z.rest) == 0 {
		return n, io.EOF
	}
	return n, nil
}

func TestReadBlockRetriesAZeroByteRead(t *testing.T) {
	n, err := readBlock(&zeroThenData{zeros: 2, rest: []byte("ab")}, make([]byte, 8))
	require.ErrorIs(t, err, io.EOF)
	require.Equal(t, 2, n)
}

type emptyReader struct{}

func (emptyReader) Read([]byte) (int, error) { return 0, nil }

func TestReadBlockStopsAfterEmptyReads(t *testing.T) {
	n, err := readBlock(emptyReader{}, make([]byte, 8))
	require.ErrorIs(t, err, io.ErrNoProgress)
	require.Equal(t, 0, n)
}
