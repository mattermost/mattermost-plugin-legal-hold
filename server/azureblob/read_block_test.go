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
